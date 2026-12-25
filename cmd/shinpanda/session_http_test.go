package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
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

func TestRehearsalFixesAPI(t *testing.T) {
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

	created := post("/api/sessions", `{"requestID":"rf1","name":"Rehearsal Check","mode":"club"}`)
	sid := created["id"].(string)
	sessPath := "/api/sessions/" + sid

	post(sessPath, `{"action":"register","requestID":"rf2","group":"Juniors","dojo":"UVIC","names":["Sam Lee","Sam Lee","Maya Chen"]}`)
	post(sessPath, `{"action":"register","requestID":"rf3","group":"Adults","dojo":"SFU","names":["Owen Reid","Emi Kato"]}`)
	post(sessPath, `{"action":"prepare","requestID":"rf4","group":"Juniors","format":"round-robin"}`)
	detail := post(sessPath, `{"action":"prepare","requestID":"rf5","group":"Adults","format":"round-robin"}`)

	// Blank court sheets: division filter + compact duplicate name (no double UVIC or redundant Juniors).
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/api/sessions/"+sid+"/sheets?division=Juniors", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET sheets -> %d: %s", w.Code, w.Body.String())
	}
	html := w.Body.String()
	if !strings.Contains(html, "Sam Lee (#1)") {
		t.Fatalf("expected cleaned duplicate name Sam Lee (#1) on sheet, got:\n%s", html)
	}
	if strings.Contains(html, "Sam Lee · Juniors") {
		t.Fatalf("sheet should not repeat division/dojo in duplicate name:\n%s", html)
	}
	if strings.Contains(html, "Owen Reid") {
		t.Fatalf("division=Juniors sheet should not include Adults competitor Owen Reid")
	}

	// Start Adults bout live and finish by self-caused Kiken -> desk score should reflect awarded 2-0.
	queue := detail["queue"].([]any)
	var adultsRow, juniorsRow map[string]any
	for _, raw := range queue {
		q := raw.(map[string]any)
		if q["group"] == "Adults" && adultsRow == nil {
			adultsRow = q
		}
		if q["group"] == "Juniors" && juniorsRow == nil {
			juniorsRow = q
		}
	}
	post(sessPath, `{"action":"call","requestID":"rf6","boutID":"`+adultsRow["id"].(string)+`","redID":"`+adultsRow["redID"].(string)+`","whiteID":"`+adultsRow["whiteID"].(string)+`"}`)
	afterKiken := post(sessPath, `{"action":"confirm","requestID":"rf7","boutID":"`+adultsRow["id"].(string)+`","winner":"kiken:white:self"}`)
	bouts := afterKiken["bouts"].([]any)
	b0 := bouts[0].(map[string]any)
	if b0["redPoints"].(float64) != 2 || b0["whitePoints"].(float64) != 0 {
		t.Fatalf("expected desk kiken awarded score 2-0, got %v-%v", b0["redPoints"], b0["whitePoints"])
	}

	// Record an off-court Juniors paper result -> must NOT hijack TV lastCompleted from the live Adults bout!
	post(sessPath, `{"action":"paper","requestID":"rf8","boutID":"`+juniorsRow["id"].(string)+`","redID":"`+juniorsRow["redID"].(string)+`","whiteID":"`+juniorsRow["whiteID"].(string)+`","winner":"red","scoreKnown":false}`)
	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/api/display/"+sid, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/display -> %d", w.Code)
	}
	var disp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &disp); err != nil {
		t.Fatal(err)
	}
	last := disp["lastCompleted"].(map[string]any)
	if last["id"] != adultsRow["id"] {
		t.Fatalf("off-court paper entry hijacked TV lastCompleted: got %v, want live bout %v", last["id"], adultsRow["id"])
	}

	// Backup download endpoint returns valid SQLite bytes and rejects invalid filenames and symlinks.
	bk := post("/api/sessions/"+sid+"/backup", `{}`)
	fname := bk["filename"].(string)
	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/api/backups/"+fname, nil))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "SQLite format 3") {
		t.Fatalf("GET /api/backups/%s -> %d (len=%d)", fname, w.Code, w.Body.Len())
	}
	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/api/backups/not-a-db.txt", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-sqlite backup filename, got %d", w.Code)
	}
	// Symlink inside backups/ must be refused (skip only if OS denies creating symlinks).
	outside := filepath.Join(dir, "secret.sqlite")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "backups", "escape.sqlite")); err == nil {
		w = httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/api/backups/escape.sqlite", nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for symlink backup, got %d: %s", w.Code, w.Body.String())
		}
	}
}

func TestKikenAndFusenScoreIntegrity(t *testing.T) {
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

	created := post("/api/sessions", `{"requestID":"kf1","name":"Kiken Integrity","mode":"club"}`)
	sid := created["id"].(string)
	sessPath := "/api/sessions/" + sid

	// 1. Live 2-0 Red win corrected to Red injured (self) with 0-0 pre-stoppage -> White wins 0-2 (NOT 2-2!).
	s1 := post(sessPath, `{"action":"start","requestID":"kf2","red":"A","white":"B"}`)
	b1ID := s1["activeBout"].(string)
	post(sessPath, `{"action":"mark","requestID":"kf3","boutID":"`+b1ID+`","side":"red","type":"men"}`)
	post(sessPath, `{"action":"mark","requestID":"kf4","boutID":"`+b1ID+`","side":"red","type":"kote"}`)
	c1 := post(sessPath, `{"action":"confirm","requestID":"kf5","boutID":"`+b1ID+`","winner":"red"}`)
	rev1 := c1["bouts"].([]any)[0].(map[string]any)["revision"].(string)

	corrKiken := post(sessPath, `{"action":"correct","requestID":"kf6","boutID":"`+b1ID+`","previous":"`+rev1+`","winner":"kiken:red:self","scoreKnown":true,"redPoints":0,"whitePoints":0}`)
	kb := corrKiken["bouts"].([]any)[0].(map[string]any)
	if kb["winner"] != "white" || kb["redPoints"].(float64) != 0 || kb["whitePoints"].(float64) != 2 || kb["rawRedPoints"].(float64) != 0 || kb["rawWhitePoints"].(float64) != 0 {
		t.Fatalf("2-0 -> kiken expected white 0-2 (raw 0-0), got %+v", kb)
	}

	// 2. Correcting Kiken -> Hantei using rawRedPoints/rawWhitePoints (0-0) keeps 0-0 (does not turn 0-2 award into scored points).
	rev2 := kb["revision"].(string)
	corrHantei := post(sessPath, `{"action":"correct","requestID":"kf7","boutID":"`+b1ID+`","previous":"`+rev2+`","winner":"red-hantei","scoreKnown":true,"redPoints":0,"whitePoints":0}`)
	hb := corrHantei["bouts"].([]any)[0].(map[string]any)
	if hb["winner"] != "red" || hb["outcomeKind"] != "hantei" || hb["redPoints"].(float64) != 0 || hb["whitePoints"].(float64) != 0 {
		t.Fatalf("kiken -> hantei expected red hantei 0-0, got %+v", hb)
	}

	// 3. Correcting 2-0 Red win -> white-fusen with explicit 0-0 raw -> White wins 0-2 (NOT 2-2!).
	s2 := post(sessPath, `{"action":"start","requestID":"kf8","red":"C","white":"D"}`)
	b2ID := s2["activeBout"].(string)
	post(sessPath, `{"action":"mark","requestID":"kf9","boutID":"`+b2ID+`","side":"red","type":"men"}`)
	post(sessPath, `{"action":"mark","requestID":"kf10","boutID":"`+b2ID+`","side":"red","type":"kote"}`)
	c2 := post(sessPath, `{"action":"confirm","requestID":"kf11","boutID":"`+b2ID+`","winner":"red"}`)
	var b2Rev string
	for _, raw := range c2["bouts"].([]any) {
		m := raw.(map[string]any)
		if m["id"] == b2ID {
			b2Rev = m["revision"].(string)
		}
	}
	corrFusen := post(sessPath, `{"action":"correct","requestID":"kf12","boutID":"`+b2ID+`","previous":"`+b2Rev+`","winner":"white-fusen","scoreKnown":true,"redPoints":0,"whitePoints":0}`)
	for _, raw := range corrFusen["bouts"].([]any) {
		m := raw.(map[string]any)
		if m["id"] == b2ID {
			if m["winner"] != "white" || m["redPoints"].(float64) != 0 || m["whitePoints"].(float64) != 2 {
				t.Fatalf("2-0 -> white-fusen expected white 0-2, got %+v", m)
			}
		}
	}

	// 4. Paper Kiken where injured competitor (White) already earned 1 ippon -> Red wins 2-1 (earned point preserved!).
	s3 := post(sessPath, `{"action":"start","requestID":"kf13","red":"E","white":"F"}`)
	b3ID := s3["activeBout"].(string)
	paperKiken := post(sessPath, `{"action":"paper","requestID":"kf14","boutID":"`+b3ID+`","winner":"kiken:white:self","scoreKnown":true,"redPoints":0,"whitePoints":1}`)
	for _, raw := range paperKiken["bouts"].([]any) {
		m := raw.(map[string]any)
		if m["id"] == b3ID {
			if m["winner"] != "red" || m["redPoints"].(float64) != 2 || m["whitePoints"].(float64) != 1 || m["rawWhitePoints"].(float64) != 1 {
				t.Fatalf("paper kiken with 1 earned point for injured side expected red 2-1 (raw 0-1), got %+v", m)
			}
		}
	}

	// 5. Explicit zero KikenIppon rule must serialize as "kikenIppon":0 (never omitted).
	zeroRules := core.MatchRules{DurationSeconds: 180, IpponToWin: 2, KikenIppon: 0}
	dto := projectBout(session.Bout{
		ID:    "m-zero-kiken",
		Red:   "A",
		White: "B",
		Match: core.Match{ID: "m-zero-kiken", Rules: &zeroRules},
	})
	rawZero, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawZero), `"kikenIppon":0`) {
		t.Fatalf("expected explicit kikenIppon:0 in JSON, got %s", string(rawZero))
	}
}
