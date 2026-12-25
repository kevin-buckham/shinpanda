package main

import (
	"log"
	"net/http"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/export"
	"github.com/kevin-buckham/shinpanda/internal/session"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
	"github.com/kevin-buckham/shinpanda/web"
)

func registerFloorBoardAndDisplayRoutes(
	mux *http.ServeMux,
	service *session.Service,
	registry *shsync.DisplayRegistry,
	lanDisplay *shsync.DisplayLANServer,
) {
	// Phase 5 Head-Table Floor Board (Oversight Dashboard)
	mux.HandleFunc("GET /api/sessions/{id}/floorboard", func(w http.ResponseWriter, r *http.Request) {
		fb, err := service.FloorBoard(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("floorboard: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, fb)
	})

	// Phase 5 Live Match Ownership Transfers (Request + Force)
	mux.HandleFunc("POST /api/sessions/{id}/transfers/request", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID    string          `json:"requestID"`
			Operator     string          `json:"operator,omitempty"`
			FromCourtID  core.EntityID   `json:"fromCourtID"`
			ToCourtID    core.EntityID   `json:"toCourtID"`
			MatchIDs     []core.EntityID `json:"matchIDs"`
			Note         string          `json:"note,omitempty"`
			InstructedBy string          `json:"instructedBy,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		if _, err := service.RequestMatchTransfer(id, body.RequestID, body.Operator, body.FromCourtID, body.ToCourtID, body.MatchIDs, body.Note, body.InstructedBy); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		fb, err := service.FloorBoard(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, fb)
	})

	mux.HandleFunc("POST /api/sessions/{id}/transfers/force", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID    string          `json:"requestID"`
			Operator     string          `json:"operator,omitempty"`
			TransferID   core.EntityID   `json:"transferID,omitempty"`
			FromCourtID  core.EntityID   `json:"fromCourtID,omitempty"`
			ToCourtID    core.EntityID   `json:"toCourtID,omitempty"`
			MatchIDs     []core.EntityID `json:"matchIDs,omitempty"`
			Note         string          `json:"note,omitempty"`
			InstructedBy string          `json:"instructedBy,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		if _, err := service.ForceMatchTransfer(id, body.RequestID, body.Operator, body.TransferID, body.FromCourtID, body.ToCourtID, body.MatchIDs, body.Note, body.InstructedBy); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		fb, err := service.FloorBoard(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, fb)
	})

	// Phase 4/5 Head-Table Announcements
	mux.HandleFunc("POST /api/sessions/{id}/announcements", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID     string        `json:"requestID"`
			Operator      string        `json:"operator,omitempty"`
			ID            core.EntityID `json:"id,omitempty"`
			Text          string        `json:"text"`
			TargetCourtID core.EntityID `json:"targetCourtID,omitempty"`
			Active        bool          `json:"active"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		if _, err := service.PublishAnnouncement(id, body.RequestID, body.Operator, body.ID, body.Text, body.TargetCourtID, body.Active); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		fb, err := service.FloorBoard(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, fb)
	})

	// Phase 5 Optional Spirit Award (Kantosho)
	mux.HandleFunc("POST /api/sessions/{id}/spirit-award", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID    string        `json:"requestID"`
			Operator     string        `json:"operator,omitempty"`
			DivisionID   core.EntityID `json:"divisionID"`
			CompetitorID core.EntityID `json:"competitorID,omitempty"`
			SelectedBy   string        `json:"selectedBy,omitempty"`
			Note         string        `json:"note,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		if _, err := service.RecordSpiritAward(id, body.RequestID, body.Operator, body.DivisionID, body.CompetitorID, body.SelectedBy, body.Note); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		fb, err := service.FloorBoard(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, fb)
	})

	// Phase 4 Remote TV Display Management & Opt-In TLS LAN Display Server
	buildDisplayList := func(sessionID string) map[string]any {
		paired, pending := registry.ListForSession(sessionID)
		if paired == nil {
			paired = []shsync.PublicAssignmentInfo{}
		}
		if pending == nil {
			pending = []shsync.PendingDisplayCode{}
		}
		running, addr, activeSession := lanDisplay.Status()
		return map[string]any{
			"paired":          paired,
			"pendingCodes":    pending,
			"lanDisplayOn":    running && activeSession == sessionID,
			"lanDisplayAddr":  addr,
			"lanIPs":          shsync.LocalLANIPs(),
			"lanDisplayOther": running && activeSession != "" && activeSession != sessionID,
		}
	}

	mux.HandleFunc("GET /api/sessions/{id}/displays", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, err := service.Get(id); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, buildDisplayList(id))
	})

	mux.HandleFunc("POST /api/sessions/{id}/displays/server", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			Action     string `json:"action"` // "start" | "stop"
			ListenAddr string `json:"listenAddr,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		dev, priv, isMain, err := service.StationIdentity(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		if !isMain {
			failure(w, http.StatusConflict, session.CodeConflict, "Only the active Head Table (Main) can manage the LAN TV display server.")
			return
		}
		switch body.Action {
		case "start":
			if _, err := lanDisplay.Start(id, body.ListenAddr, dev, priv); err != nil {
				failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not start LAN TV display server: "+err.Error())
				return
			}
		case "stop":
			_ = lanDisplay.Stop()
		default:
			failure(w, http.StatusBadRequest, session.CodeValidation, "Choose action start or stop.")
			return
		}
		sendJSON(w, http.StatusOK, buildDisplayList(id))
	})

	mux.HandleFunc("POST /api/sessions/{id}/displays/pair", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			Code   string               `json:"code"`
			Name   string               `json:"name,omitempty"`
			Config shsync.DisplayConfig `json:"config"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		_, _, isMain, err := service.StationIdentity(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		if !isMain {
			failure(w, http.StatusConflict, session.CodeConflict, "Only the active Head Table (Main) can pair LAN TVs.")
			return
		}
		if _, err := registry.ApproveBrowserCode(id, body.Code, body.Name, body.Config); err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, buildDisplayList(id))
	})

	mux.HandleFunc("POST /api/sessions/{id}/displays/assign", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			DisplayID string               `json:"displayID"`
			Kind      string               `json:"kind,omitempty"`
			Name      string               `json:"name,omitempty"`
			Config    shsync.DisplayConfig `json:"config"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		_, _, isMain, err := service.StationIdentity(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		if !isMain {
			failure(w, http.StatusConflict, session.CodeConflict, "Only the active Head Table (Main) can update paired TV assignments.")
			return
		}
		if _, err := registry.SetAssignment(id, body.DisplayID, body.Kind, body.Name, body.Config); err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, buildDisplayList(id))
	})

	mux.HandleFunc("POST /api/sessions/{id}/displays/revoke", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			DisplayID string `json:"displayID"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		_, _, isMain, err := service.StationIdentity(id)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		if !isMain {
			failure(w, http.StatusConflict, session.CodeConflict, "Only the active Head Table (Main) can unpair TVs.")
			return
		}
		if err := registry.RevokeDisplay(id, body.DisplayID); err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, buildDisplayList(id))
	})

	// Phase 5 Configurable Export Templates (D17)
	mux.HandleFunc("GET /api/export-templates", func(w http.ResponseWriter, _ *http.Request) {
		sendJSON(w, http.StatusOK, map[string]any{
			"templates": export.ListTemplates(service.DataDir()),
		})
	})
	mux.HandleFunc("POST /api/export-templates", func(w http.ResponseWriter, r *http.Request) {
		tpl, ok := decodeJSONCommand[export.ExportTemplate](w, r)
		if !ok {
			return
		}
		list, err := export.SaveTemplate(service.DataDir(), tpl)
		if err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"templates": list})
	})
	mux.HandleFunc("DELETE /api/export-templates/{templateID}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("templateID"))
		list, err := export.DeleteTemplate(service.DataDir(), id)
		if err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{"templates": list})
	})
}

func newAppDisplayStack(service *session.Service) (*shsync.DisplayRegistry, *shsync.DisplayLANServer) {
	dataDir := ""
	if service != nil {
		dataDir = service.DataDir()
	}
	registry := shsync.OpenDisplayRegistry(dataDir)
	lanDisplay := shsync.NewDisplayLANServer(registry, web.Files, func(a shsync.DisplayAssignment) (any, error) {
		v, err := service.Get(a.SessionID)
		if err != nil {
			return nil, err
		}
		fresh := service.CourtFreshness(a.SessionID)
		cp := a
		return projectPublicDisplayWithScope(v, "", "", fresh, &cp), nil
	})
	return registry, lanDisplay
}
