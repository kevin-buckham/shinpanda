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
	"strconv"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/export"
	"github.com/kevin-buckham/shinpanda/internal/session"
	"github.com/kevin-buckham/shinpanda/web"
)

type sessionSummary struct {
	ID                 string                 `json:"id"`
	Name               string                 `json:"name"`
	Date               string                 `json:"date"`
	Court              string                 `json:"court"`
	CourtID            string                 `json:"courtID,omitempty"`
	StationRole        string                 `json:"stationRole,omitempty"`
	IsMain             bool                   `json:"isMain"`
	Courts             []session.CourtSummary `json:"courts,omitempty"`
	Mode               string                 `json:"mode,omitempty"`
	Practice           bool                   `json:"practice,omitempty"`
	AttributionPolicy  string                 `json:"attributionPolicy,omitempty"`
	ActiveDivision     string                 `json:"activeDivision,omitempty"`
	ActiveDivisionName string                 `json:"activeDivisionName,omitempty"`
	Revision           int64                  `json:"revision"`
	Completed          int                    `json:"completed"`
	Total              int                    `json:"total"`
	ActiveBout         string                 `json:"activeBout"`
	Unavailable        string                 `json:"unavailable,omitempty"`
}

func summary(v session.Summary) sessionSummary {
	return sessionSummary{
		ID:                 v.ID,
		Name:               v.Name,
		Date:               v.Date,
		Court:              v.Court,
		CourtID:            string(v.CourtID),
		StationRole:        v.StationRole,
		IsMain:             v.IsMain,
		Courts:             v.Courts,
		Mode:               v.Mode,
		Practice:           v.Practice,
		AttributionPolicy:  v.AttributionPolicy,
		ActiveDivision:     string(v.ActiveDivision),
		ActiveDivisionName: v.ActiveDivisionName,
		Revision:           v.Revision,
		Completed:          v.Completed,
		Total:              v.Total,
		ActiveBout:         v.ActiveBout,
		Unavailable:        v.Unavailable,
	}
}

type sessionDetail struct {
	sessionSummary
	session.Board
	Bouts         []boutDTO                      `json:"bouts"`
	MoveNotices   []session.MoveNoticeView       `json:"moveNotices,omitempty"`
	Announcements []session.AnnouncementView     `json:"announcements,omitempty"`
	Awards        []session.DivisionAwardSummary `json:"awards,omitempty"`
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
	displayRegistry, lanDisplay := newAppDisplayStack(service)
	baseQuit := quit
	quit = func() {
		_ = lanDisplay.Stop()
		if baseQuit != nil {
			baseQuit()
		}
	}
	hasActiveBout := func() bool {
		if service == nil {
			return false
		}
		rows, err := service.List()
		if err != nil {
			return false
		}
		for _, r := range rows {
			if r.ActiveBout != "" && !r.Practice {
				return true
			}
		}
		return false
	}
	mountStatus(mux, s, path, prefs, configErr, quit, hasActiveBout)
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
		sendJSON(w, http.StatusOK, sessionDetail{summary(v.Summary), v.Board, courtBouts(v), v.MoveNotices, v.Announcements, v.Awards})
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
	exportAudience := func(r *http.Request) export.Audience {
		if r.URL.Query().Get("audience") == "archive" {
			return export.AudienceArchive
		}
		return export.AudiencePublic
	}
	mux.HandleFunc("GET /api/sessions/{id}/export.xlsx", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("export xlsx get session: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		aud := exportAudience(r)
		tplID := r.URL.Query().Get("template")
		var data []byte
		if tplID != "" && tplID != "standard" {
			tpl, ok := export.FindTemplate(service.DataDir(), tplID)
			if !ok {
				failure(w, http.StatusBadRequest, session.CodeValidation, "Unknown export template.")
				return
			}
			data, err = export.XLSXWithTemplate(v, aud, tpl)
		} else {
			data, err = export.XLSXWithAudience(v, aud)
		}
		if err != nil {
			log.Printf("export xlsx: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not generate Excel workbook.")
			return
		}
		suffix := "-results.xlsx"
		if aud == export.AudiencePublic {
			suffix = "-public-results.xlsx"
		}
		filename := export.SafeFilename(v.Name, v.Date) + suffix
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/sessions/{id}/export.csv", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("export csv get session: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		aud := exportAudience(r)
		tplID := r.URL.Query().Get("template")
		var data []byte
		if tplID != "" && tplID != "standard" {
			tpl, ok := export.FindTemplate(service.DataDir(), tplID)
			if !ok {
				failure(w, http.StatusBadRequest, session.CodeValidation, "Unknown export template.")
				return
			}
			data, err = export.CSVWithTemplate(v, aud, tpl)
		} else {
			data, err = export.CSVWithAudience(v, aud)
		}
		if err != nil {
			log.Printf("export csv: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not generate CSV file.")
			return
		}
		suffix := "-results.csv"
		if aud == export.AudiencePublic {
			suffix = "-public-results.csv"
		}
		filename := export.SafeFilename(v.Name, v.Date) + suffix
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/sessions/{id}/print", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("export print get session: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		data, err := export.PrintHTMLWithAudience(v, exportAudience(r))
		if err != nil {
			log.Printf("export print html: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not generate printable results page.")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/sessions/{id}/sheets", func(w http.ResponseWriter, r *http.Request) {
		v, err := service.Get(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("export sheets get session: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		data, err := export.BlankSheetsHTMLForDivision(v, r.URL.Query().Get("division"))
		if err != nil {
			log.Printf("export blank sheets: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not generate blank court sheets.")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/sessions/{id}/preview-draw", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		seed, _ := strconv.ParseUint(q.Get("seed"), 10, 64)
		preview, err := service.PreviewDraw(r.PathValue("id"), q.Get("group"), q.Get("format"), q.Get("orderMode"), seed)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, preview)
	})
	mux.HandleFunc("POST /api/sessions/{id}/backup", func(w http.ResponseWriter, r *http.Request) {
		info, err := service.BackupSession(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("backup session: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, info)
	})
	mux.HandleFunc("GET /api/backups", func(w http.ResponseWriter, _ *http.Request) {
		list, err := service.ListBackups()
		if err != nil {
			log.Printf("list backups: %v", err)
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not read local backups.")
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"backups": list})
	})
	mux.HandleFunc("GET /api/backups/{filename}", func(w http.ResponseWriter, r *http.Request) {
		data, name, err := service.ReadBackup(r.PathValue("filename"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("download backup: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		w.Header().Set("Content-Type", "application/x-sqlite3")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /api/backups/restore", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Filename string `json:"filename"`
		}
		body, ok := decodeJSONCommand[struct {
			Filename string `json:"filename"`
		}](w, r)
		if !ok {
			return
		}
		sum, err := service.RestoreBackup(body.Filename)
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("restore backup: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, summary(sum))
	})
	mux.HandleFunc("GET /api/display/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if raw, ok, err := service.RemoteDisplayProjection(id, r.URL.Query().Get("court")); ok {
			if err != nil {
				failure(w, http.StatusBadGateway, session.CodeInternal, "Could not reach Head Table display feed: "+err.Error())
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(raw)
			return
		}
		v, err := service.Get(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("display get session: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, projectPublicDisplayWithScope(v, r.URL.Query().Get("court"), r.URL.Query().Get("layout"), service.CourtFreshness(id), nil, r.URL.Query().Get("division")))
	})
	registerSyncRoutes(mux, service, displayRegistry)
	registerFloorBoardAndDisplayRoutes(mux, service, displayRegistry, lanDisplay)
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
		case "clear-injury":
			injEvt, parseErr := core.ParseEventID(c.InjuryEvent)
			if parseErr != nil {
				err = &session.Error{Code: session.CodeValidation, Message: "select the active injury hold to clear"}
			} else {
				v, err = service.ClearInjury(r.PathValue("id"), c.RequestID, c.InjuryMatchID, string(c.EntrantID), c.Initials, injEvt)
			}
		case "register", "edit", "prepare", "discard-draw", "active-division", "timing", "late", "absence", "settings", "division", "add-division", "division-format":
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
