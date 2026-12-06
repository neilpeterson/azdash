package azure

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/neilpeterson/azdash/internal/guard"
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
	Kind       Kind
	Msg        string
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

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
