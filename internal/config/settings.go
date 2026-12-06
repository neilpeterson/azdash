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
	Agent AgentSettings `yaml:"agent"`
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

// LoadSettings reads the settings file; a missing file gives defaults.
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
	return s, nil
}
