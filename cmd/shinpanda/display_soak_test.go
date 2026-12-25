package main

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/export"
	"github.com/kevin-buckham/shinpanda/internal/session"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

func TestPhase4DisplaySentinelConfidentialityAndPairingSecurity(t *testing.T) {
	dir := t.TempDir()
	svc, err := session.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close() }()

	sentinels := []string{
		"SECRET_VOLUNTEER_ALICE",
		"SECRET_CORRECTION_REASON_XYZ",
		"SECRET_MOVE_DIRECTIVE_777",
		"SECRET_MOVE_NOTE_666",
		"SECRET_SHUNIN_SELECTOR_999",
		"SECRET_SPIRIT_NOTE_888",
		"SECRET_PAPER_NOTE_555",
	}

	v, err := svc.CreateWithOptions("req-create", session.CreateOptions{
		Name: "Privacy Sentinel Taikai",
		Mode: "taikai",
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := v.ID
	courtA := v.CourtID

	// Add Court B so we can record court moves with private notes & directives.
	ov, err := svc.AddCourt(sid, "req-court-b", "Court B", "SECRET_VOLUNTEER_ALICE")
	if err != nil {
		t.Fatal(err)
	}
	var courtB core.EntityID
	for _, c := range ov.Courts {
		if c.CourtID != courtA {
			courtB = c.CourtID
		}
	}
	if !courtB.Valid() {
		t.Fatal("expected Court B to be created")
	}

	// Register competitors & prepare round-robin draw.
	_, err = svc.Prepare(sid, "register", "req-reg", "", session.PreparationCommand{
		Group: "Adults",
		Names: []string{"Akira Sato", "Beni Kato", "Chiyo Mori"},
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err = svc.Prepare(sid, "prepare", "req-draw", "", session.PreparationCommand{
		Group:  "Adults",
		Format: "round-robin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Queue) < 3 {
		t.Fatalf("expected 3 round-robin bouts, got %d", len(v.Queue))
	}
	q1, q2 := v.Queue[0], v.Queue[1]

	// Move q2 from Court A -> Court B with private move directive & note.
	if _, err := svc.RequestMatchTransfer(
		sid, "req-move", "SECRET_VOLUNTEER_ALICE",
		courtA, courtB, []core.EntityID{q2.ID},
		"SECRET_MOVE_NOTE_666", "SECRET_MOVE_DIRECTIVE_777",
	); err != nil {
		t.Fatalf("transfer: %v", err)
	}

	// Score & confirm q1 with Kiken + private correction + paper check note.
	v, err = svc.StartScheduled(sid, "req-call-1", string(q1.ID), string(q1.RedID), string(q1.WhiteID))
	if err != nil {
		t.Fatal(err)
	}
	v, err = svc.Mark(sid, "req-pt-1", string(q1.ID), "red", "men", "SECRET_VOLUNTEER_ALICE")
	if err != nil {
		t.Fatal(err)
	}
	v, err = svc.Result(sid, "req-end-1", string(q1.ID), "kiken:white:self", "SECRET_VOLUNTEER_ALICE", core.ResultPayload{
		Note: "SECRET_CORRECTION_REASON_XYZ",
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var resEvt core.EventID
	for _, b := range v.History {
		if b.Match.ID == q1.ID {
			resEvt = b.Match.ResultEvent
		}
	}
	if _, err := svc.VerifyPaper(sid, "req-paper-1", string(q1.ID), "SECRET_VOLUNTEER_ALICE", "SECRET_PAPER_NOTE_555", resEvt); err != nil {
		t.Fatal(err)
	}

	// Record Spirit award with private selector & note, and publish a hall announcement.
	divID := v.Activities[0].ID
	if _, err := svc.RecordSpiritAward(sid, "req-spirit", "SECRET_VOLUNTEER_ALICE", divID, v.Roster[0].ID, "SECRET_SHUNIN_SELECTOR_999", "SECRET_SPIRIT_NOTE_888"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishAnnouncement(sid, "req-ann", "SECRET_VOLUNTEER_ALICE", "", "Opening ceremony at 9:00 AM", "", true); err != nil {
		t.Fatal(err)
	}

	app := appHandler(&scan{done: make(chan struct{})}, "127.0.0.1:41905", "", settings{}, nil, nil, svc)
	checkNoSentinels := func(label string, body string) {
		t.Helper()
		for _, s := range sentinels {
			if strings.Contains(body, s) {
				t.Fatalf("%s leaked private sentinel %q in payload:\n%s", label, s, body)
			}
		}
	}

	// 1. Check ALL loopback /api/display/{id} layouts.
	for _, layout := range []string{"", "score", "call", "hall", "bracket", "results"} {
		url := "http://127.0.0.1:41905/api/display/" + sid + "?layout=" + layout
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d: %s", url, w.Code, w.Body.String())
		}
		checkNoSentinels("loopback display layout="+layout, w.Body.String())
	}

	// 2. Check custom export template attempting to expose private columns on Public CSV & XLSX!
	customTpl := export.ExportTemplate{
		ID:   "leaky-attempt",
		Name: "Leaky Attempt",
		Columns: []export.TemplateColumn{
			{Field: "code", Header: "Code"},
			{Field: "red", Header: "Red"},
			{Field: "winner", Header: "Winner"},
			{Field: "operator", Header: "Recorder"},
			{Field: "paper_verified", Header: "Paper"},
			{Field: "flags", Header: "Flags"},
		},
	}
	if _, err := export.SaveTemplate(dir, customTpl); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/sessions/" + sid + "/export.csv?audience=public&template=leaky-attempt",
		"/api/sessions/" + sid + "/export.xlsx?audience=public&template=leaky-attempt",
	} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:41905"+path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d", path, w.Code)
		}
		if strings.Contains(path, ".xlsx") {
			zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
			if err != nil {
				t.Fatalf("unzip exported xlsx: %v", err)
			}
			for _, f := range zr.File {
				rc, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				entryBytes, _ := io.ReadAll(rc)
				_ = rc.Close()
				checkNoSentinels("public xlsx entry "+f.Name, string(entryBytes))
			}
		} else {
			checkNoSentinels("public template "+path, w.Body.String())
		}
	}

	postJSON := func(path string, payload any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest("POST", "http://127.0.0.1:41905"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}

	// 3. Start opt-in TLS 1.3 LAN Browser Display server and enforce capability boundary!
	wStart := postJSON("/api/sessions/"+sid+"/displays/server", map[string]any{"action": "start", "listenAddr": "127.0.0.1:0"})
	if wStart.Code != http.StatusOK {
		t.Fatalf("start LAN display server -> %d: %s", wStart.Code, wStart.Body.String())
	}
	var dispStatus struct {
		LANDisplayOn   bool   `json:"lanDisplayOn"`
		LANDisplayAddr string `json:"lanDisplayAddr"`
	}
	if err := json.Unmarshal(wStart.Body.Bytes(), &dispStatus); err != nil || !dispStatus.LANDisplayOn || dispStatus.LANDisplayAddr == "" {
		t.Fatalf("unexpected display server status: %s", wStart.Body.String())
	}
	defer func() {
		_ = postJSON("/api/sessions/"+sid+"/displays/server", map[string]any{"action": "stop"})
	}()

	lanClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	lanBase := "https://" + dispStatus.LANDisplayAddr

	// Advertised LAN Display server MUST return 404 for /api/sessions (so display.jsx
	// enters remote pairing mode cleanly) and 200 HTML for /display?remote=1!
	sessProbe, err := lanClient.Get(lanBase + "/api/sessions")
	if err != nil {
		t.Fatalf("GET /api/sessions probe: %v", err)
	}
	_ = sessProbe.Body.Close()
	if sessProbe.StatusCode != http.StatusNotFound {
		t.Fatalf("LAN display server /api/sessions must return 404, got %d", sessProbe.StatusCode)
	}
	pageProbe, err := lanClient.Get(lanBase + "/display?remote=1")
	if err != nil {
		t.Fatalf("GET /display?remote=1: %v", err)
	}
	pageBytes, _ := io.ReadAll(pageProbe.Body)
	_ = pageProbe.Body.Close()
	if pageProbe.StatusCode != http.StatusOK || !strings.Contains(string(pageBytes), "display.js") {
		t.Fatalf("GET /display?remote=1 unexpected response: status=%d", pageProbe.StatusCode)
	}

	// Unpaired request to /api/display-feed MUST return 401!
	respUnauth, err := lanClient.Get(lanBase + "/api/display-feed")
	if err != nil {
		t.Fatalf("GET unauth display-feed: %v", err)
	}
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unpaired /api/display-feed, got %d", respUnauth.StatusCode)
	}

	// Register a 4-digit pairing code.
	regResp, err := lanClient.Post(lanBase+"/api/display-pair/register", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var regData struct {
		Code  string `json:"code"`
		Token string `json:"token"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regData)
	_ = regResp.Body.Close()
	if len(regData.Code) != 4 || len(regData.Token) < 32 {
		t.Fatalf("unexpected pairing register payload: %+v", regData)
	}

	// Query-string token MUST be rejected (only Authorization: Bearer allowed)!
	qResp, err := lanClient.Get(lanBase + "/api/display-feed?token=" + regData.Token)
	if err != nil {
		t.Fatal(err)
	}
	_ = qResp.Body.Close()
	if qResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("query-string token must be rejected with 401, got %d", qResp.StatusCode)
	}

	// Head Table approves 4-digit code assigned strictly to "hall" layout!
	pairPayload := map[string]any{
		"code": regData.Code,
		"name": "Lobby TV",
		"config": shsync.DisplayConfig{
			Layout:     "hall",
			Style:      "modern",
			LeftSide:   "red",
			ScreenMode: "live",
		},
	}
	wPair := postJSON("/api/sessions/"+sid+"/displays/pair", pairPayload)
	if wPair.Code != http.StatusOK {
		t.Fatalf("pair TV -> %d: %s", wPair.Code, wPair.Body.String())
	}
	var pairedList struct {
		Paired []shsync.PublicAssignmentInfo `json:"paired"`
	}
	_ = json.Unmarshal(wPair.Body.Bytes(), &pairedList)
	if len(pairedList.Paired) != 1 {
		t.Fatalf("expected 1 paired TV, got %d", len(pairedList.Paired))
	}
	dispID := pairedList.Paired[0].DisplayID

	// Reusing the same 4-digit code MUST fail (single-use)!
	wReuse := postJSON("/api/sessions/"+sid+"/displays/pair", pairPayload)
	if wReuse.Code == http.StatusOK {
		t.Fatalf("single-use 4-digit display code must not approve twice")
	}

	// Fetch /api/display-feed with Bearer header AND hostile query override (?layout=results&court=bogus):
	// Server MUST enforce assigned layout="hall" and strip all private sentinels!
	feedReq, _ := http.NewRequest("GET", lanBase+"/api/display-feed?layout=results&court=bogus", nil)
	feedReq.Header.Set("Authorization", "Bearer "+regData.Token)
	feedResp, err := lanClient.Do(feedReq)
	if err != nil {
		t.Fatal(err)
	}
	feedRaw, _ := io.ReadAll(feedResp.Body)
	_ = feedResp.Body.Close()
	if feedResp.StatusCode != http.StatusOK {
		t.Fatalf("paired /api/display-feed -> %d: %s", feedResp.StatusCode, string(feedRaw))
	}
	checkNoSentinels("paired TLS /api/display-feed", string(feedRaw))
	var feedDTO displayViewDTO
	if err := json.Unmarshal(feedRaw, &feedDTO); err != nil {
		t.Fatal(err)
	}
	if len(feedDTO.HallCourts) != 2 || len(feedDTO.Awards) != 0 || feedDTO.Active != nil || feedDTO.LastCompleted != nil || len(feedDTO.ReportingOrder) != 0 || len(feedDTO.Divisions) != 0 {
		t.Fatalf("server must enforce assigned scope (hall only, zero default-court/results/bracket leak): hall=%d awards=%d active=%v last=%v queue=%d divs=%d", len(feedDTO.HallCourts), len(feedDTO.Awards), feedDTO.Active != nil, feedDTO.LastCompleted != nil, len(feedDTO.ReportingOrder), len(feedDTO.Divisions))
	}

	// Switch TV to server-side Privacy mode -> MUST strip ALL competitor names & scores from wire!
	wPriv := postJSON("/api/sessions/"+sid+"/displays/assign", map[string]any{
		"displayID": dispID,
		"kind":      "browser",
		"name":      "Lobby TV",
		"config": shsync.DisplayConfig{
			Layout:     "hall",
			Style:      "modern",
			LeftSide:   "red",
			ScreenMode: "privacy",
		},
	})
	if wPriv.Code != http.StatusOK {
		t.Fatalf("set privacy mode -> %d: %s", wPriv.Code, wPriv.Body.String())
	}
	privReq, _ := http.NewRequest("GET", lanBase+"/api/display-feed", nil)
	privReq.Header.Set("Authorization", "Bearer "+regData.Token)
	privResp, err := lanClient.Do(privReq)
	if err != nil {
		t.Fatal(err)
	}
	privRaw, _ := io.ReadAll(privResp.Body)
	_ = privResp.Body.Close()
	for _, competitor := range []string{"Akira Sato", "Beni Kato", "Chiyo Mori"} {
		if strings.Contains(string(privRaw), competitor) {
			t.Fatalf("Privacy mode leaked competitor %q on the wire: %s", competitor, string(privRaw))
		}
	}

	// Revoke TV -> immediate 401 Unauthorized on next poll!
	wRev := postJSON("/api/sessions/"+sid+"/displays/revoke", map[string]any{"displayID": dispID})
	if wRev.Code != http.StatusOK {
		t.Fatalf("revoke TV -> %d: %s", wRev.Code, wRev.Body.String())
	}
	afterRevReq, _ := http.NewRequest("GET", lanBase+"/api/display-feed", nil)
	afterRevReq.Header.Set("Authorization", "Bearer "+regData.Token)
	afterRevResp, err := lanClient.Do(afterRevReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = afterRevResp.Body.Close()
	if afterRevResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked TV must immediately get 401, got %d", afterRevResp.StatusCode)
	}
}

func TestPhase4DisplayStabilitySoakAndRestartPersistence(t *testing.T) {
	dir := t.TempDir()
	svc, err := session.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close() }()

	v, err := svc.CreateWithOptions("req-soak-create", session.CreateOptions{Name: "Soak Taikai", Mode: "taikai"})
	if err != nil {
		t.Fatal(err)
	}
	sid := v.ID
	app := appHandler(&scan{done: make(chan struct{})}, "127.0.0.1:41905", "", settings{}, nil, nil, svc)

	postJSON := func(path string, payload any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest("POST", "http://127.0.0.1:41905"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}

	wStart := postJSON("/api/sessions/"+sid+"/displays/server", map[string]any{"action": "start", "listenAddr": "127.0.0.1:0"})
	if wStart.Code != http.StatusOK {
		t.Fatalf("start soak server -> %d: %s", wStart.Code, wStart.Body.String())
	}
	var dispStatus struct {
		LANDisplayAddr string `json:"lanDisplayAddr"`
	}
	_ = json.Unmarshal(wStart.Body.Bytes(), &dispStatus)

	lanClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	lanBase := "https://" + dispStatus.LANDisplayAddr
	regResp, err := lanClient.Post(lanBase+"/api/display-pair/register", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var regData struct {
		Code  string `json:"code"`
		Token string `json:"token"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regData)
	_ = regResp.Body.Close()

	wPair := postJSON("/api/sessions/"+sid+"/displays/pair", map[string]any{
		"code":   regData.Code,
		"name":   "Soak TV",
		"config": shsync.DisplayConfig{Layout: "score", Style: "modern", LeftSide: "red", ScreenMode: "live"},
	})
	if wPair.Code != http.StatusOK {
		t.Fatalf("pair soak TV -> %d: %s", wPair.Code, wPair.Body.String())
	}

	baseGoroutines := runtime.NumGoroutine()
	var lastRev int64
	for i := 0; i < 120; i++ {
		if i%30 == 0 {
			_, _ = svc.PublishAnnouncement(sid, "req-soak-ann-"+time.Now().Format("150405.000000"), "HT", "", "Announcement cycle", "", i%60 == 0)
		}
		req, _ := http.NewRequest("GET", lanBase+"/api/display-feed", nil)
		req.Header.Set("Authorization", "Bearer "+regData.Token)
		resp, err := lanClient.Do(req)
		if err != nil {
			t.Fatalf("soak cycle %d failed: %v", i, err)
		}
		var dto displayViewDTO
		err = json.NewDecoder(resp.Body).Decode(&dto)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("soak cycle %d bad response: status=%d err=%v", i, resp.StatusCode, err)
		}
		if dto.Revision < lastRev {
			t.Fatalf("soak revision regressed: %d < %d", dto.Revision, lastRev)
		}
		lastRev = dto.Revision
	}

	// Stop server and reopen registry from disk -> verify paired TV survived restart!
	wStop := postJSON("/api/sessions/"+sid+"/displays/server", map[string]any{"action": "stop"})
	if wStop.Code != http.StatusOK {
		t.Fatalf("stop soak server -> %d", wStop.Code)
	}

	reopened := shsync.OpenDisplayRegistry(dir)
	if _, ok := reopened.AuthorizeBrowserToken(regData.Token); !ok {
		t.Fatalf("paired TV token did not survive registry restart")
	}

	runtime.GC()
	if delta := runtime.NumGoroutine() - baseGoroutines; delta > 20 {
		t.Fatalf("excessive goroutine growth after soak: +%d", delta)
	}
}
