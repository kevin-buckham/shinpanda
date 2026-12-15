package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/startupcheck"
	"github.com/kevin-buckham/shinpanda/internal/storagecheck"
)

func TestStartupCheckRunsOnceAndWarningsReachStatusPage(t *testing.T) {
	dir := t.TempDir()
	started, release := make(chan string, 1), make(chan struct{})
	size := uint64(3 << 30)
	s := startCheck(dir, true, func(path string) startupcheck.Report {
		started <- path
		<-release
		return startupcheck.Report{Report: storagecheck.Report{AvailableMemoryBytes: &size, AvailableBytes: &size, WriteSyncBytes: 65536, WriteSyncSamples: []time.Duration{10 * time.Millisecond}, Warnings: []string{"Test disk warning"}}}
	})
	if got := <-started; got != dir {
		t.Fatalf("scanned %q", got)
	}
	quit := false
	h := testStatusHandler(s, "127.0.0.1:54321", filepath.Join(dir, "settings.json"), defaultSettings(), nil, func() { quit = true })
	request := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:54321"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	early := request("GET", "/status")
	if early.Code != 200 || early.Header().Get("Refresh") == "" {
		t.Fatal("startup blocked on storage check")
	}
	s.started = time.Now().Add(-3 * time.Second)
	slow := request("GET", "/status")
	if slow.Header().Get("Refresh") != "" || !strings.Contains(slow.Body.String(), "Check again") {
		t.Fatal("slow check keeps reloading the operator window")
	}
	close(release)
	<-s.done
	for range 2 {
		page := request("GET", "/status")
		for _, v := range []string{"Available memory", "3.0 GiB", "Disk space available", "10.0 ms", "Test disk warning"} {
			if !strings.Contains(page.Body.String(), v) {
				t.Fatalf("status omitted %q", v)
			}
		}
		if page.Header().Get("Refresh") != "" {
			t.Fatal("completed report refreshes")
		}
	}
	select {
	case <-started:
		t.Fatal("page reload repeated laptop scan")
	default:
	}
	if request("GET", "/quit").Code != http.StatusMethodNotAllowed || quit {
		t.Fatal("GET quit the server")
	}
	foreign := httptest.NewRequest("POST", "http://127.0.0.1:54321/quit", nil)
	foreign.Header.Set("Origin", "http://example.invalid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, foreign)
	if quit || w.Code != http.StatusForbidden {
		t.Fatal("cross-origin quit accepted")
	}
	if request("POST", "/quit").Code != 200 || !quit {
		t.Fatal("Quit failed")
	}
}

func TestDisabledScanAndAppToggle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := startCheck(dir, false, func(string) startupcheck.Report { panic("disabled scan invoked") })
	h := testStatusHandler(s, "127.0.0.1:54321", path, settings{}, nil, func() {})
	post := func(v string) int {
		r := httptest.NewRequest("POST", "http://127.0.0.1:54321/settings", strings.NewReader(url.Values{"enabled": {v}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, enabled := range []string{"on", "off"} {
		if got := post(enabled); got != 303 {
			t.Fatalf("toggle %s got %d", enabled, got)
		}
		v, err := loadSettings(path)
		if err != nil || v.StartupCheckEnabled != (enabled == "on") {
			t.Fatalf("on disk %+v %v", v, err)
		}
	}
	if got := post("bogus"); got != 400 {
		t.Fatalf("invalid setting accepted: %d", got)
	}
}

func testStatusHandler(s *scan, host, path string, prefs settings, err error, quit func()) http.Handler {
	mux := http.NewServeMux()
	mountStatus(mux, s, path, prefs, err, quit)
	return protectLocal(host, mux)
}

func TestCorruptSettingsCanBeResetFromStatusPage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := startCheck(dir, false, nil)
	h := testStatusHandler(s, "127.0.0.1:54321", path, settings{}, errors.New("decode settings"), func() {})
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest("GET", "http://127.0.0.1:54321/status", nil))
	if !strings.Contains(page.Body.String(), "Reset settings to defaults") {
		t.Fatal("status page did not offer reset action for corrupt settings")
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:54321/settings", strings.NewReader(url.Values{"action": {"reset"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("reset status = %d", w.Code)
	}
	loaded, err := loadSettings(path)
	if err != nil || !loaded.StartupCheckEnabled {
		t.Fatalf("after reset: %+v, %v", loaded, err)
	}
}

func TestProjectMarksHandlesEncho(t *testing.T) {
	m := core.Match{RedID: "r", WhiteID: "w"}
	got := projectMarks(m, []core.ScoreMark{
		{Kind: core.PointAwarded, CompetitorID: "r", Target: "men"},
		{Kind: core.EnchoStarted},
		{Kind: core.HansokuGiven, CompetitorID: "w"},
	})
	if len(got) != 3 || got[1].Side != "" || got[1].Type != "encho" || got[2].Side != "white" || got[2].Type != "hansoku" {
		t.Fatalf("unexpected projected marks: %+v", got)
	}
}
