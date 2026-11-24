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
