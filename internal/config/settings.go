package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Settings are per-user, not per-dashboard (settings.yaml in ConfigDir).
type Settings struct {
	// Connections are shared by every dashboard, in the same shape as a
	// dashboard file's connections:. A dashboard that declares the same
	// name wins.
	Connections map[string]Connection `yaml:"connections,omitempty"`
	Agent       AgentSettings         `yaml:"agent"`
}

// AgentSettings configure the chat agent.
type AgentSettings struct {
	// Model picks a Copilot model; empty uses Copilot's default.
	Model string `yaml:"model,omitempty"`
	// SendData allows metric values and log rows to be sent to the model.
	// Off by default: only the dashboard file and tool results are sent.
	SendData bool `yaml:"sendData,omitempty"`
}

// SettingsPath is the user settings file.
func SettingsPath() string { return filepath.Join(ConfigDir(), "settings.yaml") }

// LoadSettings reads the settings file and checks its connections; a
// missing file gives defaults. It doesn't share the connections: SetShared
// does that.
func LoadSettings() (Settings, error) {
	var s Settings
	data, err := os.ReadFile(SettingsPath())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil && err.Error() != "EOF" {
		return s, fmt.Errorf("%s: %v", SettingsPath(), err)
	}
	if errs := checkConnections(s.Connections); len(errs) > 0 {
		return s, fmt.Errorf("%s: %w", SettingsPath(), errors.Join(errs...))
	}
	return s, nil
}

// shared are settings.yaml's connections, known to every dashboard.
var shared map[string]Connection

// SetShared makes connections (settings.yaml's) known to every dashboard:
// Dashboard.Connection finds them when the file doesn't declare the name.
// cmd/azdash calls it once at startup, before loading a dashboard.
func SetShared(connections map[string]Connection) { shared = connections }
