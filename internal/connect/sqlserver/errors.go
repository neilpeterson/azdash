package sqlserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"

	mssql "github.com/microsoft/go-mssqldb"
)

// Error is a sqlserver failure with a message written for the user; Detail
// is SQL Server's own message when the short one replaces it.
type Error struct {
	Msg    string
	Detail string
	signIn bool
	Err    error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

// SignInCommand is "az login" for a sign-in failure (connect.SignIn).
func (e *Error) SignInCommand() string {
	if e.signIn {
		return "az login"
	}
	return ""
}

// ErrorDetail is SQL Server's message (connect.Explained).
func (e *Error) ErrorDetail() string { return e.Detail }

// SQL Server error numbers termetry explains.
const (
	errLoginFailed  = 18456 // no database user for the identity
	errCantOpenDB   = 4060  // the database doesn't exist, or no access to it
	errFirewall     = 40615 // the server's firewall refused this address
	errVNetFirewall = 40914 // a virtual network rule refused it
)

// explain names the missing piece of a failed query, never fixing it:
// a database user, the firewall or network; otherwise SQL Server's own
// message.
func (c *Connection) explain(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	var se *Error
	if errors.As(err, &se) {
		return err
	}
	var me mssql.Error
	if errors.As(err, &me) {
		switch me.Number {
		case errLoginFailed:
			you := c.user()
			return &Error{Msg: fmt.Sprintf("no database user for %s in %s: CREATE USER [%s] FROM EXTERNAL PROVIDER", you, c.s.Database, you), Detail: me.Message, Err: err}
		case errCantOpenDB:
			return &Error{Msg: fmt.Sprintf("can't open database %s: check its name, and that %s has a user in it", c.s.Database, c.user()), Detail: me.Message, Err: err}
		case errFirewall, errVNetFirewall:
			return &Error{Msg: fmt.Sprintf("can't reach %s: check the firewall or network", c.s.Server), Detail: me.Message, Err: err}
		}
		msg := me.Message
		if me.LineNo > 0 {
			msg = fmt.Sprintf("line %d: %s", me.LineNo, msg)
		}
		return &Error{Msg: msg, Err: err}
	}
	var ne net.Error
	s := err.Error()
	if errors.As(err, &ne) || strings.Contains(s, "unable to open tcp connection") || strings.Contains(s, "no such host") {
		return &Error{Msg: fmt.Sprintf("can't reach %s: check the firewall or network", c.s.Server), Detail: s, Err: err}
	}
	return err
}

// user is who the token is for (its upn, unique_name or
// preferred_username claim), or "your account". The token is only read
// here, never kept beyond the cache or written anywhere.
func (c *Connection) user() string {
	c.mu.Lock()
	tok := c.tok
	c.mu.Unlock()
	parts := strings.Split(tok, ".")
	if len(parts) == 3 {
		var claims map[string]any
		if b, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil && json.Unmarshal(b, &claims) == nil {
			for _, k := range []string{"upn", "unique_name", "preferred_username"} {
				if v, _ := claims[k].(string); v != "" {
					return v
				}
			}
		}
	}
	return "your account"
}
