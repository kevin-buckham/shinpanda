package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStartupCheckSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	got, err := loadSettings(path)
	if err != nil || !got.StartupCheckEnabled {
		t.Fatalf("missing config: %+v, %v", got, err)
	}
	if err := saveSettings(path, settings{StartupCheckEnabled: false}); err != nil {
		t.Fatal(err)
	}
	got, err = loadSettings(path)
	if err != nil || got.StartupCheckEnabled {
		t.Fatalf("disabled config: %+v, %v", got, err)
	}
	if err := os.WriteFile(path, []byte(`{"future":{"number":9007199254740993}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = loadSettings(path)
	if err != nil || !got.StartupCheckEnabled {
		t.Fatalf("missing setting: %+v, %v", got, err)
	}
	if err := saveSettings(path, got); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path) // #nosec G304 -- path belongs to the test temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	var persisted struct {
		Startup bool `json:"startup_check_enabled"`
		Future  struct{ Number int64 }
	}
	if err := json.Unmarshal(b, &persisted); err != nil || !persisted.Startup || persisted.Future.Number != 9007199254740993 {
		t.Fatalf("saved settings: %s, %v", b, err)
	}
}

func TestMalformedSettingsSurviveSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, body := range []string{"{", "null", "[]", `{"startup_check_enabled":"false"}`, `{"startup_check_enabled":null}`} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadSettings(path); err == nil {
			t.Errorf("loaded %q", body)
		}
		if err := saveSettings(path, defaultSettings()); err == nil {
			t.Errorf("overwrote %q", body)
		}
		got, err := os.ReadFile(path) // #nosec G304 -- path belongs to the test temporary directory.
		if err != nil || string(got) != body {
			t.Fatalf("settings changed to %q, %v", got, err)
		}
	}
}

func TestDefaultConfigPath(t *testing.T) {
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path, err := defaultConfigPath()
	if err != nil || path != filepath.Join(dir, "shinpanda", "settings.json") {
		t.Fatalf("config path %q, %v", path, err)
	}
}
