package azure

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestBadRequestDetail: a 400 keeps the short message and carries Azure's
// innermost explanation.
func TestBadRequestDetail(t *testing.T) {
	body := `{"error":{"message":"The request had some invalid properties","code":"BadArgumentError","innererror":{"code":"SyntaxError","message":"A recognition error occurred in the query.","innererror":{"code":"SYN0002","message":"Query could not be parsed at 'whre' on line [1,17]"}}}}`
	tr := &bodyReplay{status: 400, body: body}
	c, _ := newWith(staticCred{}, tr)
	_, err := c.Logs.QueryResource(context.Background(), res, "T | whre x", time.Now().Add(-time.Hour), time.Now())
	var e *Error
	if !errors.As(err, &e) || e.Msg != "bad request: BadArgumentError" || e.Detail != "Query could not be parsed at 'whre' on line [1,17]" {
		t.Fatalf("%#v", err)
	}
}

type bodyReplay struct {
	status int
	body   string
}

func (b *bodyReplay) Do(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: b.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(b.body)), Request: req}, nil
}
