package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/session"
)

func TestClubFlowSurvivesClosingTheApp(t *testing.T) {
	dir := t.TempDir()
	host := "127.0.0.1:12345"
	var app http.Handler
	reopen := func() func() {
		service, err := session.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		app = appHandler(startCheck(dir, false, nil), host, filepath.Join(dir, "settings.json"), settings{}, nil, func() {}, service)
		return func() {
			if err := service.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	request := func(method, path, body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(w, r)
		if w.Code != 200 && w.Code != 201 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	closeApp := reopen()
	created := request("POST", "/api/sessions", `{"requestID":"first","name":"Sunday practice"}`)
	path := "/api/sessions/" + created["id"].(string)
	registration := `{"action":"register","requestID":"reviewed","group":"Juniors","people":[{"name":"Fern, Lake","given":"Lake","family":"Fern"},{"name":"Sol"}]}`
	request("POST", path, registration)
	started := request("POST", path, `{"action":"start","requestID":"pair-one","red":"Red One","white":"White Two"}`)
	bout := started["activeBout"].(string)
	mark := `{"action":"mark","requestID":"first-mark","boutID":"` + bout + `","side":"red","type":"men","initials":"AB"}`
	request("POST", path, mark)
	closeApp()
	closeApp = reopen()
	request("POST", path, mark)
	registered := request("POST", path, registration)["roster"].([]any)
	reviewed := 0
	for _, item := range registered {
		person := item.(map[string]any)
		if person["name"] == "Fern, Lake" && person["given"] == "Lake" && person["family"] == "Fern" {
			reviewed++
		}
	}
	if reviewed != 1 {
		t.Fatalf("restored registration %+v", registered)
	}
	state := request("GET", path, "")
	row := state["bouts"].([]any)[0].(map[string]any)
	if row["redPoints"] != float64(1) || state["activeBout"] != bout {
		t.Fatalf("restored bout %+v", row)
	}
	request("POST", path, `{"action":"confirm","requestID":"confirm","boutID":"`+bout+`","winner":"red","initials":"CD"}`)
	closeApp()
	defer reopen()()
	row = request("GET", path, "")["bouts"].([]any)[0].(map[string]any)
	if row["winner"] != "red" || row["initials"] != "CD" {
		t.Fatalf("missing result %+v", row)
	}
}

func TestHTTPStatusCodesAndStructuredErrors(t *testing.T) {
	dir := t.TempDir()
	host := "127.0.0.1:12345"
	service, err := session.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	app := appHandler(startCheck(dir, false, nil), host, filepath.Join(dir, "settings.json"), settings{}, nil, func() {}, service)

	call := func(method, path, body string) (int, map[string]string) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(w, r)
		var out map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	// Unknown field on POST /api/sessions must be rejected with 400 validation.
	if code, body := call("POST", "/api/sessions", `{"requestID":"r1","name":"Club","marks":[]}`); code != http.StatusBadRequest || body["code"] != "validation" {
		t.Fatalf("unexpected create rejection: %d %+v", code, body)
	}
	// Missing session must return 404 not_found without leaking raw SQL errors.
	if code, body := call("GET", "/api/sessions/does-not-exist", ""); code != http.StatusNotFound || body["code"] != "not_found" || strings.Contains(body["error"], "sql:") {
		t.Fatalf("unexpected 404 response: %d %+v", code, body)
	}
	// Create a session and verify validation (400) vs missing undo mark (404).
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "http://"+host+"/api/sessions", strings.NewReader(`{"requestID":"c1","name":"Club"}`))
	r.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(w, r)
	var created map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/sessions/" + created["id"].(string)
	if code, body := call("POST", path, `{"action":"bogus","requestID":"b1"}`); code != http.StatusBadRequest || body["code"] != "validation" {
		t.Fatalf("unexpected bogus action: %d %+v", code, body)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(`{"action":"start","requestID":"s1","red":"Ada","white":"Bea"}`))
	r.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(w, r)
	var started map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &started)
	bout := started["activeBout"].(string)
	if code, body := call("POST", path, `{"action":"undo","requestID":"u1","boutID":"`+bout+`","target":"missing/99","previous":"missing/99","reason":"mistake","initials":"AB"}`); code != http.StatusNotFound || body["code"] != "not_found" || strings.Contains(body["error"], "sql:") {
		t.Fatalf("unexpected missing mark response: %d %+v", code, body)
	}
	// Mark + undo with Torikeshi and verify HTTP history displays human-readable label (not raw snake_case).
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(`{"action":"mark","requestID":"m1","boutID":"`+bout+`","side":"red","type":"men","initials":"AB"}`))
	r.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(w, r)
	var marked map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &marked)
	rev := marked["bouts"].([]any)[0].(map[string]any)["revision"].(string)
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(`{"action":"undo","requestID":"u2","boutID":"`+bout+`","target":"`+rev+`","previous":"`+rev+`","reason":"torikeshi","initials":"AB"}`))
	r.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("undo failed: %d %s", w.Code, w.Body)
	}
	var undone map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &undone)
	hist := undone["bouts"].([]any)[0].(map[string]any)["history"].([]any)
	reason := hist[len(hist)-1].(map[string]any)["reason"].(string)
	if reason != "Torikeshi (referee cancelled point)" {
		t.Fatalf("expected human-readable undo reason, got %q", reason)
	}
}

func TestDisplayPublicProjectionPrivacyAndStates(t *testing.T) {
	dir := t.TempDir()
	host := "127.0.0.1:54321"
	svc, err := session.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	app := appHandler(startCheck(dir, false, nil), host, filepath.Join(dir, "settings.json"), settings{}, nil, func() {}, svc)

	post := func(path, body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(w, r)
		if w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Fatalf("POST %s -> %d: %s", path, w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	created := post("/api/sessions", `{"requestID":"d1","name":"UVic Taikai","mode":"taikai","attributionPolicy":"all"}`)
	sid := created["id"].(string)
	sessPath := "/api/sessions/" + sid

	// Start a bout and record via paper as winner-only Kiken (injury withdrawal)
	// with operator full name — verify NONE of those private fields leak to /api/display/{id}
	// and that scoreKnown=false is preserved.
	started := post(sessPath, `{"action":"start","requestID":"d2","red":"Mara Chen","white":"Emi Kato"}`)
	boutID := started["activeBout"].(string)
	post(sessPath, `{"action":"paper","requestID":"d3","boutID":"`+boutID+`","winner":"kiken:white:opponent_foul","scoreKnown":false,"initials":"Kevin Buckham","reason":"Private medical note"}`)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://"+host+"/api/display/"+sid, nil)
	app.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/display -> %d: %s", w.Code, w.Body.String())
	}
	raw := w.Body.String()
	for _, forbidden := range []string{"Kevin Buckham", "opponent_foul", "Private medical note", "kikenCause", "initials", "history"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("/api/display leaked private field %q in %s", forbidden, raw)
		}
	}
	var pub map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &pub); err != nil {
		t.Fatal(err)
	}
	if pub["formal"] != true {
		t.Fatalf("expected formal=true for taikai mode, got %v", pub["formal"])
	}
	last := pub["lastCompleted"].(map[string]any)
	if last["scoreKnown"] != false || last["outcomeKind"] != "kiken" {
		t.Fatalf("expected winner-only kiken projection, got %+v", last)
	}
}

func TestDisplayRouteAndAssets(t *testing.T) {
	dir := t.TempDir()
	host := "127.0.0.1:54321"
	svc, err := session.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	app := appHandler(startCheck(dir, false, nil), host, filepath.Join(dir, "settings.json"), settings{}, nil, func() {}, svc)

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/display", "/display.js"},
		{"/display?session=abc", "/display.css"},
		{"/display.js", "shinpanda.live"},
		{"/display.css", ".tv-root"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://"+host+tc.path, nil)
		app.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d: %s", tc.path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("GET %s missing %q", tc.path, tc.want)
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
			t.Fatalf("GET %s missing strict CSP: %q", tc.path, csp)
		}
	}
}
