package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/guard"
)

// timeout bounds one request; the loader's context bounds the query.
const timeout = 60 * time.Second

// apiVersion is the REST API version termetry asks for.
const apiVersion = "2022-11-28"

// Allowlist is the github connector's read-only allowlist for host ("" is
// github.com): GET only, and only the three paths its queries read:
// /search/issues, a repository's /actions/runs and a workflow's runs. Every
// other path (GraphQL, Actions secrets and variables, writes of any kind)
// is refused before it is sent.
func Allowlist(host string) guard.List {
	api, prefix := apiHost(host)
	h := regexp.MustCompile(`^` + regexp.QuoteMeta(api) + `$`)
	p := regexp.QuoteMeta(prefix)
	return guard.List{
		Name: Type,
		Allow: []guard.Rule{
			{Method: "GET", Host: h, Path: regexp.MustCompile(`^` + p + `/search/issues$`)},
			{Method: "GET", Host: h, Path: regexp.MustCompile(`^` + p + `/repos/[^/]+/[^/]+/actions/runs$`)},
			{Method: "GET", Host: h, Path: regexp.MustCompile(`^` + p + `/repos/[^/]+/[^/]+/actions/workflows/[^/]+/runs$`)},
		},
	}
}

// apiHost is the REST API's host and path prefix for host: api.github.com
// for github.com, <host>/api/v3 for GitHub Enterprise Server.
func apiHost(host string) (string, string) {
	if host == "" || host == "github.com" {
		return "api.github.com", ""
	}
	h := strings.ToLower(host)
	if i := strings.IndexByte(h, ':'); i >= 0 {
		h = h[:i] // url.Hostname drops the port too
	}
	return h, "/api/v3"
}

// baseURL is the REST API's root for host.
func baseURL(host string) string {
	if host == "" || host == "github.com" {
		return "https://api.github.com"
	}
	return "https://" + strings.ToLower(host) + "/api/v3"
}

// ---------- sign-in ----------

// tokens asks for a token per host once and keeps it in memory, until the
// API says it's no longer good.
type tokens struct {
	get    func(ctx context.Context, host string) (string, error)
	mu     sync.Mutex
	byHost map[string]string
	asking map[string]*sync.Mutex // one per host: gh is asked once per host at a time, and a slow host never blocks another (#266)
}

func (t *tokens) token(ctx context.Context, host string) (string, error) {
	t.mu.Lock()
	if tok := t.byHost[host]; tok != "" {
		t.mu.Unlock()
		return tok, nil
	}
	if t.asking == nil {
		t.asking = map[string]*sync.Mutex{}
	}
	hl := t.asking[host]
	if hl == nil {
		hl = &sync.Mutex{}
		t.asking[host] = hl
	}
	t.mu.Unlock()
	hl.Lock()
	defer hl.Unlock()
	t.mu.Lock()
	tok := t.byHost[host] // another query may have asked meanwhile
	t.mu.Unlock()
	if tok != "" {
		return tok, nil
	}
	tok, err := t.get(ctx, host)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	t.byHost[host] = tok
	t.mu.Unlock()
	return tok, nil
}

func (t *tokens) drop(host string) {
	t.mu.Lock()
	delete(t.byHost, host)
	t.mu.Unlock()
}

// ghToken asks the GitHub CLI for host's token: `gh auth token --hostname
// <host>`. No shell; the token is never logged or stored.
func ghToken(ctx context.Context, host string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var out, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", host)
	cmd.Env = ghEnv(host, os.Environ())
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", &Error{Msg: "the GitHub CLI (gh) isn't installed: install it, then run " + loginCommand(host), Login: loginCommand(host)}
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("gh auth token didn't answer: %w", ctx.Err())
		}
		return "", signIn(host)
	}
	tok := strings.TrimSpace(out.String())
	if tok == "" {
		return "", signIn(host)
	}
	return tok, nil
}

// tokenVars are the environment tokens gh hands out before its stored ones.
var tokenVars = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

// ghEnv is the environment gh runs in to give host's token (#260). gh
// returns GH_ENTERPRISE_TOKEN for any host but github.com, so a host a
// dashboard file names could collect it: for a host other than github.com
// and the user's own $GH_HOST, the token variables are left out, and only a
// token stored by `gh auth login --hostname <host>` is returned.
func ghEnv(host string, env []string) []string {
	h := strings.ToLower(host)
	if h == "" || h == "github.com" {
		return env
	}
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GH_HOST="); ok && strings.EqualFold(v, h) {
			return env
		}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(tokenVars, name) {
			out = append(out, kv)
		}
	}
	return out
}

// loginCommand is what to run to sign in to host.
func loginCommand(host string) string {
	if host == "" || host == "github.com" {
		return "gh auth login"
	}
	return "gh auth login --hostname " + host
}

func signIn(host string) *Error {
	name := "GitHub"
	if host != "" && host != "github.com" {
		name = host
	}
	cmd := loginCommand(host)
	return &Error{Msg: "not signed in to " + name + ": run " + cmd, Login: cmd}
}

// auth adds the token and GitHub's headers to each request. It sits under
// the guard, so a refused request never asks for a token.
type auth struct {
	tokens *tokens
	host   string
	next   http.RoundTripper
}

func (a *auth) RoundTrip(r *http.Request) (*http.Response, error) {
	tok, err := a.tokens.token(r.Context(), a.host)
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Accept", "application/vnd.github+json")
	r.Header.Set("X-GitHub-Api-Version", apiVersion)
	r.Header.Set("User-Agent", config.Name)
	next := a.next
	if next == nil {
		next = http.DefaultTransport
	}
	return next.RoundTrip(r)
}

// ---------- errors ----------

// Error is a GitHub failure with a message for the user.
type Error struct {
	Msg   string
	Login string        // the sign-in command, when signing in would fix it
	Wait  time.Duration // a rate limit: how long to back off
	Err   error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

// SignInCommand (connect.SignIn) is gh auth login when signing in would
// fix the failure.
func (e *Error) SignInCommand() string { return e.Login }

// Delay (data.Delayer) is how long a rate limit asks to wait.
func (e *Error) Delay() time.Duration { return e.Wait }

// apiError is the message GitHub's error bodies carry.
type apiError struct {
	Message string `json:"message"`
	Errors  []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// explain turns a failed response into an *Error. what names what was
// read (owner/repo, or a workflow in it).
func explain(resp *http.Response, body []byte, what string, host string, now time.Time) *Error {
	var a apiError
	json.Unmarshal(body, &a)
	msg := strings.TrimSpace(a.Message)
	if len(a.Errors) > 0 && a.Errors[0].Message != "" {
		msg = a.Errors[0].Message
	}
	h := resp.Header
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return signIn(host)
	case http.StatusForbidden, http.StatusTooManyRequests:
		if wait, ok := rateWait(h, now); ok {
			return &Error{Msg: "GitHub rate limit reached: retrying in " + wait.Round(time.Second).String(), Wait: wait}
		}
		if msg != "" {
			return &Error{Msg: "no read access to " + what + ": " + msg}
		}
		return &Error{Msg: "no read access to " + what}
	case http.StatusNotFound:
		return &Error{Msg: "not found: " + what + " (or no read access)"}
	case http.StatusUnprocessableEntity:
		return &Error{Msg: "GitHub rejected the query: " + msg}
	}
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return &Error{Msg: fmt.Sprintf("GitHub answered %d: %s", resp.StatusCode, msg)}
}

// rateWait reads a rate limit's wait from Retry-After, or from an
// exhausted limit's reset time. ok is false when the response isn't a
// rate limit.
func rateWait(h http.Header, now time.Time) (time.Duration, bool) {
	if s := h.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			return max(time.Duration(n)*time.Second, time.Second), true
		}
	}
	if h.Get("X-RateLimit-Remaining") == "0" {
		if n, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			return max(time.Unix(n, 0).Sub(now), time.Second), true
		}
		return time.Minute, true
	}
	return 0, false
}

// get reads one page: GET base+path?params into v.
func (c *Connection) get(ctx context.Context, path string, params url.Values, what string, v any) error {
	u := baseURL(c.s.Host) + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return e
		}
		if errors.Is(err, guard.ErrBlocked) {
			return &Error{Msg: firstLine(err), Err: err}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		cause := err
		var ue *url.Error
		if errors.As(err, &ue) { // the cause, without the request URL (#262)
			cause = ue.Err
		}
		return &Error{Msg: "can't reach GitHub: " + firstLine(cause), Err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return &Error{Msg: "can't read GitHub's answer: " + firstLine(err), Err: err}
	}
	if resp.StatusCode != http.StatusOK {
		e := explain(resp, body, what, c.s.Host, c.clock())
		if e.Login != "" {
			c.tokens.drop(c.s.host())
		}
		return e
	}
	if err := json.Unmarshal(body, v); err != nil {
		return &Error{Msg: "can't read GitHub's answer: " + firstLine(err), Err: err}
	}
	return nil
}

func firstLine(err error) string {
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func (c *Connection) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}
