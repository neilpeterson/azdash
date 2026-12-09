package widgets

import (
	"math"
	"testing"

	"github.com/neilpeterson/termetry/internal/config"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
)

func fp(v float64) *float64 { return &v }
func ip(v int) *int         { return &v }

func TestFormat(t *testing.T) {
	cases := []struct {
		c    config.FieldConfig
		v    float64
		want string
	}{
		{config.FieldConfig{}, 12345, "12.3k"}, // automatic: today's rules
		{config.FieldConfig{}, 7, "7"},
		{config.FieldConfig{Unit: "ms"}, 182, "182 ms"},
		{config.FieldConfig{Unit: "MilliSeconds"}, 1234, "1.2 s"}, // Azure's names normalize
		{config.FieldConfig{Unit: "percent"}, 99.52, "99.5%"},
		{config.FieldConfig{Unit: "percent", Decimals: ip(2)}, 99.52, "99.52%"},
		{config.FieldConfig{Unit: "ratio"}, 0.9952, "99.5%"},
		{config.FieldConfig{Unit: "ratio", Decimals: ip(2)}, 0.9952, "99.52%"},
		{config.FieldConfig{Unit: "ratio", Decimals: ip(0)}, 0.5, "50%"},
		{config.FieldConfig{Unit: "ratio"}, 1, "100%"},
		{config.FieldConfig{Decimals: ip(0)}, 7.6, "8"}, // decimals: 0 is honored
		{config.FieldConfig{Decimals: ip(0)}, 12345, "12k"},
		{config.FieldConfig{Decimals: ip(2)}, 7, "7.00"},
		{config.FieldConfig{Decimals: ip(3)}, 1234567, "1.235M"},
		{config.FieldConfig{Unit: "ms", Decimals: ip(2)}, 1234, "1.23 s"},
		{config.FieldConfig{Unit: "ms", Decimals: ip(1)}, 18.25, "18.2 ms"},
		{config.FieldConfig{Unit: "seconds", Decimals: ip(0)}, 0.25, "250 ms"},
		{config.FieldConfig{Unit: "bytes"}, 3.4 * 1024 * 1024, "3.4 MB"},
		{config.FieldConfig{Unit: "bytes", Decimals: ip(2)}, 3.4 * 1024 * 1024, "3.40 MB"},
		{config.FieldConfig{Unit: "bytes", Decimals: ip(0)}, 512, "512 B"},
		{config.FieldConfig{Unit: "bytes/s", Decimals: ip(1)}, 2048, "2.0 KB/s"},
		{config.FieldConfig{Unit: "count/s", Decimals: ip(1)}, 12.34, "12.3/s"},
	}
	for _, c := range cases {
		if got := Format(c.c, c.v); got != c.want {
			t.Errorf("Format(%+v, %v) = %q, want %q", c.c, c.v, got, c.want)
		}
	}
}

func TestLevel(t *testing.T) {
	low := config.FieldConfig{Thresholds: &config.Thresholds{Warn: fp(200), Critical: fp(500)}}
	high := config.FieldConfig{Thresholds: &config.Thresholds{Good: "high", Warn: fp(0.99), Critical: fp(0.95)}}
	warnOnly := config.FieldConfig{Thresholds: &config.Thresholds{Warn: fp(10)}}
	critOnly := config.FieldConfig{Thresholds: &config.Thresholds{Good: "high", Critical: fp(1)}}
	cases := []struct {
		name string
		c    config.FieldConfig
		v    any
		want Level
	}{
		{"no thresholds", config.FieldConfig{}, 1e9, NoLevel},
		{"low below warn", low, 199.9, OK},
		{"low at warn", low, 200.0, Warn},
		{"low between", low, 499.0, Warn},
		{"low at critical", low, 500.0, Critical},
		{"low above critical", low, 9000.0, Critical},
		{"low negative", low, -5.0, OK},
		{"high above warn", high, 0.995, OK},
		{"high at warn", high, 0.99, Warn},
		{"high between", high, 0.97, Warn},
		{"high at critical", high, 0.95, Critical},
		{"high below critical", high, 0.5, Critical},
		{"warn only, at", warnOnly, 10.0, Warn},
		{"warn only, far past", warnOnly, 1e6, Warn},
		{"warn only, below", warnOnly, 9.0, OK},
		{"critical only, at", critOnly, 1.0, Critical},
		{"critical only, above", critOnly, 2.0, OK},
		{"missing", low, nil, NoLevel},
		{"NaN", low, math.NaN(), NoLevel},
		{"text", low, "n/a", NoLevel},
		{"bool", low, true, NoLevel},
		{"numeric string", low, " 600 ", Critical},
		{"int", low, 250, Warn},
		{"int64", low, int64(100), OK},
	}
	for _, c := range cases {
		if got := LevelOf(c.c, c.v); got != c.want {
			t.Errorf("%s: LevelOf(%v) = %s, want %s", c.name, c.v, got, c.want)
		}
	}
}

func TestLevelColor(t *testing.T) {
	for _, th := range theme.Named {
		if c, ok := LevelColor(Warn, th); !ok || c != render.StatusWarn {
			t.Errorf("%s warn: %v %v", th.Name, c, ok)
		}
		if c, ok := LevelColor(Critical, th); !ok || c != render.StatusError {
			t.Errorf("%s critical: %v %v", th.Name, c, ok)
		}
		for _, l := range []Level{NoLevel, OK} {
			if _, ok := LevelColor(l, th); ok {
				t.Errorf("%s %s: should keep the widget's color", th.Name, l)
			}
		}
	}
}

func TestScale(t *testing.T) {
	cases := []struct {
		name   string
		c      config.FieldConfig
		v      float64
		lo, hi float64
		want   float64
	}{
		{"auto", config.FieldConfig{}, 50, 0, 200, 0.25},
		{"auto top", config.FieldConfig{}, 200, 0, 200, 1},
		{"auto clamps", config.FieldConfig{}, 300, 0, 200, 1},
		{"at min", config.FieldConfig{Min: fp(10)}, 10, 0, 110, 0},
		{"below min", config.FieldConfig{Min: fp(10)}, 5, 0, 110, 0},
		{"min", config.FieldConfig{Min: fp(10)}, 60, 0, 110, 0.5},
		{"max", config.FieldConfig{Max: fp(1000)}, 250, 0, 200, 0.25},
		{"min and max", config.FieldConfig{Min: fp(-1), Max: fp(1)}, 0, 0, 5, 0.5},
		{"empty scale", config.FieldConfig{}, 5, 0, 0, 0},
		{"NaN", config.FieldConfig{}, math.NaN(), 0, 10, 0},
	}
	for _, c := range cases {
		if got := Scale(c.c, c.v, c.lo, c.hi); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: Scale = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestColorsStable (#111): a category takes the next palette color the
// first time it's seen and keeps it, whatever its rank later.
func TestColorsStable(t *testing.T) {
	var c Colors
	for i, k := range []string{"eastus", "westus", "northeurope"} {
		if c.For(k) != render.Flat(Palette[i]) {
			t.Errorf("%s: %v", k, c.For(k))
		}
	}
	if c.For("northeurope") != render.Flat(Palette[2]) || c.For("eastus") != render.Flat(Palette[0]) {
		t.Error("a re-ranked category keeps its color")
	}
	for i := range len(Palette) * 2 {
		c.For(string(rune('a' + i)))
	}
	if Other(theme.Default) != render.Other {
		t.Error("other is slate in every theme")
	}
}
