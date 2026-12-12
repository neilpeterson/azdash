// Package auth is the shared sign-in layer for connectors that make their
// own HTTP requests (#217). A connection's `auth:` block names a method
// (`type`) and holds that method's own settings; the connector hands the
// block to Parse when a file loads and to Open when the connection opens,
// and sends every request through Transport: the read-only guard first,
// then the method's credentials, so a refused request never asks for one.
//
// Methods are written once and work for any such connector. Shipped:
// `none` (the default, for a server that needs no sign-in, such as a
// kubectl port-forward) and `azure` (an Entra ID token from the Azure CLI
// sign-in). The rest are their own issues: kubernetes (#243), aws (#244),
// google (#245), basic and bearer (#246), oauth2 (#248), and certificate
// settings (#247).
//
// termetry never signs in: a method uses another tool's sign-in, and a
// secret is never taken from, or written to, a dashboard file.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"

	"github.com/neilpeterson/termetry/internal/azure"
	"github.com/neilpeterson/termetry/internal/guard"
)

// Key is the connection setting that holds the block.
const Key = "auth"

// Config is a parsed auth block: its method and that method's settings.
type Config struct {
	Type     string
	Settings map[string]any
}

// Options is what a connector says about its source, so a method can sign
// in for it.
type Options struct {
	// AzureScope is the token scope the azure method asks for
	// (prometheus: https://prometheus.monitor.azure.com/.default).
	AzureScope string
	// AzureHosts are the host suffixes the token may go to, each starting
	// with a dot (prometheus: .prometheus.monitor.azure.com). A sign-in is
	// bound to the hosts its audience serves: a file someone shares can't
	// send the viewer's token anywhere else (#260).
	AzureHosts []string
}

// HostIn reports whether host (a name, without a port) ends in one of
// suffixes, each starting with a dot. Case and a trailing dot are ignored.
func HostIn(host string, suffixes []string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, s := range suffixes {
		if len(host) > len(s) && strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

// Hosts lists suffixes for a message: *.a.example or *.b.example.
func Hosts(suffixes []string) string {
	out := make([]string, len(suffixes))
	for i, s := range suffixes {
		out[i] = "*" + s
	}
	return strings.Join(out, " or ")
}

// Signer adds a method's credentials to a request.
type Signer interface {
	// Sign adds credentials to r, which it may change (Transport passes
	// a clone).
	Sign(ctx context.Context, r *http.Request) error
	// Refused is told when the server answered 401, so a cached
	// credential isn't used again; it returns the error to show (nil:
	// the connector words its own).
	Refused() error
}

// method is one sign-in method.
type method struct {
	typ      string
	doc      string         // what it's for, in the schema
	settings map[string]any // its settings' JSON Schema properties
	open     func(Config, Options) (Signer, error)
}

var methods = []method{
	{
		typ: "none", doc: "no sign-in: a server on your own network, or a kubectl port-forward",
		open: func(Config, Options) (Signer, error) { return none{}, nil },
	},
	{
		typ: "azure", doc: "an Entra ID token from your Azure CLI sign-in (az login)",
		open: openAzure,
	},
}

// Types are the methods' names, in order.
func Types() []string {
	out := make([]string, len(methods))
	for i, m := range methods {
		out[i] = m.typ
	}
	return out
}

func find(typ string) (method, bool) {
	i := slices.IndexFunc(methods, func(m method) bool { return m.typ == typ })
	if i < 0 {
		return method{}, false
	}
	return methods[i], true
}

// Parse reads an auth block (nil or absent is none) and checks it, with
// messages for the user.
func Parse(raw json.RawMessage) (Config, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return Config{Type: "none"}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return Config{}, fmt.Errorf("auth: use a block with a type (%s)", strings.Join(Types(), ", "))
	}
	typ, _ := m["type"].(string)
	if typ == "" {
		return Config{}, fmt.Errorf("auth: type is required: use %s", strings.Join(Types(), ", "))
	}
	me, ok := find(typ)
	if !ok {
		return Config{}, fmt.Errorf("auth type %q: use %s", typ, strings.Join(Types(), ", "))
	}
	c := Config{Type: typ, Settings: map[string]any{}}
	var unknown []string
	for k, v := range m {
		if k == "type" {
			continue
		}
		if _, ok := me.settings[k]; !ok {
			unknown = append(unknown, k)
			continue
		}
		c.Settings[k] = v
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return Config{}, fmt.Errorf("auth: unknown setting %q for type %s: it takes only type", unknown[0], typ)
	}
	return c, nil
}

// Open is c's signer.
func (c Config) Open(o Options) (Signer, error) {
	me, ok := find(c.Type)
	if !ok {
		return nil, fmt.Errorf("auth type %q: use %s", c.Type, strings.Join(Types(), ", "))
	}
	return me.open(c, o)
}

// Schema is the auth block's JSON Schema: one object per method.
func Schema() map[string]any {
	var alts []any
	for _, m := range methods {
		props := map[string]any{"type": map[string]any{"const": m.typ, "description": m.doc}}
		for k, v := range m.settings {
			props[k] = v
		}
		alts = append(alts, map[string]any{"type": "object", "additionalProperties": false, "required": []string{"type"}, "properties": props})
	}
	return map[string]any{
		"description": "how the connection signs in (default none): type is the method, and the block holds that method's own settings. Secrets never go in the file.",
		"oneOf":       alts,
	}
}

// Transport sends each request through the guard (checked and audited
// first), then s's credentials, then next (http.DefaultTransport when
// nil).
func Transport(l guard.List, s Signer, next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return l.Transport(signing{s, next})
}

type signing struct {
	s    Signer
	next http.RoundTripper
}

func (t signing) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if err := t.s.Sign(r.Context(), r); err != nil {
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, err
	}
	return t.next.RoundTrip(r)
}

// ---------- none ----------

type none struct{}

func (none) Sign(context.Context, *http.Request) error { return nil }
func (none) Refused() error                            { return nil }

// ---------- azure ----------

// NewCredential is the Azure CLI credential; tests replace it.
var NewCredential = azure.NewCredential

type azureSigner struct {
	scope string
	hosts []string

	mu    sync.Mutex
	cred  azcore.TokenCredential
	token azcore.AccessToken
}

func openAzure(_ Config, o Options) (Signer, error) {
	if o.AzureScope == "" || len(o.AzureHosts) == 0 {
		return nil, errors.New("auth type azure isn't available for this connection type")
	}
	return &azureSigner{scope: o.AzureScope, hosts: o.AzureHosts}, nil
}

// Sign adds a bearer token, reused until two minutes before it expires,
// and only for the hosts the token's audience serves (#260).
func (a *azureSigner) Sign(ctx context.Context, r *http.Request) error {
	if h := r.URL.Hostname(); !HostIn(h, a.hosts) {
		return fmt.Errorf("auth: azure signs in only to %s, and %s isn't one", Hosts(a.hosts), h)
	}
	tok, err := a.get(ctx)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+tok)
	return nil
}

func (a *azureSigner) get(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token.Token != "" && time.Until(a.token.ExpiresOn) > 2*time.Minute {
		return a.token.Token, nil
	}
	if a.cred == nil {
		c, err := NewCredential()
		if err != nil {
			return "", azure.Explain(err, "")
		}
		a.cred = c
	}
	t, err := a.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{a.scope}})
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", azure.Explain(err, "")
	}
	a.token = t
	return t.Token, nil
}

// Refused drops the cached token: the next request asks for a new one.
func (a *azureSigner) Refused() error {
	a.mu.Lock()
	a.token = azcore.AccessToken{}
	a.mu.Unlock()
	return &azure.Error{Kind: azure.KindAuth, Msg: "not signed in to Azure: run az login"}
}
