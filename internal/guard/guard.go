// Package guard enforces termetry's read-only guarantee (spec component
// 16). Each HTTP connector declares an allowlist (a List: the methods,
// hosts and paths its queries need) and sends every request through it:
// the Azure SDK clients with Policy, plain HTTP clients with Transport. A
// request the list doesn't allow is refused before it is sent, and every
// request, allowed or refused, goes to the audit log. It fails closed and
// does not depend on the rights of the signed-in identity.
package guard

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/neilpeterson/termetry/internal/config"
)

// ErrBlocked is wrapped by every refusal.
var ErrBlocked = errors.New("blocked by termetry's read-only guard")

// Rule allows one method on the hosts and paths its patterns match.
// Patterns are anchored (^…$) by whoever writes them; the path is matched
// decoded, without the query string.
type Rule struct {
	Method string
	Host   *regexp.Regexp
	Path   *regexp.Regexp
}

// List is a connector's allowlist. A request passes only over https (or
// plain http to this machine, when Loopback says so), with no dot segments
// in its path, matching no Deny pattern and matching an Allow rule. An
// empty list allows nothing.
type List struct {
	Name  string           // the connector: "azure", "github"
	Allow []Rule           // what its queries need
	Deny  []*regexp.Regexp // paths refused even when a rule allows them (reads that return secrets)
	// Loopback also allows plain http to localhost, 127.0.0.1 and [::1]
	// (#217: a kubectl port-forward). Nothing leaves the machine, so TLS
	// adds nothing; every other host still needs https.
	Loopback bool
}

// IsLoopback reports whether host is this machine: the name localhost, or a
// literal address in 127.0.0.0/8 or ::1. A DNS name that only looks like
// one (127.0.0.1.example.com, 127.x.example.com) is not (#261).
func IsLoopback(host string) bool {
	host = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(host), "["), "]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// dotSegment is a "." or ".." path segment, refused everywhere so a path
// can't climb out of the one a rule allows.
var dotSegment = regexp.MustCompile(`(^|/)\.\.?(/|$)`)

// Check decides whether a request may be sent.
func (l List) Check(method string, u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	path := u.EscapedPath()
	if dec, err := url.PathUnescape(path); err == nil {
		path = dec
	}
	if u.Scheme != "https" && !(l.Loopback && u.Scheme == "http" && IsLoopback(host)) {
		return fmt.Errorf("%w: %s %s (not https)", ErrBlocked, method, redact(u))
	}
	if dotSegment.MatchString(path) {
		return fmt.Errorf("%w: %s %s", ErrBlocked, method, redact(u))
	}
	for _, d := range l.Deny {
		if d.MatchString(path) {
			return fmt.Errorf("%w: %s %s (returns secrets)", ErrBlocked, method, redact(u))
		}
	}
	for _, r := range l.Allow {
		if r.Method == method && r.Host.MatchString(host) && r.Path.MatchString(path) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s %s", ErrBlocked, method, redact(u))
}

// redact drops the query string, which never matters for the decision.
func redact(u *url.URL) string {
	c := *u
	c.RawQuery, c.User, c.Fragment = "", nil, ""
	return c.String()
}

type checkPolicy struct{ l List }

func (p checkPolicy) Do(req *policy.Request) (*http.Response, error) {
	r := req.Raw()
	err := p.l.Check(r.Method, r.URL)
	Audit(r.Method, r.URL, err)
	if err != nil {
		return nil, err
	}
	return req.Next()
}

// Policy is the azcore pipeline policy that enforces l and writes the
// audit log, for clients built on the Azure SDK.
func (l List) Policy() policy.Policy { return checkPolicy{l} }

type transport struct {
	l    List
	next http.RoundTripper
}

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	err := t.l.Check(r.Method, r.URL)
	Audit(r.Method, r.URL, err)
	if err != nil {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, err
	}
	return t.next.RoundTrip(r)
}

// Transport is next (http.DefaultTransport when nil) behind l: each request,
// redirects included, is checked and audited before it is sent. A plain
// HTTP connector builds its client on it.
func (l List) Transport(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return transport{l, next}
}

// ---------- audit log ----------

// audit is this process's audit log (auditlog.go).
var audit auditLog

// AuditPath is the audit log file.
func AuditPath() string {
	audit.mu.Lock()
	defer audit.mu.Unlock()
	if audit.path == "" {
		audit.path = filepath.Join(config.StateDir(), "audit.log")
	}
	return audit.path
}

// SetAuditPath points the log elsewhere ("" disables it); for tests.
func SetAuditPath(p string) {
	audit.mu.Lock()
	defer audit.mu.Unlock()
	audit.close()
	audit.path, audit.off = p, p == ""
}

// Audit appends one line per outbound request: time, verdict, method and URL
// without the query string. Never bodies or tokens.
func Audit(method string, u *url.URL, err error) {
	verdict := "allow"
	if err != nil {
		verdict = "BLOCK"
	}
	writeAudit(verdict + " " + method + " " + redact(u))
}

// AuditQuery appends one line for a query sent over something other than
// HTTP (#98): time, verdict, the protocol ("SQL"), where it goes
// (server/database) and the query text on one line, cut at 200
// characters. A refused query ends with the reason in parentheses.
// Parameter values are not logged.
func AuditQuery(protocol, target, text string, err error) {
	line := "allow " + protocol + " " + target + " " + OneLine(text, 200)
	if err != nil {
		line = "BLOCK " + protocol + " " + target + " " + OneLine(text, 200) + " (" + err.Error() + ")"
	}
	writeAudit(line)
}

// OneLine collapses text's whitespace (newlines included) to single
// spaces and cuts it at n characters, marking a cut with "…".
func OneLine(text string, n int) string {
	s := strings.Join(strings.Fields(text), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n]) + "…"
	}
	return s
}

func writeAudit(line string) {
	AuditPath() // sets the default path on the first write
	audit.write(time.Now().UTC().Format(time.RFC3339) + " " + line)
}
