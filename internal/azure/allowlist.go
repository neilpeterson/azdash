package azure

import (
	"regexp"

	"github.com/neilpeterson/termetry/internal/guard"
)

// Allowlist is the azure connector's read-only allowlist (spec component
// 16, item 2): GET on ARM, and only the known read-only POSTs. Reads that
// return secrets are refused even as GETs (item 3). Every Azure client is
// built with it (ClientOptions).
var Allowlist = guard.List{
	Name: "azure",
	Allow: []guard.Rule{
		{Method: "GET", Host: regexp.MustCompile(`^management\.azure\.com$`), Path: regexp.MustCompile(`^/`)},
		// Log Analytics query, resource-centric and workspace.
		{Method: "POST", Host: regexp.MustCompile(`^api\.loganalytics\.(io|azure\.com)$`), Path: regexp.MustCompile(`(?i)^/v1/subscriptions/[^/]+/resourcegroups/[^/]+/providers/.+/query$`)},
		{Method: "POST", Host: regexp.MustCompile(`^api\.loganalytics\.(io|azure\.com)$`), Path: regexp.MustCompile(`(?i)^/v1/workspaces/[^/]+/query$`)},
		// Metrics batch (#80).
		{Method: "POST", Host: regexp.MustCompile(`^[a-z0-9-]+\.metrics\.monitor\.azure\.com$`), Path: regexp.MustCompile(`(?i)^/subscriptions/[^/]+/metrics:getBatch$`)},
	},
	Deny: []*regexp.Regexp{
		regexp.MustCompile(`(?i)/(listKeys|listSecrets|listCredentials?|listConnectionStrings|listAdminKeys|listQueryKeys|listAccountSas|listServiceSas|regenerateKey|listKeyValue|getKeys|secrets|config/appsettings|config/connectionstrings|config/publishingcredentials|listsecrets|listValue)(/|$)`),
	},
}
