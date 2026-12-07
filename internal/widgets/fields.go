package widgets

import (
	"strings"

	"github.com/neilpeterson/azdash/internal/config"
	"github.com/neilpeterson/azdash/internal/frame"
)

// Settings resolves a field's settings: the pane's overrides for its name
// over the pane's defaults, with the unit falling back to the one the
// connection reported. Display "" reads as auto.
func Settings(fs *config.Fields, f frame.Field) config.FieldConfig {
	c := fs.For(f.Name)
	if c.Unit == "" {
		c.Unit = f.Config.Unit
	}
	if c.Display == "" {
		c.Display = "auto"
	}
	return c
}

// StatusName reports whether a column name reads like an HTTP status code
// (responseCode, statusCode, resultCode): display auto shows it as status.
func StatusName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "responsecode") || strings.Contains(n, "statuscode") || n == "resultcode"
}

// DurationName reports whether a column name reads like a duration
// (…duration…, …ms): display auto shows it as a meter.
func DurationName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "duration") || strings.HasSuffix(n, "ms")
}
