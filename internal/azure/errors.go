package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/neilpeterson/termetry/internal/guard"
)

// Kind classifies an Azure failure so the UI can say what to do.
type Kind int

const (
	KindOther     Kind = iota
	KindAuth           // not signed in or token expired
	KindForbidden      // 403
	KindNotFound       // 404 or a bad metric name
	KindThrottled      // 429; RetryAfter says how long
	KindNetwork        // timeout or connection failure
	KindBlocked        // refused by the read-only guard
)

// Error is an Azure failure with a message written for the user (spec
// component 13).
type Error struct {
	Kind Kind
	Msg  string
	// Detail is Azure's own explanation of a bad request (for example where
	// KQL failed to parse); panes show Msg.
	Detail     string
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string { return e.Msg }

// SignInCommand is "az login" for a sign-in failure (connect.SignIn).
func (e *Error) SignInCommand() string {
	if e.Kind == KindAuth {
		return "az login"
	}
	return ""
}
func (e *Error) Unwrap() error { return e.Err }

// ErrorDetail is Azure's own explanation (connect.Explained).
func (e *Error) ErrorDetail() string { return e.Detail }

// Delay is how long a throttled read asks to wait (0 for other failures);
// the data loader backs off for it.
func (e *Error) Delay() time.Duration {
	if e.Kind == KindThrottled {
		return e.RetryAfter
	}
	return 0
}

// Explain maps an SDK error to an *Error with the spec's message. resource
// names the resource in the message ("" when there is none).
func Explain(err error, resource string) error {
	if err == nil {
		return nil
	}
	var done *Error
	if errors.As(err, &done) {
		return err
	}
	name := resource
	if resource != "" {
		name = Name(resource)
	}
	e := &Error{Kind: KindOther, Err: err, Msg: firstLine(err.Error())}
	var re *azcore.ResponseError
	var authErr *azidentity.AuthenticationFailedError
	var unavail interface{ NonRetriable() }
	var nerr net.Error
	switch {
	case errors.Is(err, guard.ErrBlocked):
		e.Kind, e.Msg = KindBlocked, firstLine(err.Error())
	case errors.As(err, &authErr), errors.As(err, &unavail) && strings.Contains(err.Error(), "AzureCLICredential"),
		strings.Contains(err.Error(), "az login"):
		e.Kind, e.Msg = KindAuth, "not signed in to Azure: run az login"
	case errors.As(err, &re):
		switch re.StatusCode {
		case http.StatusUnauthorized:
			e.Kind, e.Msg = KindAuth, "not signed in to Azure: run az login"
		case http.StatusForbidden:
			e.Kind, e.Msg = KindForbidden, "no read access to "+name
		case http.StatusNotFound:
			e.Kind, e.Msg = KindNotFound, "not found: "+name
		case http.StatusBadRequest:
			if strings.Contains(strings.ToLower(re.Error()), "metric") {
				e.Kind, e.Msg = KindNotFound, "not found: metric on "+name
			} else {
				e.Msg = "bad request: " + re.ErrorCode
			}
			e.Detail = detail(re.RawResponse)
		case http.StatusTooManyRequests:
			e.Kind, e.Msg = KindThrottled, "refresh delayed"
			e.RetryAfter = retryAfter(re.RawResponse)
		default:
			e.Msg = "Azure error " + strconv.Itoa(re.StatusCode) + " " + re.ErrorCode
		}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &nerr):
		e.Kind, e.Msg = KindNetwork, "refresh failed: no answer from Azure"
	}
	return e
}

// detail digs the most specific message out of an Azure error body: the
// innermost innererror, or the first of details.
func detail(r *http.Response) string {
	if r == nil || r.Body == nil {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	r.Body = io.NopCloser(bytes.NewReader(b))
	if err != nil {
		return ""
	}
	var body struct{ Error map[string]any }
	if json.Unmarshal(b, &body) != nil || body.Error == nil {
		return ""
	}
	msg := ""
	for n := body.Error; n != nil; {
		if m, ok := n["message"].(string); ok && m != "" {
			msg = m
		}
		next, _ := n["innererror"].(map[string]any)
		if next == nil {
			if ds, ok := n["details"].([]any); ok && len(ds) > 0 {
				next, _ = ds[0].(map[string]any)
			}
		}
		n = next
	}
	return firstLine(msg)
}

func retryAfter(r *http.Response) time.Duration {
	d := time.Minute
	if r == nil {
		return d
	}
	v := r.Header.Get("Retry-After")
	if s, err := strconv.Atoi(v); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return d
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
