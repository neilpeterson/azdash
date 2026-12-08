// Package guard enforces termetry's read-only guarantee against Azure. Every
// Azure client is built with Policy in its pipeline (see internal/azure); the
// policy checks each request against a fixed allowlist before it is sent and
// fails closed. It does not depend on the RBAC of the signed-in identity.
package guard

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/neilpeterson/termetry/internal/config"
)

// ErrBlocked is wrapped by every refusal.
var ErrBlocked = errors.New("blocked by termetry's read-only guard")

const armHost = "management.azure.com"

// Allowed POST endpoints (spec component 16, item 2). Everything else that
// isn't a GET on ARM is refused.
var postAllow = []struct {
	host *regexp.Regexp
	path *regexp.Regexp
}{
	// Log Analytics query, resource-centric and workspace.
	{regexp.MustCompile(`^api\.loganalytics\.(io|azure\.com)$`), regexp.MustCompile(`(?i)^/v1/subscriptions/[^/]+/resourcegroups/[^/]+/providers/.+/query$`)},
	{regexp.MustCompile(`^api\.loganalytics\.(io|azure\.com)$`), regexp.MustCompile(`(?i)^/v1/workspaces/[^/]+/query$`)},
	// Resource Graph (the agent's find_resources).
	{regexp.MustCompile(`^management\.azure\.com$`), regexp.MustCompile(`(?i)^/providers/Microsoft\.ResourceGraph/resources$`)},
	// Metrics batch (listed for later).
	{regexp.MustCompile(`^[a-z0-9-]+\.metrics\.monitor\.azure\.com$`), regexp.MustCompile(`(?i)^/subscriptions/[^/]+/metrics:getBatch$`)},
}

// Secret-returning operations are refused even as reads (item 3).
var secretRE = regexp.MustCompile(`(?i)/(listKeys|listSecrets|listCredentials?|listConnectionStrings|listAdminKeys|listQueryKeys|listAccountSas|listServiceSas|regenerateKey|listKeyValue|getKeys|secrets|config/appsettings|config/connectionstrings|config/publishingcredentials|listsecrets|listValue)(/|$)`)

// Check decides whether a request may be sent.
func Check(method string, u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	path := u.EscapedPath()
	if dec, err := url.PathUnescape(path); err == nil {
		path = dec
	}
	if u.Scheme != "https" {
		return fmt.Errorf("%w: %s %s (not https)", ErrBlocked, method, redact(u))
	}
	if secretRE.MatchString(path) {
		return fmt.Errorf("%w: %s %s (returns secrets)", ErrBlocked, method, redact(u))
	}
	switch method {
	case http.MethodGet:
		if host == armHost {
			return nil
		}
	case http.MethodPost:
		for _, a := range postAllow {
			if a.host.MatchString(host) && a.path.MatchString(path) {
				return nil
			}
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

type checkPolicy struct{}

func (checkPolicy) Do(req *policy.Request) (*http.Response, error) {
	r := req.Raw()
	err := Check(r.Method, r.URL)
	Audit(r.Method, r.URL, err)
	if err != nil {
		return nil, err
	}
	return req.Next()
}

// Policy is the azcore pipeline policy that enforces Check and writes the
// audit log. internal/azure adds it to every client.
func Policy() policy.Policy { return checkPolicy{} }

// ---------- audit log ----------

var audit struct {
	sync.Mutex
	path string
	f    *os.File
	off  bool
}

// AuditPath is the audit log file.
func AuditPath() string {
	audit.Lock()
	defer audit.Unlock()
	if audit.path == "" {
		audit.path = filepath.Join(config.StateDir(), "audit.log")
	}
	return audit.path
}

// SetAuditPath points the log elsewhere ("" disables it); for tests.
func SetAuditPath(p string) {
	audit.Lock()
	defer audit.Unlock()
	if audit.f != nil {
		audit.f.Close()
		audit.f = nil
	}
	audit.path, audit.off = p, p == ""
}

// Audit appends one line per outbound request: time, verdict, method and URL
// without the query string. Never bodies or tokens.
func Audit(method string, u *url.URL, err error) {
	p := AuditPath()
	audit.Lock()
	defer audit.Unlock()
	if audit.off {
		return
	}
	if audit.f == nil {
		if e := os.MkdirAll(filepath.Dir(p), 0o700); e != nil {
			return
		}
		f, e := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if e != nil {
			return
		}
		audit.f = f
	}
	verdict := "allow"
	if err != nil {
		verdict = "BLOCK"
	}
	fmt.Fprintf(audit.f, "%s %s %s %s\n", time.Now().UTC().Format(time.RFC3339), verdict, method, redact(u))
}
