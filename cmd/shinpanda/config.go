package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// Settings contain preferences and forward-compatible fields, with a 1 MiB limit.
const maxSettingsBytes = 1 << 20

func readSettingsFile(path string) ([]byte, error) {
	// Check before opening: opening a named pipe may wait for a writer.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("settings must be a regular file")
	}
	if info.Size() > maxSettingsBytes {
		return nil, errors.New("settings file too large (limit 1 MiB)")
	}
	file, err := os.Open(path) // #nosec G304 -- the operator selects this local configuration file.
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	// The file can grow after Stat.
	data, err := io.ReadAll(io.LimitReader(file, maxSettingsBytes+1))
	if len(data) > maxSettingsBytes {
		return nil, errors.New("settings file too large (limit 1 MiB)")
	}
	return data, err
}

// Keep unrecognized fields in their original JSON representation so a toggle
// change preserves settings written by a newer version.
func readSettings(path string) (settings, map[string]json.RawMessage, error) {
	value := defaultSettings()
	fields := make(map[string]json.RawMessage)
	data, err := readSettingsFile(path)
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
	return writeSettingsJSON(path, fields)
}

// resetSettings explicitly replaces a corrupt regular settings file with valid
// defaults. It still refuses directories or special files like named pipes.
func resetSettings(path string, value settings) error {
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("settings must be a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check settings file: %w", err)
	}
	fields := map[string]json.RawMessage{
		"startup_check_enabled": json.RawMessage(strconv.FormatBool(value.StartupCheckEnabled)),
	}
	return writeSettingsJSON(path, fields)
}

func writeSettingsJSON(path string, fields map[string]json.RawMessage) error {
	data, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if len(data) > maxSettingsBytes {
		return errors.New("updated settings file too large (limit 1 MiB)")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return fmt.Errorf("create temporary settings file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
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
