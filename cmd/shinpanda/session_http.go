package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
	"github.com/kevin-buckham/shinpanda/web"
)

type sessionSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Date        string `json:"date"`
	Court       string `json:"court"`
	Completed   int    `json:"completed"`
	Total       int    `json:"total"`
	ActiveBout  string `json:"activeBout"`
	Unavailable string `json:"unavailable,omitempty"`
}

func summary(v session.Summary) sessionSummary {
	return sessionSummary{v.ID, v.Name, v.Date, v.Court, v.Completed, v.Total, v.ActiveBout, v.Unavailable}
}

type sessionDetail struct {
	sessionSummary
	session.Board
	Bouts []boutDTO `json:"bouts"`
}
type command struct {
	ClosePlace session.EmptyPlaceDecision `json:"closePlace"`
	Tiebreak   core.PracticePoolPlacement `json:"tiebreak"`
	courtCommand
	session.PreparationCommand
	Name string `json:"name"`
}

func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, msg string) {
	sendJSON(w, status, map[string]string{"error": msg})
}
func parseCommand(w http.ResponseWriter, r *http.Request) (command, bool) {
	var cmd command
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		failure(w, http.StatusUnsupportedMediaType, "Send a JSON command.")
		return cmd, false
	}
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&cmd); err != nil {
		failure(w, 400, "Invalid command: "+err.Error())
		return cmd, false
	}
	if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) || strings.TrimSpace(cmd.RequestID) == "" {
		failure(w, 400, "Send one command with a request ID.")
		return cmd, false
	}
	return cmd, true
}

func appHandler(s *scan, host, path string, prefs settings, configErr error, quit func(), service *session.Service) http.Handler {
	mux := http.NewServeMux()
	mountStatus(mux, s, path, prefs, configErr, quit)
	mux.HandleFunc("GET /api/laptop-check", func(w http.ResponseWriter, _ *http.Request) {
		pending := false
		var warnings []string
		select {
		case <-s.done:
			warnings = s.report.Warnings
		default:
			pending = true
		}
		sendJSON(w, 200, struct {
			Pending  bool     `json:"pending"`
			Warnings []string `json:"warnings"`
		}{pending, warnings})
	})
	mux.HandleFunc("GET /api/sessions", func(w http.ResponseWriter, _ *http.Request) {
		rows, err := service.List()
		if err != nil {
			failure(w, 500, err.Error())
			return
		}
		list := make([]sessionSummary, 0, len(rows))
		for _, v := range rows {
			list = append(list, summary(v))
		}
		sendJSON(w, 200, map[string]any{"sessions": list})
	})
	finish := func(w http.ResponseWriter, v session.View, err error) {
		if err != nil {
			status := http.StatusConflict
			if errors.Is(err, sql.ErrNoRows) {
				status = http.StatusNotFound
			}
			failure(w, status, err.Error())
			return
		}
		sendJSON(w, 200, sessionDetail{summary(v.Summary), v.Board, courtBouts(v)})
	}
	mux.HandleFunc("POST /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		c, ok := parseCommand(w, r)
		if !ok {
			return
		}
		v, err := service.Create(c.RequestID, c.Name)
		finish(w, v, err)
	})
	mux.HandleFunc("GET /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		finish(w, v, err)
	})
	mux.HandleFunc("POST /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, ok := parseCommand(w, r)
		if !ok {
			return
		}
		var v session.View
		var err error
		switch c.Action {
		case "close-place":
			v, err = service.CloseEmptyPlace(r.PathValue("id"), c.RequestID, c.Initials, c.ClosePlace)
		case "tiebreak":
			v, err = service.RankPool(r.PathValue("id"), c.RequestID, c.Initials, c.Tiebreak)
		case "register", "edit", "prepare", "timing", "late", "absence", "settings", "division", "add-division", "division-format":
			v, err = service.Prepare(r.PathValue("id"), c.Action, c.RequestID, c.Name, c.PreparationCommand)
		default:
			v, err = applyCourt(service, r.PathValue("id"), c.courtCommand)
		}
		finish(w, v, err)
	})
	static := http.FileServer(http.FS(web.Files))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && (strings.HasSuffix(r.URL.Path, "/") || strings.HasPrefix(r.URL.Path, "/api/")) {
			http.NotFound(w, r)
			return
		}
		static.ServeHTTP(w, r)
	})
	return protectLocal(host, mux)
}
