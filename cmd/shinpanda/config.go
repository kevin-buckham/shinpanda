package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

type settings struct {
	StartupCheckEnabled bool
}

func defaultSettings() settings {
	return settings{StartupCheckEnabled: true}
}

func defaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user configuration: %w", err)
	}
	return filepath.Join(dir, "shinpanda", "settings.json"), nil
}

func loadSettings(path string) (settings, error) {
	value, _, err := readSettings(path)
	return value, err
}

// Keep unrecognized fields in their original JSON representation so a toggle
// change preserves settings written by a newer version.
func readSettings(path string) (settings, map[string]json.RawMessage, error) {
	value := defaultSettings()
	fields := make(map[string]json.RawMessage)
	data, err := os.ReadFile(path) // #nosec G304 -- path is the local configuration file selected by the operator.
	if errors.Is(err, os.ErrNotExist) {
		return value, fields, nil
	}
	if err != nil {
		return settings{}, nil, fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return settings{}, nil, fmt.Errorf("decode settings: %w", err)
	}
	if fields == nil {
		return settings{}, nil, errors.New("settings must be a JSON object")
	}
	if raw, ok := fields["startup_check_enabled"]; ok {
		switch string(raw) {
		case "true":
			value.StartupCheckEnabled = true
		case "false":
			value.StartupCheckEnabled = false
		default:
			return settings{}, nil, errors.New("startup_check_enabled must be a boolean")
		}
	}
	return value, fields, nil
}

func saveSettings(path string, value settings) error {
	_, fields, err := readSettings(path)
	if err != nil {
		return err
	}
	fields["startup_check_enabled"] = json.RawMessage(strconv.FormatBool(value.StartupCheckEnabled))
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return fmt.Errorf("create temporary settings file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(fields)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("close settings: %w", closeErr)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace settings: %w", err)
	}
	return nil
}
