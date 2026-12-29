package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
	"github.com/kevin-buckham/shinpanda/internal/session"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

func registerSyncRoutes(mux *http.ServeMux, service *session.Service, displayRegistry *shsync.DisplayRegistry) {
	displayFuncFor := func(sessionID string) shsync.DisplayProjectionFunc {
		return func(viewerDevice core.DeviceID, courtID core.EntityID) (any, error) {
			if displayRegistry != nil && viewerDevice != "" && displayRegistry.IsRevokedDisplay(sessionID, string(viewerDevice)) {
				return nil, errors.New("display assignment revoked")
			}
			v, err := service.Get(sessionID)
			if err != nil {
				return nil, err
			}
			fresh := service.CourtFreshness(sessionID)
			var assigned *shsync.DisplayAssignment
			if displayRegistry != nil && viewerDevice != "" {
				if a, ok := displayRegistry.LookupByDisplayID(sessionID, string(viewerDevice)); ok {
					cp := a
					assigned = &cp
				} else {
					// Fail-closed for unassigned mTLS displays: stay in server-enforced
					// Standby/Privacy until Head Table explicitly assigns a layout & scope!
					assigned = &shsync.DisplayAssignment{
						DisplayID: string(viewerDevice),
						SessionID: sessionID,
						Kind:      "mtls",
						Name:      string(viewerDevice),
						Config: shsync.DisplayConfig{
							Layout:     "hall",
							Style:      "modern",
							LeftSide:   "red",
							ScreenMode: "privacy",
						},
					}
				}
			}
			return projectPublicDisplayWithScope(v, string(courtID), "", fresh, assigned), nil
		}
	}

	// LAN discovery (mDNS + local IPs)
	mux.HandleFunc("GET /api/sync/discover", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
		defer cancel()
		hubs := shsync.DiscoverLANHubs(ctx, 1200*time.Millisecond)
		sendJSON(w, http.StatusOK, map[string]any{
			"hubs":   hubs,
			"lanIPs": shsync.LocalLANIPs(),
		})
	})

	// On-demand safe WCH CH343 LoRa USB dongle scanner
	mux.HandleFunc("GET /api/lora/ports", func(w http.ResponseWriter, _ *http.Request) {
		ports, err := lora.DiscoverPorts()
		if err != nil {
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not scan USB LoRa ports.")
			return
		}
		if ports == nil {
			ports = []lora.PortInfo{}
		}
		sendJSON(w, http.StatusOK, map[string]any{"ports": ports})
	})

	// Start/stop 915 MHz LoRa radio sync for a session
	mux.HandleFunc("POST /api/sessions/{id}/sync/lora/start", func(w http.ResponseWriter, r *http.Request) {
		body, ok := decodeJSONCommand[session.LoRaStartOptions](w, r)
		if !ok {
			return
		}
		sid := r.PathValue("id")
		if _, err := service.StartLoRaSync(sid, body); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		ov, err := service.SyncOverview(sid)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})
	mux.HandleFunc("POST /api/sessions/{id}/sync/lora/stop", func(w http.ResponseWriter, r *http.Request) {
		sid := r.PathValue("id")
		if err := service.StopLoRaSync(sid); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		ov, err := service.SyncOverview(sid)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})

	// On-demand removable USB drive scanner (never runs in background on startup)
	mux.HandleFunc("GET /api/sync/usb", func(w http.ResponseWriter, _ *http.Request) {
		drives, err := shsync.ScanRemovableDrives()
		if err != nil {
			failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not scan removable USB drives.")
			return
		}
		if drives == nil {
			drives = []shsync.USBDrive{}
		}
		sendJSON(w, http.StatusOK, map[string]any{"drives": drives})
	})

	// Commit-then-reveal LAN join (Start + Poll)
	mux.HandleFunc("POST /api/sync/join/lan", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			HostAddr    string           `json:"hostAddr"`
			Code        string           `json:"code"`
			StationName string           `json:"stationName"`
			Role        core.StationRole `json:"role"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		status, pairID, err := service.StartLANJoin(body.HostAddr, body.Code, body.StationName, body.Role)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{
			"pairID": pairID,
			"status": status,
		})
	})
	mux.HandleFunc("GET /api/sync/join/lan/{pairID}", func(w http.ResponseWriter, r *http.Request) {
		status, err := service.PollLANJoin(r.PathValue("pairID"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, status)
	})

	// USB .shinpanda-enroll inspect (accepts raw bytes OR JSON {usbPath}) & accept
	mux.HandleFunc("POST /api/sync/join/usb/inspect", func(w http.ResponseWriter, r *http.Request) {
		var raw []byte
		var err error
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media == "application/json" {
			type req struct {
				FileBase64 string `json:"fileBase64,omitempty"`
				USBPath    string `json:"usbPath,omitempty"`
			}
			body, ok := decodeLargeJSONCommand[req](w, r, 24<<20)
			if !ok {
				return
			}
			raw, err = decodePayloadOrUSBFile(body.FileBase64, body.USBPath, ".shinpanda-enroll")
		} else {
			raw, err = readUploadOrUSBPath(r, shsync.MaxPackFileBytes+65536)
		}
		if err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		_, preview, err := shsync.InspectEnrollBundle(raw)
		if err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		sendJSON(w, http.StatusOK, preview)
	})
	mux.HandleFunc("POST /api/sync/join/usb/accept", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			FileBase64 string `json:"fileBase64,omitempty"`
			USBPath    string `json:"usbPath,omitempty"`
			LocalName  string `json:"localName,omitempty"`
			Operator   string `json:"operator,omitempty"`
		}
		body, ok := decodeLargeJSONCommand[req](w, r, 24<<20)
		if !ok {
			return
		}
		raw, err := decodePayloadOrUSBFile(body.FileBase64, body.USBPath, ".shinpanda-enroll")
		if err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		sum, preview, err := service.AcceptEnrollBundle(raw, body.LocalName, body.Operator)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{
			"session": summary(sum),
			"preview": preview,
		})
	})

	// Remove tournament from laptop (post-event volunteer laptop cleanup)
	mux.HandleFunc("DELETE /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := service.RemoveSession(r.PathValue("id")); err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, map[string]bool{"removed": true})
	})

	// Per-session Sync Overview
	mux.HandleFunc("GET /api/sessions/{id}/sync", func(w http.ResponseWriter, r *http.Request) {
		ov, err := service.SyncOverview(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})

	// Start / Stop / Rotate LAN Hub
	mux.HandleFunc("POST /api/sessions/{id}/sync/hub", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			Action     string `json:"action"` // "start", "stop", "rotate"
			ListenAddr string `json:"listenAddr,omitempty"`
			EnableMDNS *bool  `json:"enableMDNS,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		var ov session.SyncOverview
		var err error
		switch body.Action {
		case "start":
			mdns := true
			if body.EnableMDNS != nil {
				mdns = *body.EnableMDNS
			}
			ov, err = service.StartLANHub(id, body.ListenAddr, mdns, displayFuncFor(id))
		case "stop":
			ov, err = service.StopLANHub(id)
		case "rotate":
			ov, err = service.RotatePairCode(id)
		default:
			failure(w, http.StatusBadRequest, session.CodeValidation, "Choose action start, stop, or rotate.")
			return
		}
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})

	// Approve / Reject LAN Pairing
	mux.HandleFunc("POST /api/sessions/{id}/sync/pair/approve", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			PairID   string           `json:"pairID"`
			SAS      string           `json:"sas"`
			Role     core.StationRole `json:"role"`
			CourtID  core.EntityID    `json:"courtID,omitempty"`
			Operator string           `json:"operator,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		ov, err := service.ApprovePairing(r.PathValue("id"), body.PairID, body.SAS, body.Role, body.CourtID, body.Operator)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})
	mux.HandleFunc("POST /api/sessions/{id}/sync/pair/reject", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			PairID string `json:"pairID"`
			Reason string `json:"reason,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		ov, err := service.RejectPairing(r.PathValue("id"), body.PairID, body.Reason)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})

	// Standby Designation & Promotion
	mux.HandleFunc("POST /api/sessions/{id}/sync/standby", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID string        `json:"requestID"`
			DeviceID  core.DeviceID `json:"deviceID"`
			Operator  string        `json:"operator,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		ov, err := service.DesignateStandby(r.PathValue("id"), body.RequestID, body.Operator, body.DeviceID)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})
	mux.HandleFunc("POST /api/sessions/{id}/sync/promote", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID  string `json:"requestID"`
			Operator   string `json:"operator,omitempty"`
			ListenAddr string `json:"listenAddr,omitempty"`
			StartHub   bool   `json:"startHub,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		listen := body.ListenAddr
		if body.StartHub && listen == "" {
			listen = fmt.Sprintf(":%d", shsync.DefaultSyncPort)
		}
		ov, err := service.PromoteToMain(id, body.RequestID, body.Operator, listen, true, displayFuncFor(id))
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})

	// Add physical court (multi-court setup from Head Table)
	mux.HandleFunc("POST /api/sessions/{id}/sync/courts", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID string `json:"requestID"`
			Name      string `json:"name"`
			Operator  string `json:"operator,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		ov, err := service.AddCourt(r.PathValue("id"), body.RequestID, body.Name, body.Operator)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})

	// Adopt stranded ReviewInbox or external result
	mux.HandleFunc("POST /api/sessions/{id}/sync/adopt", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID  string              `json:"requestID"`
			Operator   string              `json:"operator,omitempty"`
			Adoption   core.ResultAdoption `json:"adoption"`
			Supersedes string              `json:"supersedes,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		var sup []core.EventID
		if strings.TrimSpace(body.Supersedes) != "" {
			parsed, err := core.ParseEventID(body.Supersedes)
			if err != nil {
				failure(w, http.StatusBadRequest, session.CodeValidation, "Invalid supersedes event revision.")
				return
			}
			sup = append(sup, parsed)
		}
		v, err := service.AdoptResult(r.PathValue("id"), body.RequestID, body.Operator, body.Adoption, sup...)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, summary(v.Summary))
	})

	// Court Reassignment, Non-Stranding Handoff & Station Revocation
	mux.HandleFunc("POST /api/sessions/{id}/sync/reassign-court", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID string        `json:"requestID"`
			CourtID   core.EntityID `json:"courtID"`
			DeviceID  core.DeviceID `json:"deviceID"`
			Operator  string        `json:"operator,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		ov, err := service.ReassignCourt(r.PathValue("id"), body.RequestID, body.Operator, body.CourtID, body.DeviceID)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})
	mux.HandleFunc("POST /api/sessions/{id}/sync/handoff", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			CourtID core.EntityID `json:"courtID"`
			Cancel  bool          `json:"cancel,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		ov, err := service.RequestCourtHandoff(r.PathValue("id"), body.CourtID, body.Cancel)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})
	mux.HandleFunc("POST /api/sessions/{id}/sync/revoke", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID string        `json:"requestID"`
			DeviceID  core.DeviceID `json:"deviceID"`
			Operator  string        `json:"operator,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		ov, err := service.RevokeStation(r.PathValue("id"), body.RequestID, body.Operator, body.DeviceID)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, ov)
	})

	// Attach Whiteboard Session
	mux.HandleFunc("POST /api/sessions/{id}/sync/attach-whiteboard", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID       string `json:"requestID"`
			SourceSessionID string `json:"sourceSessionID"`
			DivisionName    string `json:"divisionName,omitempty"`
			Operator        string `json:"operator,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		rep, err := service.AttachWhiteboard(r.PathValue("id"), body.SourceSessionID, body.RequestID, body.Operator, body.DivisionName)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, rep)
	})

	// USB .ktpack Download, Upload/Import, and Direct-to-USB Atomic Save
	mux.HandleFunc("GET /api/sessions/{id}/ktpack", func(w http.ResponseWriter, r *http.Request) {
		raw, filename, err := service.ExportPack(r.PathValue("id"))
		if err != nil {
			code, msg := session.ClassifyError(err)
			if code == session.CodeInternal {
				log.Printf("export ktpack: %v", err)
			}
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	})
	mux.HandleFunc("POST /api/sessions/{id}/ktpack", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			FileBase64 string `json:"fileBase64,omitempty"`
			USBPath    string `json:"usbPath,omitempty"`
		}
		body, ok := decodeLargeJSONCommand[req](w, r, 24<<20)
		if !ok {
			return
		}
		raw, err := decodePayloadOrUSBFile(body.FileBase64, body.USBPath, ".ktpack")
		if err != nil {
			failure(w, http.StatusBadRequest, session.CodeValidation, err.Error())
			return
		}
		res, err := service.ImportPack(r.PathValue("id"), raw)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /api/sessions/{id}/ktpack/save-usb", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			DrivePath string `json:"drivePath"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		if !isDetectedUSBPath(body.DrivePath, true) {
			failure(w, http.StatusBadRequest, session.CodeValidation, "Choose a detected removable USB drive.")
			return
		}
		saved, err := service.ExportPackToDir(r.PathValue("id"), body.DrivePath)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		sendJSON(w, http.StatusOK, map[string]string{
			"path":    saved,
			"message": "Saved — safe to unplug",
		})
	})

	// Create .shinpanda-enroll USB Invite Bundle
	mux.HandleFunc("POST /api/sessions/{id}/enroll-bundle", func(w http.ResponseWriter, r *http.Request) {
		type req struct {
			RequestID   string           `json:"requestID"`
			StationName string           `json:"stationName"`
			Role        core.StationRole `json:"role"`
			CourtID     core.EntityID    `json:"courtID,omitempty"`
			Operator    string           `json:"operator,omitempty"`
			DrivePath   string           `json:"drivePath,omitempty"`
		}
		body, ok := decodeJSONCommand[req](w, r)
		if !ok {
			return
		}
		raw, filename, preview, err := service.CreateEnrollBundle(r.PathValue("id"), body.StationName, body.Role, body.CourtID, body.Operator, body.RequestID)
		if err != nil {
			code, msg := session.ClassifyError(err)
			failure(w, statusForErrorCode(code), code, msg)
			return
		}
		if body.DrivePath != "" {
			if !isDetectedUSBPath(body.DrivePath, true) {
				failure(w, http.StatusBadRequest, session.CodeValidation, "Choose a detected removable USB drive.")
				return
			}
			dest := filepath.Join(body.DrivePath, filename)
			if err := shsync.WriteFileAtomic(dest, raw, 0600); err != nil {
				failure(w, http.StatusInternalServerError, session.CodeInternal, "Could not save enrollment file to USB.")
				return
			}
			sendJSON(w, http.StatusOK, map[string]any{
				"filename": filename,
				"path":     dest,
				"preview":  preview,
				"message":  "Saved — safe to unplug",
			})
			return
		}
		sendJSON(w, http.StatusOK, map[string]any{
			"filename":   filename,
			"fileBase64": base64.StdEncoding.EncodeToString(raw),
			"preview":    preview,
		})
	})
}

func decodeLargeJSONCommand[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, bool) {
	var cmd T
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		failure(w, http.StatusUnsupportedMediaType, session.CodeValidation, "Send a JSON command.")
		return cmd, false
	}
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&cmd); err != nil {
		failure(w, http.StatusBadRequest, session.CodeValidation, "Invalid command payload.")
		return cmd, false
	}
	if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
		failure(w, http.StatusBadRequest, session.CodeValidation, "Send one JSON command.")
		return cmd, false
	}
	return cmd, true
}

func readUploadOrUSBPath(r *http.Request, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, limit))
	if err != nil {
		return nil, err
	}
	return body, nil
}

func decodePayloadOrUSBFile(fileBase64, usbPath, wantExt string) ([]byte, error) {
	if fileBase64 != "" {
		raw, err := base64.StdEncoding.DecodeString(fileBase64)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 file payload")
		}
		return raw, nil
	}
	if usbPath != "" {
		if !strings.HasSuffix(strings.ToLower(usbPath), wantExt) || !isDetectedUSBPath(usbPath, false) {
			return nil, fmt.Errorf("file must come from a detected removable USB drive (%s)", wantExt)
		}
		fi, err := os.Lstat(usbPath)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > shsync.MaxPackFileBytes+65536 {
			return nil, fmt.Errorf("USB file is unavailable or too large")
		}
		return os.ReadFile(usbPath)
	}
	return nil, fmt.Errorf("select a %s file or USB drive", wantExt)
}

func isDetectedUSBPath(target string, expectDir bool) bool {
	clean := filepath.Clean(target)
	drives, err := shsync.ScanRemovableDrives()
	if err != nil {
		return false
	}
	for _, d := range drives {
		root := filepath.Clean(d.Path)
		if expectDir {
			if clean == root {
				return true
			}
			continue
		}
		for _, f := range d.Files {
			if filepath.Clean(f.Path) == clean {
				return true
			}
		}
	}
	return false
}
