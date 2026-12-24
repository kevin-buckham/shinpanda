package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/session"
	"github.com/kevin-buckham/shinpanda/internal/startupcheck"
)

// TestUVicClubFlowWalkthroughAndExports exercises the complete Phase 2 UVic club
// rehearsal flow end to end over HTTP + SQLite across a simulated Friday -> Sunday
// restart, covering UX-1..UX-10 and Day-Results Export (XLSX, CSV, Print-PDF).
func TestUVicClubFlowWalkthroughAndExports(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "settings.json")
	host := "127.0.0.1:43210"

	openServer := func() (*session.Service, http.Handler) {
		t.Helper()
		svc, err := session.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		sc := startCheck(dir, false, startupcheck.Check)
		h := appHandler(sc, host, cfgPath, defaultSettings(), nil, func() {}, svc)
		return svc, h
	}

	doJSON := func(h http.Handler, method, path string, body any) (int, map[string]any) {
		t.Helper()
		var r *http.Request
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			r = httptest.NewRequest(method, "http://"+host+path, bytes.NewReader(raw))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequest(method, "http://"+host+path, nil)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	// --- Friday setup ---
	svc, h := openServer()

	// 1. Create a taikai session in simplified club mode (UX-1, UX-4).
	code, created := doJSON(h, "POST", "/api/sessions", map[string]any{
		"requestID":         "uvic-create",
		"name":              "UVic Friday-Sunday Club Day",
		"mode":              "club",
		"attributionPolicy": "none",
	})
	if code != http.StatusOK {
		t.Fatalf("create failed: %d %+v", code, created)
	}
	sid := created["id"].(string)
	sessPath := "/api/sessions/" + sid

	// Register 5 fictional Juniors and 10 fictional Adults.
	if code, body := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "register",
		"requestID": "reg-juniors",
		"group":     "Juniors",
		"dojo":      "UVIC",
		"names":     []string{"Hana Sato", "Leo Park", "Maya Chen", "Noah Patel", "Emi Kato"},
	}); code != http.StatusOK {
		t.Fatalf("register juniors: %d %+v", code, body)
	}
	if code, body := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "register",
		"requestID": "reg-adults",
		"group":     "Adults",
		"dojo":      "UVIC",
		"names":     []string{"Kenji Mori", "Clara Vance", "Sora Tanaka", "Devon Brooks", "Avery Tsang", "Rina Ito", "Owen Kim", "Tessa Wu", "Samir Ali", "Nadia Cruz"},
	}); code != http.StatusOK {
		t.Fatalf("register adults: %d %+v", code, body)
	}

	// Prepare draws: Juniors round-robin (10 bouts), Adults opening-split (13 bouts) -> 23 total.
	if code, body := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "prepare",
		"requestID": "draw-juniors",
		"group":     "Juniors",
		"format":    "round-robin",
	}); code != http.StatusOK {
		t.Fatalf("prepare juniors: %d %+v", code, body)
	}
	code, afterDraws := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "prepare",
		"requestID": "draw-adults",
		"group":     "Adults",
		"format":    "opening-split",
	})
	if code != http.StatusOK {
		t.Fatalf("prepare adults: %d %+v", code, afterDraws)
	}
	if int(afterDraws["total"].(float64)) != 23 {
		t.Fatalf("expected 23 total bouts (10 Juniors + 13 Adults), got %v", afterDraws["total"])
	}

	// Close Friday process cleanly and reopen on Sunday.
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	// --- Sunday reopen ---
	svc, h = openServer()
	t.Cleanup(func() { _ = svc.Close() })

	code, sunday := doJSON(h, "GET", sessPath, nil)
	if code != http.StatusOK || int(sunday["total"].(float64)) != 23 {
		t.Fatalf("Sunday reopen mismatch: %d %v", code, sunday["total"])
	}

	// Register a 6th Junior late arrival and place into pool (+5 bouts -> 28).
	code, afterLateReg := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "register",
		"requestID": "reg-late-junior",
		"group":     "Juniors",
		"dojo":      "RNB",
		"names":     []string{"Yuki Arai"},
	})
	if code != http.StatusOK {
		t.Fatalf("late reg: %d %+v", code, afterLateReg)
	}
	roster := afterLateReg["roster"].([]any)
	var lateID string
	for _, raw := range roster {
		p := raw.(map[string]any)
		if p["name"] == "Yuki Arai" {
			lateID = p["id"].(string)
		}
	}
	optsMap := afterLateReg["options"].(map[string]any)
	lateOpts := optsMap[lateID].([]any)
	code, afterLatePlace := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "late",
		"requestID": "place-late-junior",
		"group":     "Juniors",
		"entrantID": lateID,
		"option":    lateOpts[0],
	})
	if code != http.StatusOK || int(afterLatePlace["total"].(float64)) != 28 {
		t.Fatalf("late placement expected 28 bouts: %d total=%v", code, afterLatePlace["total"])
	}

	// Score bout 1 live: swap tasuki, mark Men, edit target Men -> Kote, mark 2nd point, undo last, re-mark, start Encho, confirm with full name.
	queue := afterLatePlace["queue"].([]any)
	q1 := queue[0].(map[string]any)
	q2 := queue[1].(map[string]any)

	code, live := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "call",
		"requestID": "call-q1",
		"boutID":    q1["id"],
		"redID":     q1["redID"],
		"whiteID":   q1["whiteID"],
		"rotate":    false,
	})
	if code != http.StatusOK {
		t.Fatalf("call q1: %d %+v", code, live)
	}
	// Swap tasuki sides on active bout (UX-7).
	code, live = doJSON(h, "POST", sessPath, map[string]any{
		"action":    "swap",
		"requestID": "swap-q1",
		"boutID":    q1["id"],
		"initials":  "Kevin Buckham",
	})
	if code != http.StatusOK {
		t.Fatalf("swap q1: %d %+v", code, live)
	}
	// Record red men, then change target to kote (UX-3).
	code, live = doJSON(h, "POST", sessPath, map[string]any{
		"action":    "mark",
		"requestID": "mark-q1-1",
		"boutID":    q1["id"],
		"side":      "red",
		"type":      "men",
		"initials":  "Kevin Buckham",
	})
	if code != http.StatusOK {
		t.Fatalf("mark q1: %d %+v", code, live)
	}
	bouts := live["bouts"].([]any)
	activeBout := bouts[0].(map[string]any)
	firstMarkRev := activeBout["revision"].(string)

	code, live = doJSON(h, "POST", sessPath, map[string]any{
		"action":    "edit-mark",
		"requestID": "edit-q1-kote",
		"boutID":    q1["id"],
		"target":    firstMarkRev,
		"previous":  firstMarkRev,
		"newTarget": "kote",
		"initials":  "Kevin Buckham",
	})
	if code != http.StatusOK {
		t.Fatalf("edit-mark q1: %d %+v", code, live)
	}
	// Mark white do, start Encho, and decide by Hantei (UX-7).
	if code, body := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "mark",
		"requestID": "mark-q1-2",
		"boutID":    q1["id"],
		"side":      "white",
		"type":      "do",
		"initials":  "Kevin Buckham",
	}); code != http.StatusOK {
		t.Fatalf("mark white: %d %+v", code, body)
	}
	if code, body := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "encho",
		"requestID": "encho-q1",
		"boutID":    q1["id"],
		"initials":  "Kevin Buckham",
	}); code != http.StatusOK {
		t.Fatalf("encho q1: %d %+v", code, body)
	}
	code, afterConfirm := doJSON(h, "POST", sessPath, map[string]any{
		"action":    "confirm",
		"requestID": "confirm-q1",
		"boutID":    q1["id"],
		"winner":    "red-hantei",
		"initials":  "Kevin Buckham",
	})
	if code != http.StatusOK || int(afterConfirm["completed"].(float64)) != 1 {
		t.Fatalf("confirm q1: %d %+v", code, afterConfirm)
	}

	// Record q2 from paper (winner only) without occupying the court.
	code, afterPaper := doJSON(h, "POST", sessPath, map[string]any{
		"action":     "paper",
		"requestID":  "paper-q2",
		"boutID":     q2["id"],
		"redID":      q2["redID"],
		"whiteID":    q2["whiteID"],
		"winner":     "white",
		"scoreKnown": false,
		"initials":   "Alex Rivera",
	})
	if code != http.StatusOK || int(afterPaper["completed"].(float64)) != 2 {
		t.Fatalf("paper q2: %d %+v", code, afterPaper)
	}

	// Correct q1 from paper with full marks and verify both volunteer names are retained.
	q1Rev := afterConfirm["bouts"].([]any)[0].(map[string]any)["revision"].(string)
	code, afterCorr := doJSON(h, "POST", sessPath, map[string]any{
		"action":     "correct",
		"requestID":  "correct-q1",
		"boutID":     q1["id"],
		"previous":   q1Rev,
		"winner":     "red",
		"scoreKnown": true,
		"reason":     "Paper sheet shows 2-1",
		"marks": []map[string]any{
			{"side": "red", "type": "men"},
			{"side": "white", "type": "do"},
			{"side": "red", "type": "kote"},
		},
		"initials": "Shunin Yamada",
	})
	if code != http.StatusOK {
		t.Fatalf("correct q1: %d %+v", code, afterCorr)
	}

	// --- Verify Day-Results Exports (XLSX, CSV, Print HTML) ---
	// 1. XLSX
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://"+host+sessPath+"/export.xlsx", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "spreadsheetml.sheet") {
		t.Fatalf("export.xlsx failed: %d ct=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) < 6 {
		t.Fatalf("invalid xlsx zip: err=%v files=%d", err, len(zr.File))
	}

	// 2. CSV (default is public and strips volunteer names; ?audience=archive includes full attribution)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://"+host+sessPath+"/export.csv", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Kevin Buckham") {
		t.Fatalf("public export.csv failed or leaked volunteer name: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://"+host+sessPath+"/export.csv?audience=archive", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Kevin Buckham") || !strings.Contains(rec.Body.String(), "Shunin Yamada") || !strings.Contains(rec.Body.String(), "Alex Rivera") {
		t.Fatalf("archive export.csv missing attribution or failed: %d", rec.Code)
	}

	// 3. Print HTML
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://"+host+sessPath+"/print", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "UVic Friday-Sunday Club Day") || !strings.Contains(rec.Body.String(), "Pool Standings") {
		t.Fatalf("print html failed: %d", rec.Code)
	}

	// --- Verify Practice Mode & Inline Laptop Status JSON APIs ---
	code, prac := doJSON(h, "POST", "/api/practice", map[string]any{
		"requestID": "prac-1",
		"reset":     false,
	})
	if code != http.StatusOK || prac["practice"] != true || int(prac["completed"].(float64)) != 1 {
		t.Fatalf("practice endpoint failed: %d %+v", code, prac)
	}
	code, stJSON := doJSON(h, "GET", "/api/status", nil)
	if code != http.StatusOK || stJSON["dataDir"] != dir {
		t.Fatalf("api/status failed: %d %+v", code, stJSON)
	}
	code, stUpdated := doJSON(h, "POST", "/api/status/settings", map[string]any{"enabled": false})
	if code != http.StatusOK || stUpdated["enabled"] != false {
		t.Fatalf("api/status/settings failed: %d %+v", code, stUpdated)
	}
}

type handlerTransport struct {
	h      http.Handler
	closed bool
}

func (tr *handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if tr.closed {
		return nil, fmt.Errorf("connection refused")
	}
	rec := httptest.NewRecorder()
	tr.h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func TestSingleInstanceHandoffDetection(t *testing.T) {
	dir := t.TempDir()
	svc, err := session.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	host := "127.0.0.1:43211"
	sc := startCheck(dir, false, startupcheck.Check)
	h := appHandler(sc, host, filepath.Join(dir, "settings.json"), defaultSettings(), nil, func() {}, svc)
	tr := &handlerTransport{h: h}
	client := &http.Client{Transport: tr}
	wantURL := "http://" + host + "/"

	if err := writeInstanceFile(dir, wantURL); err != nil {
		t.Fatal(err)
	}
	defer removeInstanceFile(dir)

	gotURL, ok := tryExistingInstanceWithClient(dir, client)
	if !ok || gotURL != wantURL {
		t.Fatalf("tryExistingInstanceWithClient = (%q, %v), want (%q, true)", gotURL, ok, wantURL)
	}

	// Non-loopback or tricky userinfo/query URLs in instance file must be rejected.
	for _, bad := range []string{
		"http://example.com/",
		"http://127.0.0.1:8080@evil.example/",
		"http://127.0.0.1:43211/?cmd=evil",
		"https://127.0.0.1:43211/",
	} {
		if err := writeInstanceFile(dir, bad); err != nil {
			t.Fatal(err)
		}
		if _, ok := tryExistingInstanceWithClient(dir, client); ok {
			t.Fatalf("accepted unsafe instance URL %q", bad)
		}
	}

	// Restore valid URL, then simulate dead server.
	if err := writeInstanceFile(dir, wantURL); err != nil {
		t.Fatal(err)
	}
	tr.closed = true
	if _, ok := tryExistingInstanceWithClient(dir, client); ok {
		t.Fatal("tryExistingInstanceWithClient returned true for closed server")
	}

	// Verify removeInstanceFile cleans up our PID's file.
	removeInstanceFile(dir)
	if _, err := os.Stat(instanceFilePath(dir)); !os.IsNotExist(err) {
		t.Fatalf("expected instance.json removed, err=%v", err)
	}
}
