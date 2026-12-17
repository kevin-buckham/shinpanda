package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/export"
	"github.com/kevin-buckham/shinpanda/internal/session"
	"github.com/kevin-buckham/shinpanda/web"
)

type sessionSummary struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Date              string `json:"date"`
	Court             string `json:"court"`
	Mode              string `json:"mode,omitempty"`
	Practice          bool   `json:"practice,omitempty"`
	AttributionPolicy string `json:"attributionPolicy,omitempty"`
	Completed         int    `json:"completed"`
	Total             int    `json:"total"`
	ActiveBout        string `json:"activeBout"`
	Unavailable       string `json:"unavailable,omitempty"`
}

func summary(v session.Summary) sessionSummary {
	return sessionSummary{
		ID:                v.ID,
		Name:              v.Name,
		Date:              v.Date,
		Court:             v.Court,
		Mode:              v.Mode,
		Practice:          v.Practice,
		AttributionPolicy: v.AttributionPolicy,
		Completed:         v.Completed,
		Total:             v.Total,
		ActiveBout:        v.ActiveBout,
		Unavailable:       v.Unavailable,
	}
}

type sessionDetail struct {
	sessionSummary
	session.Board
	Bouts []boutDTO `json:"bouts"`
}

type createSessionCommand struct {
	RequestID         string `json:"requestID"`
	Name              string `json:"name"`
	Mode              string `json:"mode,omitempty"`
	AttributionPolicy string `json:"attributionPolicy,omitempty"`
}

type practiceCommand struct {
	RequestID string `json:"requestID"`
	Reset     bool   `json:"reset,omitempty"`
}

type command struct {
	ClosePlace session.EmptyPlaceDecision `json:"closePlace"`
	Tiebreak   session.PlayoffPlacement   `json:"tiebreak"`
	courtCommand
	session.PreparationCommand
	Name string `json:"name"`
}

func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func failure(w http.ResponseWriter, status int, code session.ErrorCode, msg string) {
	body := map[string]string{"error": msg}
	if code != "" {
		body["code"] = string(code)
	}
	sendJSON(w, status, body)
}

func decodeJSONCommand[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var cmd T
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		failure(w, http.StatusUnsupportedMediaType, session.CodeValidation, "Send a JSON command.")
		return cmd, false
	}
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&cmd); err != nil {
		msg := "Invalid command payload."
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			msg = "Invalid command: " + strings.TrimPrefix(err.Error(), "json: ")
		}
		failure(w, http.StatusBadRequest, session.CodeValidation, msg)
		return cmd, false
	}
	if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
		failure(w, http.StatusBadRequest, session.CodeValidation, "Send one JSON command.")
		return cmd, false
	}
	return cmd, true
}

func parseCreateCommand(w http.ResponseWriter, r *http.Request) (createSessionCommand, bool) {
	cmd, ok := decodeJSONCommand[createSessionCommand](w, r)
	if !ok {
		return cmd, false
	}
	if strings.TrimSpace(cmd.RequestID) == "" {
		failure(w, http.StatusBadRequest, session.CodeValidation, "Send one command with a request ID.")
		return cmd, false
	}
	return cmd, true
}

func parseCommand(w http.ResponseWriter, r *http.Request) (command, bool) {
	cmd, ok := decodeJSONCommand[command](w, r)
	if !ok {
		return cmd, false
	}
	if strings.TrimSpace(cmd.RequestID) == "" {
		failure(w, http.StatusBadRequest, session.CodeValidation, "Send one command with a request ID.")
		return cmd, false
	}
	return cmd, true
}

func statusForErrorCode(code session.ErrorCode) int {
	switch code {
	case session.CodeValidation:
		return http.StatusBadRequest
	case session.CodeNotFound:
		return http.StatusNotFound
	case session.CodeStaleRevision, session.CodeConflict:
		return http.StatusConflict
	case session.CodeInternal:
		return http.StatusInternalServerError
	default:
		return http.StatusInternalServerError
	}
}

func appHandler(s *scan, host, path string, prefs settings, configErr error, quit func(), service *session.Service) http.Handler {
	mux := http.NewServeMux()
	mountStatus(mux, s, path, prefs, configErr, quit)
	mux.HandleFunc("GET /api/laptop-check", func(w http.ResponseWriter, _ *http.Request) {
		pending := false
		select {
		case <-s.done:
		default:
			pending = true
		}
		sendJSON(w, http.StatusOK, struct {
			Pending  bool     `json:"pending"`
			Warnings []string `json:"warnings"`
		}{pending, combineWarnings(s)})
	})
	mux.HandleFunc("GET /api/sessions", func(w http.ResponseWriter, _ *http.Request) {
		rows, err := service.List()
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("list sessions: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		list := make([]sessionSummary, 0, len(rows))
		for _, v := range rows {
			list = append(list, summary(v))
		}
		sendJSON(w, http.StatusOK, map[string]any{"sessions": list})
	})
	finish := func(w http.ResponseWriter, v session.View, err error) {
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("session command failed: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, sessionDetail{summary(v.Summary), v.Board, courtBouts(v)})
	}
	mux.HandleFunc("POST /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		c, ok := parseCreateCommand(w, r)
		if !ok {
			return
		}
		v, err := service.CreateWithOptions(c.RequestID, session.CreateOptions{
			Name:              c.Name,
			Mode:              c.Mode,
			AttributionPolicy: core.AttributionPolicy(c.AttributionPolicy),
		})
		finish(w, v, err)
	})
	mux.HandleFunc("POST /api/practice", func(w http.ResponseWriter, r *http.Request) {
		c, ok := decodeJSONCommand[practiceCommand](w, r)
		if !ok {
			return
		}
		if strings.TrimSpace(c.RequestID) == "" {
			failure(w, http.StatusBadRequest, session.CodeValidation, "Send one command with a request ID.")
			return
		}
		v, err := service.OpenPractice(c.RequestID, c.Reset)
		finish(w, v, err)
	})
	mux.HandleFunc("GET /api/sessions/{id}/export.xlsx", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		data, err := export.XLSX(v)
		if err != nil {
			log.Printf("export xlsx: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not generate Excel workbook.")
			return
		}
		filename := export.SafeFilename(v.Name, v.Date) + "-results.xlsx"
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/sessions/{id}/export.csv", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		data, err := export.CSV(v)
		if err != nil {
			log.Printf("export csv: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not generate CSV file.")
			return
		}
		filename := export.SafeFilename(v.Name, v.Date) + "-results.csv"
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/sessions/{id}/print", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		data, err := export.PrintHTML(v)
		if err != nil {
			log.Printf("export print html: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not generate printable results page.")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/display/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, projectPublicDisplay(v, r.URL.Query().Get("court")))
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
	mux.HandleFunc("GET /display", func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(web.Files, "display.html")
		if err != nil {
			http.Error(w, "Display page unavailable.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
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
