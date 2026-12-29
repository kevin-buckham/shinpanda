package session

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
	"github.com/kevin-buckham/shinpanda/internal/store"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

type remoteDisplayConn struct {
	SessionID      string
	TournamentName string
	HostAddr       string
	StationDevice  core.DeviceID
	Client         *http.Client
}

// StationInfo describes one enrolled laptop for the Head Table's Stations UI.
type StationInfo struct {
	DeviceID       core.DeviceID    `json:"deviceID"`
	Name           string           `json:"name"`
	Role           core.StationRole `json:"role"`
	Revoked        bool             `json:"revoked,omitempty"`
	IsSelf         bool             `json:"isSelf,omitempty"`
	IsMain         bool             `json:"isMain,omitempty"`
	IsStandby      bool             `json:"isStandby,omitempty"`
	CourtID        core.EntityID    `json:"courtID,omitempty"`
	CourtName      string           `json:"courtName,omitempty"`
	LastSeenAt     int64            `json:"lastSeenAt,omitempty"`
	LastSeq        uint64           `json:"lastSeq,omitempty"`
	HandoffPending bool             `json:"handoffPending,omitempty"`
	HandoffCourtID core.EntityID    `json:"handoffCourtID,omitempty"`
}

// CourtAssignmentInfo lists each physical court and its current owning device.
type CourtAssignmentInfo struct {
	CourtID         core.EntityID `json:"courtID"`
	Name            string        `json:"name"`
	DeviceID        core.DeviceID `json:"deviceID"`
	StationName     string        `json:"stationName,omitempty"`
	AssignmentEvent string        `json:"assignmentEvent,omitempty"`
}

// ReviewInboxDetail enriches one stranded ReviewInbox item with its reported
// scorecard and the current official match status so Head Table can compare
// side-by-side against paper and adopt it in place when verified.
type ReviewInboxDetail struct {
	core.InboxItem
	EventIDStr        string               `json:"eventID"`
	EventType         string               `json:"eventType,omitempty"`
	StationName       string               `json:"stationName,omitempty"`
	MatchCode         string               `json:"matchCode,omitempty"`
	Group             string               `json:"group,omitempty"`
	Red               string               `json:"red,omitempty"`
	White             string               `json:"white,omitempty"`
	StrandedSummary   string               `json:"strandedSummary,omitempty"`
	StrandedMarks     string               `json:"strandedMarks,omitempty"`
	StrandedOperator  string               `json:"strandedOperator,omitempty"`
	CurrentStatus     string               `json:"currentStatus,omitempty"`
	CurrentResultID   string               `json:"currentResultID,omitempty"`
	CurrentInProgress bool                 `json:"currentInProgress,omitempty"`
	SupersededWarning string               `json:"supersededWarning,omitempty"`
	CanAdopt          bool                 `json:"canAdopt,omitempty"`
	AlreadyAdopted    bool                 `json:"alreadyAdopted,omitempty"`
	ProposedAdoption  *core.ResultAdoption `json:"proposedAdoption,omitempty"`
}

// SyncOverview provides the full multi-court sync status for a session.
type SyncOverview struct {
	SessionID            string                   `json:"sessionID"`
	DeviceID             core.DeviceID            `json:"deviceID"`
	Role                 core.StationRole         `json:"role"`
	BootstrapFingerprint string                   `json:"bootstrapFingerprint"`
	IsMain               bool                     `json:"isMain"`
	IsStandby            bool                     `json:"isStandby"`
	AuthorityMain        core.DeviceID            `json:"authorityMain"`
	AuthorityMainName    string                   `json:"authorityMainName"`
	AuthorityMovedTo     string                   `json:"authorityMovedTo,omitempty"`
	StandbyDevice        core.DeviceID            `json:"standbyDevice,omitempty"`
	HubRunning           bool                     `json:"hubRunning"`
	HubAddr              string                   `json:"hubAddr,omitempty"`
	LANIPs               []string                 `json:"lanIPs,omitempty"`
	PairCode             string                   `json:"pairCode,omitempty"`
	PairCodeExpiresAt    int64                    `json:"pairCodeExpiresAt,omitempty"`
	PendingPairings      []shsync.PendingPair     `json:"pendingPairings,omitempty"`
	Stations             []StationInfo            `json:"stations"`
	Courts               []CourtAssignmentInfo    `json:"courts"`
	ReviewInbox          []core.InboxItem         `json:"reviewInbox,omitempty"`
	ReviewInboxDetails   []ReviewInboxDetail      `json:"reviewInboxDetails,omitempty"`
	Forks                []store.ForkRecord       `json:"forks,omitempty"`
	ClientStatus         *shsync.SyncClientStatus `json:"clientStatus,omitempty"`
	LoRa                 *lora.TransportStatus    `json:"lora,omitempty"`
	IsRemoteDisplay      bool                     `json:"isRemoteDisplay,omitempty"`
	RemoteHostAddr       string                   `json:"remoteHostAddr,omitempty"`
}

// LANJoinStatus reports the progress of a commit-then-reveal LAN join.
type LANJoinStatus struct {
	Status         string           `json:"status"` // "awaiting_approval", "approved", "rejected"
	SAS            string           `json:"sas,omitempty"`
	TournamentName string           `json:"tournamentName,omitempty"`
	SessionID      string           `json:"sessionID,omitempty"`
	Role           core.StationRole `json:"role,omitempty"`
	Reason         string           `json:"reason,omitempty"`
}

// AttachWhiteboardReport summarizes bouts imported from an offline Whiteboard session.
type AttachWhiteboardReport struct {
	DivisionName    string `json:"divisionName"`
	AdoptedBouts    int    `json:"adoptedBouts"`
	SkippedExisting int    `json:"skippedExisting"`
	AddedPlayers    int    `json:"addedPlayers"`
}

func (s *Service) notifySyncChanged(sessionID string, urgent bool) {
	s.mu.Lock()
	hub := s.hubs[sessionID]
	client := s.clients[sessionID]
	loraRT := s.loras[sessionID]
	s.mu.Unlock()
	if hub != nil {
		hub.NotifyChanged()
	}
	if client != nil {
		if urgent {
			client.NotifyUrgent()
		} else {
			client.NotifyChanged()
		}
	}
	if loraRT != nil {
		loraRT.TriggerSync()
	}
}

func (s *Service) refreshSummary(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	tx, err := s.catalog.Begin()
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	l, err := s.openLocked(tx, sessionID, false, CreateOptions{})
	if err != nil {
		return
	}
	rev, err := l.db.Revision()
	if err != nil {
		return
	}
	v, err := l.view()
	if err != nil {
		return
	}
	if saveSummary(tx, rev, v.Summary) == nil {
		_ = tx.Commit()
	}
}

func (s *Service) markReplicated(sessionID string) {
	_, _ = s.catalog.Exec("UPDATE sessions SET replicated=1 WHERE id=?", sessionID)
}

func (s *Service) setSyncHubAddr(sessionID, addr string) {
	_, _ = s.catalog.Exec("UPDATE sessions SET replicated=1, sync_hub_addr=? WHERE id=?", addr, sessionID)
}

func contiguousSeq(db *store.Store, dev core.DeviceID) (uint64, error) {
	if dev == "" {
		return 0, nil
	}
	log, _, err := db.RestoreLog(nil)
	if err != nil {
		return 0, err
	}
	return log.VersionVector()[dev], nil
}

func (s *Service) ensureRestoredClient(sessionID string, l *local) *shsync.SyncClient {
	if existing, ok := s.clients[sessionID]; ok {
		return existing
	}
	var hubAddr string
	if err := s.catalog.QueryRow("SELECT COALESCE(sync_hub_addr, '') FROM sessions WHERE id=?", sessionID).Scan(&hubAddr); err != nil || hubAddr == "" {
		return nil
	}
	bootstrap, keys, err := l.db.PublicTrust()
	if err != nil || bootstrap == "" {
		return nil
	}
	log, _, err := l.db.RestoreLog(nil)
	if err != nil {
		return nil
	}
	st := core.FoldTournament(log, bootstrap)
	if st.Authority.Main == l.device {
		return nil
	}
	var pins []ed25519.PublicKey
	if k := keys[st.Authority.Main]; len(k) == ed25519.PublicKeySize {
		pins = append(pins, k)
	}
	if st.Authority.Backup != "" {
		if k := keys[st.Authority.Backup]; len(k) == ed25519.PublicKeySize {
			pins = append(pins, k)
		}
	}
	client, err := shsync.NewSyncClient(l.db, l.device, l.key, hubAddr, pins, func(rep store.ImportReport) {
		if rep.Inserted > 0 {
			s.refreshSummary(sessionID)
			go func() { _, _ = s.ReconcilePendingTransfers(sessionID) }()
		}
	})
	if err != nil {
		return nil
	}
	client.OnHubChanged(func(newAddr string) {
		s.mu.Lock()
		if !s.closed {
			s.setSyncHubAddr(sessionID, newAddr)
		}
		s.mu.Unlock()
	})
	s.clients[sessionID] = client
	client.Start()
	go func() { _, _ = s.ReconcilePendingTransfers(sessionID) }()
	return client
}

// SyncOverview builds the multi-court sync status for sessionID.
func (s *Service) SyncOverview(sessionID string) (SyncOverview, error) {
	s.mu.Lock()
	if rd, ok := s.remoteDisplays[sessionID]; ok {
		out := SyncOverview{
			SessionID:       sessionID,
			DeviceID:        rd.StationDevice,
			Role:            core.RoleDisplay,
			IsRemoteDisplay: true,
			RemoteHostAddr:  rd.HostAddr,
		}
		s.mu.Unlock()
		return out, nil
	}
	if s.closed {
		s.mu.Unlock()
		return SyncOverview{}, errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return SyncOverview{}, err
	}
	l, err := s.openLocked(rtx, sessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	if err != nil {
		s.mu.Unlock()
		return SyncOverview{}, err
	}
	hub := s.hubs[sessionID]
	client := s.ensureRestoredClient(sessionID, l)
	s.mu.Unlock()

	bootstrap, keys, err := l.db.PublicTrust()
	if err != nil {
		return SyncOverview{}, err
	}
	log, _, err := l.db.RestoreLog(nil)
	if err != nil {
		return SyncOverview{}, err
	}
	st := core.FoldTournament(log, bootstrap)
	forks, _ := l.db.Forks()

	fp := ""
	if k := keys[bootstrap]; len(k) == ed25519.PublicKeySize {
		fp = core.KeyFingerprint(k)
	}

	myRole := core.RoleCourt
	if enr, ok := st.Devices[l.device]; ok {
		myRole = enr.Role
	} else if st.Authority.Main == l.device {
		myRole = core.RoleMain
	}
	isMain := st.Authority.Main == l.device
	isStandby := st.Authority.Backup == l.device

	mainName := string(st.Authority.Main)
	if enr, ok := st.Devices[st.Authority.Main]; ok && enr.Name != "" {
		mainName = enr.Name
	}

	// Detect if THIS laptop was previously Main (bootstrap or RoleMain) and Standby promoted!
	authorityMovedTo := ""
	if !isMain && (l.device == bootstrap || myRole == core.RoleMain) {
		authorityMovedTo = mainName
	}

	var seenMap map[core.DeviceID]shsync.StationSeen
	if hub != nil {
		seenMap = hub.StationsSeen()
	}

	// Map device -> courts deterministically sorted by court name (single source of truth).
	courtsByDev := map[core.DeviceID][]core.Court{}
	courts := make([]CourtAssignmentInfo, 0, len(st.Courts))
	courtIDs := slices.SortedFunc(maps.Keys(st.Courts), func(a, b core.EntityID) int {
		if st.Courts[a].Name != st.Courts[b].Name {
			if st.Courts[a].Name < st.Courts[b].Name {
				return -1
			}
			return 1
		}
		return strings.Compare(string(a), string(b))
	})
	for _, cid := range courtIDs {
		c := st.Courts[cid]
		courtsByDev[c.DeviceID] = append(courtsByDev[c.DeviceID], c)
		sName := string(c.DeviceID)
		if enr, ok := st.Devices[c.DeviceID]; ok && enr.Name != "" {
			sName = enr.Name
		}
		courts = append(courts, CourtAssignmentInfo{
			CourtID:         c.ID,
			Name:            c.Name,
			DeviceID:        c.DeviceID,
			StationName:     sName,
			AssignmentEvent: c.AssignmentEvent.String(),
		})
	}

	stations := make([]StationInfo, 0, len(st.Devices))
	for _, devID := range slices.Sorted(maps.Keys(st.Devices)) {
		enr := st.Devices[devID]
		info := StationInfo{
			DeviceID:  devID,
			Name:      enr.Name,
			Role:      enr.Role,
			Revoked:   enr.Revoked,
			IsSelf:    devID == l.device,
			IsMain:    devID == st.Authority.Main,
			IsStandby: devID == st.Authority.Backup,
		}
		if assigned := courtsByDev[devID]; len(assigned) > 0 {
			info.CourtID = assigned[0].ID
			names := make([]string, 0, len(assigned))
			for _, c := range assigned {
				names = append(names, c.Name)
			}
			info.CourtName = strings.Join(names, ", ")
		}
		if lastSeq, serr := l.db.LastSeq(devID); serr == nil {
			info.LastSeq = lastSeq
		}
		if seen, ok := seenMap[devID]; ok {
			info.LastSeenAt = seen.LastSeenAt
			info.HandoffPending = seen.HandoffPending
			info.HandoffCourtID = seen.HandoffCourtID
		}
		stations = append(stations, info)
	}
	sort.Slice(stations, func(i, j int) bool {
		if stations[i].IsMain != stations[j].IsMain {
			return stations[i].IsMain
		}
		if stations[i].IsStandby != stations[j].IsStandby {
			return stations[i].IsStandby
		}
		return stations[i].Name < stations[j].Name
	})

	var inboxDetails []ReviewInboxDetail
	if len(st.ReviewInbox) > 0 {
		board, labels := boardAndLabelsFor(st)
		inboxDetails = buildReviewInboxDetails(log, st, board, labels)
	}

	ov := SyncOverview{
		SessionID:            sessionID,
		DeviceID:             l.device,
		Role:                 myRole,
		BootstrapFingerprint: fp,
		IsMain:               isMain,
		IsStandby:            isStandby,
		AuthorityMain:        st.Authority.Main,
		AuthorityMainName:    mainName,
		AuthorityMovedTo:     authorityMovedTo,
		StandbyDevice:        st.Authority.Backup,
		Stations:             stations,
		Courts:               courts,
		ReviewInbox:          st.ReviewInbox,
		ReviewInboxDetails:   inboxDetails,
		Forks:                forks,
	}
	if hub != nil {
		addr := hub.Addr()
		if addr != "" {
			ov.HubRunning = true
			ov.HubAddr = addr
			ov.LANIPs = shsync.LocalLANIPs()
			code, exp := hub.PairCode()
			ov.PairCode = code
			ov.PairCodeExpiresAt = exp.UnixMilli()
			ov.PendingPairings = hub.PendingPairings()
		}
	}
	if client != nil {
		cs := client.Status()
		ov.ClientStatus = &cs
	}
	if loraSt := s.LoRaStatus(sessionID); loraSt != nil {
		ov.LoRa = loraSt
		for i := range ov.Stations {
			if ts, ok := loraSt.PeerLastSeen[ov.Stations[i].DeviceID]; ok && ts > ov.Stations[i].LastSeenAt {
				ov.Stations[i].LastSeenAt = ts
			}
		}
	}
	return ov, nil
}

// StationIdentity returns the local writer's device ID, private key, and whether
// this laptop is currently the active Head Table (Main) for sessionID.
// Used strictly in-process for TLS 1.3 server certificates (never exported over HTTP).
func (s *Service) StationIdentity(sessionID string) (core.DeviceID, ed25519.PrivateKey, bool, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", nil, false, errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return "", nil, false, err
	}
	l, err := s.openLocked(rtx, sessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	s.mu.Unlock()
	if err != nil {
		return "", nil, false, err
	}
	st, err := l.state()
	if err != nil {
		return "", nil, false, err
	}
	return l.device, l.key, st.Authority.Main == l.device, nil
}

// StartLANHub enables the optional dedicated TLS 1.3 sync listener for Main.
func (s *Service) StartLANHub(sessionID, listenAddr string, enableMDNS bool, displayFunc shsync.DisplayProjectionFunc) (SyncOverview, error) {
	if strings.TrimSpace(listenAddr) == "" {
		listenAddr = fmt.Sprintf(":%d", shsync.DefaultSyncPort)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return SyncOverview{}, errors.New("session service is closed")
	}
	if existing, ok := s.hubs[sessionID]; ok && existing.Addr() != "" {
		s.mu.Unlock()
		return s.SyncOverview(sessionID)
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return SyncOverview{}, err
	}
	l, err := s.openLocked(rtx, sessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	if err != nil {
		s.mu.Unlock()
		return SyncOverview{}, err
	}
	bootstrap, _, err := l.db.PublicTrust()
	if err != nil {
		s.mu.Unlock()
		return SyncOverview{}, err
	}
	log, _, err := l.db.RestoreLog(nil)
	if err != nil {
		s.mu.Unlock()
		return SyncOverview{}, err
	}
	st := core.FoldTournament(log, bootstrap)
	if st.Authority.Main != l.device {
		s.mu.Unlock()
		return SyncOverview{}, conflictError("only the active Head Table (Main) can start the LAN sync hub")
	}

	hub := shsync.NewSyncHub(l.db, l.device, l.key, displayFunc, func(rep store.ImportReport) {
		if rep.Inserted > 0 {
			s.refreshSummary(sessionID)
			go func() { _, _ = s.ReconcilePendingTransfers(sessionID) }()
		}
	})
	if _, err := hub.Start(listenAddr, enableMDNS); err != nil {
		s.mu.Unlock()
		return SyncOverview{}, err
	}
	s.hubs[sessionID] = hub
	s.markReplicated(sessionID)
	s.mu.Unlock()
	return s.SyncOverview(sessionID)
}

// StopLANHub stops the optional TLS 1.3 sync listener for sessionID.
func (s *Service) StopLANHub(sessionID string) (SyncOverview, error) {
	s.mu.Lock()
	hub := s.hubs[sessionID]
	delete(s.hubs, sessionID)
	s.mu.Unlock()
	if hub != nil {
		_ = hub.Stop()
	}
	return s.SyncOverview(sessionID)
}

// RotatePairCode issues a fresh 6-character pairing code on the active LAN hub.
func (s *Service) RotatePairCode(sessionID string) (SyncOverview, error) {
	s.mu.Lock()
	hub := s.hubs[sessionID]
	s.mu.Unlock()
	if hub == nil {
		return SyncOverview{}, conflictError("LAN sync hub is not running")
	}
	hub.RotatePairCode()
	return s.SyncOverview(sessionID)
}

// ApprovePairing confirms a pending LAN station join after verifying its 6-digit SAS.
func (s *Service) ApprovePairing(sessionID, pairID, sasInput string, role core.StationRole, courtID core.EntityID, operator string) (SyncOverview, error) {
	s.mu.Lock()
	hub := s.hubs[sessionID]
	if hub == nil {
		s.mu.Unlock()
		return SyncOverview{}, conflictError("LAN sync hub is not running")
	}
	// Hold s.mu across hub.ApprovePairing so Main's local writer seq cannot race
	// with concurrent RequestMatchTransfer batches (hub.ApprovePairing never calls back into Service).
	_, err := hub.ApprovePairing(pairID, sasInput, role, courtID, operator)
	s.mu.Unlock()
	if err != nil {
		return SyncOverview{}, validationError(err.Error())
	}
	s.refreshSummary(sessionID)
	return s.SyncOverview(sessionID)
}

// RejectPairing declines a pending LAN join request.
func (s *Service) RejectPairing(sessionID, pairID, reason string) (SyncOverview, error) {
	s.mu.Lock()
	hub := s.hubs[sessionID]
	s.mu.Unlock()
	if hub == nil {
		return SyncOverview{}, conflictError("LAN sync hub is not running")
	}
	if err := hub.RejectPairing(pairID, reason); err != nil {
		return SyncOverview{}, validationError(err.Error())
	}
	return s.SyncOverview(sessionID)
}

// StartLANJoin initiates commit-then-reveal pairing from a joining laptop to Main.
func (s *Service) StartLANJoin(hostAddr, code, stationName string, role core.StationRole) (LANJoinStatus, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ps, err := shsync.StartLANPairing(ctx, hostAddr, code, stationName, role)
	if err != nil {
		msg := err.Error()
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "connection refused") || strings.Contains(lower, "no such host") || strings.Contains(lower, "i/o timeout") || strings.Contains(lower, "context deadline") || strings.Contains(lower, "network is unreachable") {
			msg = fmt.Sprintf("Could not reach Head Table at %s. Check that multi-court sync is turned on at Head Table and both laptops are on the same network.", hostAddr)
		}
		return LANJoinStatus{}, "", validationError(msg)
	}
	s.mu.Lock()
	s.pendingPairs[ps.PairID] = ps
	s.mu.Unlock()
	return LANJoinStatus{
		Status:         "awaiting_approval",
		SAS:            ps.SAS,
		TournamentName: ps.TournamentName,
		Role:           role,
	}, ps.PairID, nil
}

// PollLANJoin checks approval status; on approval, provisions the local DB or
// remote display connection and starts background mTLS sync automatically.
func (s *Service) PollLANJoin(pairID string) (LANJoinStatus, error) {
	s.mu.Lock()
	ps, ok := s.pendingPairs[pairID]
	s.mu.Unlock()
	if !ok {
		return LANJoinStatus{}, notFoundError("pairing session not found", nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := ps.PollApproval(ctx)
	if err != nil {
		return LANJoinStatus{}, err
	}
	if resp.Status == "rejected" {
		s.mu.Lock()
		delete(s.pendingPairs, pairID)
		s.mu.Unlock()
		return LANJoinStatus{Status: "rejected", Reason: resp.Reason}, nil
	}
	if resp.Status != "approved" {
		return LANJoinStatus{
			Status:         resp.Status,
			SAS:            ps.SAS,
			TournamentName: ps.TournamentName,
			Role:           ps.RequestedRole,
		}, nil
	}

	sessionID := string(resp.TournamentID)
	priv := ed25519.NewKeyFromSeed(ps.StationSeed)
	pub := priv.Public().(ed25519.PublicKey)

	// Display confidentiality: remote displays NEVER create a local tournament SQLite DB or receive .ktpack!
	if resp.Role == core.RoleDisplay {
		cert, err := shsync.NewStationCertificate(ps.StationDevice, priv)
		if err != nil {
			return LANJoinStatus{}, err
		}
		pins := []ed25519.PublicKey{resp.MainPub}
		if len(resp.StandbyPub) == ed25519.PublicKeySize {
			pins = append(pins, resp.StandbyPub)
		}
		client := shsync.NewPinnedMTLSClient(cert, func() []ed25519.PublicKey { return pins }, 10*time.Second)
		s.mu.Lock()
		s.remoteDisplays[sessionID] = &remoteDisplayConn{
			SessionID:      sessionID,
			TournamentName: resp.TournamentName,
			HostAddr:       ps.HostAddr,
			StationDevice:  ps.StationDevice,
			Client:         client,
		}
		delete(s.pendingPairs, pairID)
		s.mu.Unlock()
		return LANJoinStatus{
			Status:         "approved",
			TournamentName: resp.TournamentName,
			SessionID:      sessionID,
			Role:           core.RoleDisplay,
		}, nil
	}

	// Non-display station: stage into a temporary DB so failed joins never strand a partial DB!
	if len(resp.PackBytes) == 0 {
		return LANJoinStatus{}, errors.New("head table approval did not include initial tournament snapshot")
	}
	if !resp.TournamentID.Valid() {
		return LANJoinStatus{}, errors.New("invalid tournament ID from head table")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return LANJoinStatus{}, errors.New("session service is closed")
	}
	// Refuse overwriting an existing local tournament database or unsynced writer key!
	var existingCount int
	if err := s.catalog.QueryRow("SELECT COUNT(1) FROM sessions WHERE id=?", sessionID).Scan(&existingCount); err != nil {
		return LANJoinStatus{}, err
	}
	finalPath := filepath.Join(s.dir, sessionID+".sqlite")
	if existingCount > 0 {
		return LANJoinStatus{}, conflictError("this tournament is already on this laptop — open it from the Welcome screen or remove it first before rejoining")
	}
	if _, statErr := os.Stat(finalPath); statErr == nil {
		return LANJoinStatus{}, conflictError("a local database for this tournament already exists — open it or remove it first before rejoining")
	}
	tmpName := fmt.Sprintf(".%s-join-%d.tmp.sqlite", sessionID, time.Now().UnixNano())
	tmpPath := filepath.Join(s.dir, tmpName)
	cleanupTmp := func() {
		for _, p := range []string{tmpPath, tmpPath + "-wal", tmpPath + "-shm"} {
			_ = os.Remove(p)
		}
	}
	if err := privateDatabaseFile(s.dir, tmpName); err != nil {
		return LANJoinStatus{}, err
	}
	tmpDB, err := store.Open(tmpPath)
	if err != nil {
		cleanupTmp()
		return LANJoinStatus{}, err
	}
	if err := tmpDB.ProvisionStation(resp.BootstrapMain, resp.BootstrapPub, ps.StationDevice, pub); err != nil {
		_ = tmpDB.Close()
		cleanupTmp()
		return LANJoinStatus{}, err
	}
	if _, err := shsync.VerifyAndImportPack(tmpDB, resp.PackBytes); err != nil {
		_ = tmpDB.Close()
		cleanupTmp()
		return LANJoinStatus{}, err
	}
	if err := tmpDB.Close(); err != nil {
		cleanupTmp()
		return LANJoinStatus{}, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		cleanupTmp()
		return LANJoinStatus{}, err
	}
	_ = os.Remove(tmpPath + "-wal")
	_ = os.Remove(tmpPath + "-shm")

	db, err := store.OpenExisting(finalPath)
	if err != nil {
		return LANJoinStatus{}, err
	}
	createdAt := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.catalog.Begin()
	if err != nil {
		_ = db.Close()
		return LANJoinStatus{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`INSERT INTO sessions(id, request, name, created, seed, device, practice, replicated, sync_hub_addr) VALUES(?,?,?,?,?,?,0,1,?)
		 ON CONFLICT(id) DO UPDATE SET name=excluded.name, seed=excluded.seed, device=excluded.device, replicated=1, sync_hub_addr=excluded.sync_hub_addr`,
		sessionID, "lan-join-"+pairID, resp.TournamentName, createdAt, ps.StationSeed, string(ps.StationDevice), ps.HostAddr,
	); err != nil {
		_ = db.Close()
		return LANJoinStatus{}, err
	}
	l := &local{id: sessionID, name: resp.TournamentName, date: createdAt, device: ps.StationDevice, key: priv, db: db}
	rev, _ := db.Revision()
	v, err := l.view()
	if err != nil {
		_ = db.Close()
		return LANJoinStatus{}, err
	}
	if err := saveSummary(tx, rev, v.Summary); err != nil {
		_ = db.Close()
		return LANJoinStatus{}, err
	}
	if err := tx.Commit(); err != nil {
		_ = db.Close()
		return LANJoinStatus{}, err
	}
	s.logs[sessionID] = l
	s.touchLRU(sessionID)

	pins := []ed25519.PublicKey{resp.MainPub}
	if len(resp.StandbyPub) == ed25519.PublicKeySize {
		pins = append(pins, resp.StandbyPub)
	}
	syncClient, err := shsync.NewSyncClient(db, ps.StationDevice, priv, ps.HostAddr, pins, func(rep store.ImportReport) {
		if rep.Inserted > 0 {
			s.refreshSummary(sessionID)
			go func() { _, _ = s.ReconcilePendingTransfers(sessionID) }()
		}
	})
	if err == nil {
		syncClient.OnHubChanged(func(newAddr string) {
			s.mu.Lock()
			if !s.closed {
				s.setSyncHubAddr(sessionID, newAddr)
			}
			s.mu.Unlock()
		})
		s.clients[sessionID] = syncClient
		syncClient.Start()
	}
	delete(s.pendingPairs, pairID)

	return LANJoinStatus{
		Status:         "approved",
		TournamentName: resp.TournamentName,
		SessionID:      sessionID,
		Role:           resp.Role,
	}, nil
}

// RemoteDisplayProjection fetches the minimized public display JSON over mTLS
// when sessionID is a remote Display-only station.
func (s *Service) RemoteDisplayProjection(sessionID, requestedCourt string) ([]byte, bool, error) {
	s.mu.Lock()
	rd, ok := s.remoteDisplays[sessionID]
	s.mu.Unlock()
	if !ok {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	data, err := shsync.FetchRemoteDisplay(ctx, rd.Client, rd.HostAddr, core.EntityID(requestedCourt))
	return data, true, err
}

// ExportPack builds a signed .ktpack v2 byte payload and suggested filename.
func (s *Service) ExportPack(sessionID string) ([]byte, string, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, "", errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return nil, "", err
	}
	l, err := s.openLocked(rtx, sessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	s.mu.Unlock()
	if err != nil {
		return nil, "", err
	}
	bootstrap, _, _ := l.db.PublicTrust()
	log, _, err := l.db.RestoreLog(nil)
	if err != nil {
		return nil, "", err
	}
	st := core.FoldTournament(log, bootstrap)
	senderName := st.Courts[l.courtID(st)].Name
	if enr, ok := st.Devices[l.device]; ok && enr.Name != "" {
		senderName = enr.Name
	}
	raw, _, err := shsync.ExportPack(l.db, l.device, l.key, senderName)
	if err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	if !s.closed {
		s.markReplicated(sessionID)
	}
	s.mu.Unlock()
	slug := safeBackupSlug(senderName)
	if slug == "" {
		slug = "station"
	}
	filename := fmt.Sprintf("%s_%s.ktpack", slug, time.Now().Format("2006-01-02_1504"))
	return raw, filename, nil
}

// ExportPackToDir writes an atomically flushed .ktpack directly onto a mounted USB folder.
func (s *Service) ExportPackToDir(sessionID, dir string) (string, error) {
	raw, filename, err := s.ExportPack(sessionID)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, filename)
	if err := shsync.WriteFileAtomic(dest, raw, 0600); err != nil {
		return "", fmt.Errorf("write update pack to USB: %w", err)
	}
	return dest, nil
}

// ImportPack verifies and atomically imports a .ktpack into sessionID.
func (s *Service) ImportPack(sessionID string, raw []byte) (shsync.PackImportResult, error) {
	var res shsync.PackImportResult
	err := s.with(sessionID, func(l *local, tx *sql.Tx) error {
		var ierr error
		res, ierr = shsync.VerifyAndImportPack(l.db, raw)
		if ierr != nil {
			return validationError(ierr.Error())
		}
		rev, err := l.db.Revision()
		if err != nil {
			return err
		}
		v, err := l.view()
		if err != nil {
			return err
		}
		return saveSummary(tx, rev, v.Summary)
	})
	if err == nil {
		s.mu.Lock()
		if !s.closed {
			s.markReplicated(sessionID)
		}
		s.mu.Unlock()
		if res.Report.Inserted > 0 {
			if _, rerr := s.ReconcilePendingTransfers(sessionID); rerr != nil {
				return res, fmt.Errorf("imported pack, but could not acknowledge pending court transfer: %w", rerr)
			}
			s.notifySyncChanged(sessionID, true)
		}
	}
	return res, err
}

// CreateEnrollBundle creates a one-time signed .shinpanda-enroll invite bundle on Main.
func (s *Service) CreateEnrollBundle(sessionID, stationName string, role core.StationRole, courtID core.EntityID, operator, requestID string) ([]byte, string, shsync.EnrollPreview, error) {
	var raw []byte
	var preview shsync.EnrollPreview
	inviteID := stable(sessionID, "invite", requestID)
	err := s.with(sessionID, func(l *local, tx *sql.Tx) error {
		var berr error
		raw, preview, berr = shsync.CreateEnrollBundle(l.db, l.device, l.key, inviteID, stationName, role, courtID, operator, requestID)
		if berr != nil {
			return validationError(berr.Error())
		}
		rev, err := l.db.Revision()
		if err != nil {
			return err
		}
		v, err := l.view()
		if err != nil {
			return err
		}
		return saveSummary(tx, rev, v.Summary)
	})
	if err != nil {
		return nil, "", shsync.EnrollPreview{}, err
	}
	s.mu.Lock()
	if !s.closed {
		s.markReplicated(sessionID)
	}
	s.mu.Unlock()
	s.notifySyncChanged(sessionID, true)
	slug := safeBackupSlug(stationName)
	if slug == "" {
		slug = "station"
	}
	return raw, slug + ".shinpanda-enroll", preview, nil
}

// AcceptEnrollBundle provisions a fresh local session from a .shinpanda-enroll USB file.
func (s *Service) AcceptEnrollBundle(raw []byte, localName, operator string) (Summary, shsync.EnrollPreview, error) {
	_, preview, err := shsync.InspectEnrollBundle(raw)
	if err != nil {
		return Summary{}, shsync.EnrollPreview{}, validationError(err.Error())
	}
	if preview.Role == core.RoleDisplay {
		return Summary{}, preview, validationError("display stations connect over LAN so they never hold a local copy of tournament history")
	}
	sessionID := string(preview.TournamentID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Summary{}, shsync.EnrollPreview{}, errors.New("session service is closed")
	}
	// Refuse overwriting an existing local tournament database!
	var existingCount int
	if err := s.catalog.QueryRow("SELECT COUNT(1) FROM sessions WHERE id=?", sessionID).Scan(&existingCount); err != nil {
		return Summary{}, shsync.EnrollPreview{}, err
	}
	finalPath := filepath.Join(s.dir, sessionID+".sqlite")
	if existingCount > 0 {
		return Summary{}, shsync.EnrollPreview{}, conflictError("this tournament is already on this laptop — open it from the Welcome screen or remove it first before rejoining")
	}
	if _, statErr := os.Stat(finalPath); statErr == nil {
		return Summary{}, shsync.EnrollPreview{}, conflictError("a local database for this tournament already exists — open it or remove it first before rejoining")
	}
	tmpName := fmt.Sprintf(".%s-usb-%d.tmp.sqlite", sessionID, time.Now().UnixNano())
	tmpPath := filepath.Join(s.dir, tmpName)
	cleanupTmp := func() {
		for _, p := range []string{tmpPath, tmpPath + "-wal", tmpPath + "-shm"} {
			_ = os.Remove(p)
		}
	}
	if err := privateDatabaseFile(s.dir, tmpName); err != nil {
		return Summary{}, shsync.EnrollPreview{}, err
	}
	tmpDB, err := store.Open(tmpPath)
	if err != nil {
		cleanupTmp()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	claim, err := shsync.AcceptEnrollBundle(tmpDB, raw, localName, operator)
	if err != nil {
		_ = tmpDB.Close()
		cleanupTmp()
		return Summary{}, shsync.EnrollPreview{}, validationError(err.Error())
	}
	if err := tmpDB.Close(); err != nil {
		cleanupTmp()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		cleanupTmp()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	_ = os.Remove(tmpPath + "-wal")
	_ = os.Remove(tmpPath + "-shm")

	db, err := store.OpenExisting(finalPath)
	if err != nil {
		return Summary{}, shsync.EnrollPreview{}, err
	}
	priv := ed25519.NewKeyFromSeed(claim.StationSeed)
	createdAt := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.catalog.Begin()
	if err != nil {
		_ = db.Close()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`INSERT INTO sessions(id, request, name, created, seed, device, practice, replicated) VALUES(?,?,?,?,?,?,0,1)
		 ON CONFLICT(id) DO UPDATE SET name=excluded.name, seed=excluded.seed, device=excluded.device, replicated=1`,
		sessionID, "usb-enroll-"+string(preview.InviteID), preview.TournamentName, createdAt, claim.StationSeed, string(claim.StationDevice),
	); err != nil {
		_ = db.Close()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	l := &local{id: sessionID, name: preview.TournamentName, date: createdAt, device: claim.StationDevice, key: priv, db: db}
	rev, _ := db.Revision()
	v, err := l.view()
	if err != nil {
		_ = db.Close()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	if err := saveSummary(tx, rev, v.Summary); err != nil {
		_ = db.Close()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	if err := tx.Commit(); err != nil {
		_ = db.Close()
		return Summary{}, shsync.EnrollPreview{}, err
	}
	s.logs[sessionID] = l
	s.touchLRU(sessionID)
	return v.Summary, preview, nil
}

// DesignateStandby marks an enrolled station as the tournament's Standby Main.
func (s *Service) DesignateStandby(sessionID, requestID, operator string, target core.DeviceID) (SyncOverview, error) {
	_, err := s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can designate a Standby")
		}
		return l.writeBatch([]store.WriteRequest{{
			ID: requestID,
			Draft: store.EventDraft{
				Type: core.BackupMainDesignated,
				Payload: core.BackupDesignation{
					Previous: st.Authority.Revision,
					Backup:   target,
				},
				Operator: operator,
			},
		}})
	})
	if err != nil {
		return SyncOverview{}, err
	}
	return s.SyncOverview(sessionID)
}

// PromoteToMain promotes this designated Standby laptop to active Main, recording
// ThroughSeq against the outgoing Main so slow-clock old Main writes cannot
// overwrite post-promotion authority, then optionally opens the LAN hub so
// courts fail over automatically using their pre-provisioned Standby pin.
func (s *Service) PromoteToMain(sessionID, requestID, operator, listenAddr string, enableMDNS bool, displayFunc shsync.DisplayProjectionFunc) (SyncOverview, error) {
	_, err := s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Backup != l.device {
			return conflictError("this laptop is not the designated Standby Main")
		}
		oldMainSeq, err := contiguousSeq(l.db, st.Authority.Main)
		if err != nil {
			return fmt.Errorf("read outgoing main contiguous sequence: %w", err)
		}
		return l.writeBatch([]store.WriteRequest{{
			ID: requestID,
			Draft: store.EventDraft{
				Type: core.MainChanged,
				Payload: core.MainHandoff{
					Previous:    st.Authority.Revision,
					Designation: st.Authority.BackupDesignationEvent,
					Successor:   l.device,
					ThroughSeq:  oldMainSeq,
				},
				Operator: operator,
			},
		}})
	})
	if err != nil {
		return SyncOverview{}, err
	}

	// Stop old follower SyncClient if running, and start LAN hub on the newly promoted Main!
	s.mu.Lock()
	oldClient := s.clients[sessionID]
	delete(s.clients, sessionID)
	s.mu.Unlock()
	if oldClient != nil {
		oldClient.Stop()
	}
	if listenAddr != "" {
		return s.StartLANHub(sessionID, listenAddr, enableMDNS, displayFunc)
	}
	return s.SyncOverview(sessionID)
}

// AddCourt creates an additional physical court (e.g. Court B, Court C) on Head Table.
func (s *Service) AddCourt(sessionID, requestID, name, operator string) (SyncOverview, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return SyncOverview{}, validationError("enter a court name")
	}
	_, err := s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can add courts")
		}
		courtID := stable(sessionID, "court", requestID, strings.ToLower(name))
		return l.writeBatch([]store.WriteRequest{{
			ID: requestID,
			Draft: store.EventDraft{
				Type:     core.CourtDefined,
				Payload:  core.Court{ID: courtID, Name: name, DeviceID: l.device},
				Operator: operator,
			},
		}})
	})
	if err != nil {
		return SyncOverview{}, err
	}
	return s.SyncOverview(sessionID)
}

// ReassignCourt hands ownership of courtID from its current device to newDevice,
// recording ExpectedAssignment and contiguous ThroughSeq to prevent ABA & slow-clock overwrites.
func (s *Service) ReassignCourt(sessionID, requestID, operator string, courtID core.EntityID, newDevice core.DeviceID) (SyncOverview, error) {
	_, err := s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can reassign courts")
		}
		c, ok := st.Courts[courtID]
		if !ok {
			return notFoundError("unknown court", nil)
		}
		if c.DeviceID == newDevice {
			return validationError("this station already owns " + c.Name)
		}
		throughSeq, err := contiguousSeq(l.db, c.DeviceID)
		if err != nil {
			return fmt.Errorf("read court contiguous sequence: %w", err)
		}
		return l.writeBatch([]store.WriteRequest{{
			ID: requestID,
			Draft: store.EventDraft{
				Type: core.CourtDeviceChanged,
				Payload: core.CourtReassignment{
					CourtID:            courtID,
					Previous:           c.DeviceID,
					Device:             newDevice,
					ExpectedAssignment: c.AssignmentEvent,
					ThroughSeq:         throughSeq,
				},
				Operator: operator,
			},
		}})
	})
	if err != nil {
		return SyncOverview{}, err
	}
	return s.SyncOverview(sessionID)
}

// RequestCourtHandoff sends a non-stranding handoff request to Main (with optional cancel).
// The court laptop keeps local scoring active until Main signs CourtDeviceChanged.
func (s *Service) RequestCourtHandoff(sessionID string, courtID core.EntityID, cancelReq bool) (SyncOverview, error) {
	s.mu.Lock()
	client := s.clients[sessionID]
	s.mu.Unlock()
	if client == nil {
		return SyncOverview{}, conflictError("this laptop is not connected to Head Table over LAN — use USB sync or ask Head Table to reassign directly")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// Flush any pending events before signaling handoff readiness; refuse if unreachable!
	if !cancelReq {
		if _, err := client.ExchangeOnce(ctx); err != nil {
			return SyncOverview{}, fmt.Errorf("could not flush final court scores to Head Table before handoff: %w", err)
		}
	}
	if err := client.RequestHandoff(ctx, courtID, cancelReq); err != nil {
		return SyncOverview{}, err
	}
	return s.SyncOverview(sessionID)
}

// RevokeStation revokes an enrolled station with ThroughSeq cutoff.
func (s *Service) RevokeStation(sessionID, requestID, operator string, target core.DeviceID) (SyncOverview, error) {
	_, err := s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can revoke stations")
		}
		enr, ok := st.Devices[target]
		if !ok {
			return notFoundError("station not found", nil)
		}
		throughSeq, err := contiguousSeq(l.db, target)
		if err != nil {
			return fmt.Errorf("read station contiguous sequence: %w", err)
		}
		return l.writeBatch([]store.WriteRequest{{
			ID: requestID,
			Draft: store.EventDraft{
				Type: core.DeviceEnrolled,
				Payload: core.DeviceEnrollmentPayload{
					DeviceID:         target,
					ExpectedRevision: enr.Revision,
					Revoked:          true,
					ThroughSeq:       throughSeq,
				},
				Operator: operator,
			},
		}})
	})
	if err != nil {
		return SyncOverview{}, err
	}
	return s.SyncOverview(sessionID)
}

// AdoptResult lets Main explicitly adopt a stranded inbox result or external bout result.
// When supersedes is provided and valid, it supersedes the active official result on that match.
func (s *Service) AdoptResult(sessionID, requestID, operator string, adoption core.ResultAdoption, supersedes ...core.EventID) (View, error) {
	isSuperseding := len(supersedes) > 0 && supersedes[0].Valid()
	v, err := s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can adopt results")
		}
		op, attr, err := resolveOperator(st, operator, true, isSuperseding)
		if err != nil {
			return err
		}
		draft := store.EventDraft{
			Type:        core.ResultAdopted,
			Payload:     adoption,
			Operator:    op,
			Attribution: attr,
		}
		if isSuperseding {
			sup := supersedes[0]
			draft.Supersedes = &sup
		}
		// Run inbox-backed eligibility + exact proposal revalidation atomically inside
		// the store's write lock and SQLite transaction so concurrent LAN imports cannot
		// interleave between validation and commit.
		check := func(log *core.Log, curSt core.TournamentState) error {
			if curSt.Authority.Main != l.device {
				return conflictError("only the active Head Table can adopt results")
			}
			if !adoption.SourceEventID.Valid() {
				return nil
			}
			allEvs := log.Ordered()
			var srcEv core.Event
			foundSrc := false
			var matchEvs []core.Event
			for _, ev := range allEvs {
				if ev.ID == adoption.SourceEventID {
					srcEv = ev
					foundSrc = true
				}
				if slices.Contains(core.MatchIDsForEvent(ev), adoption.MatchID) {
					matchEvs = append(matchEvs, ev)
				}
			}
			if !foundSrc {
				return nil
			}
			inInbox := false
			for _, item := range curSt.ReviewInbox {
				if item.EventID == adoption.SourceEventID {
					inInbox = true
					break
				}
			}
			if !inInbox {
				return nil
			}
			prev := core.ReconstructStrandedResult(curSt, matchEvs, srcEv)
			if prev.SupersededBySource {
				return conflictError("this station later updated or erased that report — refresh Review Inbox before adopting")
			}
			if !prev.CanAdopt || prev.Adoption == nil {
				msg := prev.Warning
				if msg == "" {
					msg = "stranded report is no longer eligible for automatic adoption"
				}
				return conflictError(msg)
			}
			if !core.SameAdoptionProposal(adoption, *prev.Adoption) {
				return conflictError("stranded result proposal changed while you were reviewing it — refresh Review Inbox and re-check against paper")
			}
			return nil
		}
		return l.writeBatchChecked([]store.WriteRequest{{
			ID:    requestID,
			Draft: draft,
		}}, check)
	})
	if err == nil {
		s.autoBackupBestEffort(sessionID)
	}
	return v, err
}

func buildReviewInboxDetails(log *core.Log, st core.TournamentState, board Board, labels map[core.EntityID]string) []ReviewInboxDetail {
	events := log.Ordered()
	evByID := make(map[core.EventID]core.Event, len(events))
	eventsByMatch := make(map[core.EntityID][]core.Event)
	for _, ev := range events {
		evByID[ev.ID] = ev
		for _, mid := range core.MatchIDsForEvent(ev) {
			eventsByMatch[mid] = append(eventsByMatch[mid], ev)
		}
	}
	queueByID := make(map[core.EntityID]QueueRow, len(board.Queue))
	for _, q := range board.Queue {
		queueByID[q.ID] = q
	}
	kikenCauseLabel := func(c core.KikenCause) string {
		switch c {
		case core.KikenOpponentFoul:
			return "opponent foul"
		case core.KikenSelf:
			return "self / injury"
		case core.KikenUnclear:
			return "unclear cause"
		default:
			return string(c)
		}
	}
	formatDerived := func(redID, whiteID core.EntityID, res core.MatchResult, out core.RecordedOutcome, sc core.BoutScore, unreported bool) string {
		winner := "Draw"
		if res.Winner == redID && labels[redID] != "" {
			winner = labels[redID] + " wins"
		} else if res.Winner == whiteID && labels[whiteID] != "" {
			winner = labels[whiteID] + " wins"
		} else if out.Kind == core.OutcomeHikiwake {
			winner = "Draw (hikiwake)"
		}
		switch out.Kind {
		case core.OutcomeFusen:
			affected := labels[out.Affected]
			if affected != "" {
				return fmt.Sprintf("%s (%d–%d, Fusen · %s absent)", winner, res.RedIppon, res.WhiteIppon, affected)
			}
			return fmt.Sprintf("%s (%d–%d, Fusen)", winner, res.RedIppon, res.WhiteIppon)
		case core.OutcomeKiken:
			detail := "Kiken"
			if out.Cause != "" {
				detail += ", " + kikenCauseLabel(out.Cause)
			}
			if affected := labels[out.Affected]; affected != "" {
				detail += " · " + affected
			}
			if unreported {
				return fmt.Sprintf("%s (%s)", winner, detail)
			}
			r, w := sc.Totals()
			if res.RedIppon != r || res.WhiteIppon != w {
				return fmt.Sprintf("%s (awarded %d–%d, earned %d–%d · %s)", winner, res.RedIppon, res.WhiteIppon, r, w, detail)
			}
			return fmt.Sprintf("%s (%d–%d · %s)", winner, res.RedIppon, res.WhiteIppon, detail)
		case core.OutcomeHantei:
			if unreported {
				return winner + " (Hantei)"
			}
			r, w := sc.Totals()
			return fmt.Sprintf("%s (%d–%d, Hantei)", winner, r, w)
		default:
			if unreported {
				return winner + " (winner only)"
			}
			r, w := sc.Totals()
			return fmt.Sprintf("%s (%d–%d)", winner, r, w)
		}
	}
	formatMarks := func(redID, whiteID core.EntityID, marks []core.ScoreMark) string {
		if len(marks) == 0 {
			return ""
		}
		parts := make([]string, 0, len(marks))
		for _, mk := range marks {
			if mk.Kind == core.EnchoStarted {
				parts = append(parts, "Encho")
				continue
			}
			side := "Red"
			if mk.CompetitorID == whiteID {
				side = "White"
			}
			label := side
			if mk.Kind == core.HansokuGiven {
				label += " △"
			} else if mk.Target != "" {
				label += " " + mk.Target
			}
			if mk.Torikeshi {
				label += " (torikeshi)"
			}
			parts = append(parts, label)
		}
		return strings.Join(parts, " · ")
	}

	out := make([]ReviewInboxDetail, 0, len(st.ReviewInbox))
	for _, item := range st.ReviewInbox {
		det := ReviewInboxDetail{
			InboxItem:  item,
			EventIDStr: item.EventID.String(),
			EventType:  string(item.Type),
		}
		if enr, ok := st.Devices[item.Device]; ok && enr.Name != "" {
			det.StationName = enr.Name
		} else {
			det.StationName = string(item.Device)
		}
		if q, ok := queueByID[item.MatchID]; ok {
			det.MatchCode = q.MatchCode
			det.Group = q.Group
			det.Red = q.Red
			det.White = q.White
		}
		m, hasMatch := st.Matches[item.MatchID]
		if hasMatch {
			if det.MatchCode == "" {
				det.MatchCode = m.MatchCode
			}
			if det.Red == "" {
				det.Red = labels[m.RedID]
			}
			if det.White == "" {
				det.White = labels[m.WhiteID]
			}
			if m.Result != nil && m.Outcome != nil {
				det.CurrentResultID = m.ResultEvent.String()
				det.CurrentStatus = "Official result: " + formatDerived(m.RedID, m.WhiteID, *m.Result, *m.Outcome, m.Score, m.Result.ScoreUnreported)
			} else if m.Started {
				r, w := m.LiveScore.Totals()
				det.CurrentInProgress = true
				det.CurrentStatus = fmt.Sprintf("Currently in progress (%d–%d)", r, w)
			} else {
				det.CurrentStatus = "No official result yet"
			}
		} else if item.MatchID.Valid() {
			det.CurrentStatus = "No official result yet"
		}

		// Check if already adopted.
		dedupKey := "|" + item.EventID.String()
		if st.AdoptedSources != nil && st.AdoptedSources[dedupKey].Valid() {
			det.AlreadyAdopted = true
		}

		ev, hasEv := evByID[item.EventID]
		if !hasEv {
			out = append(out, det)
			continue
		}
		det.StrandedOperator = strings.TrimSpace(ev.Operator)

		isRes := ev.Type == core.MatchEnded || ev.Type == core.HanteiDecided || ev.Type == core.Fusen || ev.Type == core.Kiken || ev.Type == core.ResultCorrected
		if !isRes || !item.MatchID.Valid() {
			out = append(out, det)
			continue
		}

		preview := core.ReconstructStrandedResult(st, eventsByMatch[item.MatchID], ev)
		if preview.Warning != "" {
			det.SupersededWarning = preview.Warning
		}
		if preview.CanAdopt && preview.Adoption != nil {
			det.StrandedSummary = formatDerived(preview.RedID, preview.WhiteID, preview.Result, preview.Outcome, preview.Score, preview.ScoreUnreported)
			if len(preview.Scorecard) > 0 {
				det.StrandedMarks = formatMarks(preview.RedID, preview.WhiteID, preview.Scorecard)
			}
			det.CanAdopt = true
			det.ProposedAdoption = preview.Adoption
		}
		out = append(out, det)
	}
	return out
}

// AttachWhiteboard imports completed bouts and their competitors from an isolated
// local Whiteboard/practice session into targetSessionID under divisionName using
// signed CompetitorRegistered, MatchDefined, and ResultAdopted events with durable
// (SourceTournamentID, SourceEventID) deduplication so re-importing never duplicates.
func (s *Service) AttachWhiteboard(targetSessionID, sourceSessionID, requestID, operator, divisionName string) (AttachWhiteboardReport, error) {
	if targetSessionID == sourceSessionID {
		return AttachWhiteboardReport{}, validationError("choose a different Whiteboard session to attach")
	}
	divisionName = strings.TrimSpace(divisionName)
	if divisionName == "" {
		divisionName = "Imported fallback"
	}

	// Read completed bouts & competitors from source Whiteboard session first.
	srcView, err := s.Get(sourceSessionID)
	if err != nil {
		return AttachWhiteboardReport{}, err
	}
	if len(srcView.History) == 0 {
		return AttachWhiteboardReport{}, validationError("that Whiteboard session has no completed bouts to attach")
	}

	s.mu.Lock()
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return AttachWhiteboardReport{}, err
	}
	srcLocal, err := s.openLocked(rtx, sourceSessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	s.mu.Unlock()
	if err != nil {
		return AttachWhiteboardReport{}, err
	}
	srcState, err := srcLocal.state()
	if err != nil {
		return AttachWhiteboardReport{}, err
	}

	var report AttachWhiteboardReport
	report.DivisionName = divisionName

	_, err = s.change(targetSessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can attach a Whiteboard session")
		}
		courtID := l.courtID(st)
		var writes []store.WriteRequest

		// Find or create the target division + FreeMatches stage for imported bouts.
		divID := stable(targetSessionID, "whiteboard-div", strings.ToLower(divisionName))
		stageID := stable(targetSessionID, "whiteboard-stage", strings.ToLower(divisionName))
		for id, d := range st.Divisions {
			if strings.EqualFold(d.Name, divisionName) {
				divID = id
				break
			}
		}
		if _, exists := st.Divisions[divID]; !exists {
			writes = append(writes, store.WriteRequest{
				ID: requestID + "/div",
				Draft: store.EventDraft{
					Type:     core.DivisionDefined,
					Payload:  core.Division{ID: divID, CourtID: courtID, Name: divisionName},
					Operator: operator,
				},
			})
		}
		var existingStage core.EntityID
		for id, stage := range st.Stages {
			if stage.DivisionID == divID && stage.Kind == core.FreeMatches {
				existingStage = id
				break
			}
		}
		if existingStage != "" {
			stageID = existingStage
		} else {
			writes = append(writes, store.WriteRequest{
				ID: requestID + "/stage",
				Draft: store.EventDraft{
					Type:     core.StageDefined,
					Payload:  core.Stage{ID: stageID, DivisionID: divID, Kind: core.FreeMatches, Name: "Attached bouts"},
					Operator: operator,
				},
			})
		}

		// Map source competitors deterministically (sorted by EntityID).
		// If a name is ambiguous (appears more than once in target or source),
		// create a distinct imported competitor instead of guessing!
		nameCounts := map[string]int{}
		existingByName := map[string]core.EntityID{}
		for _, id := range slices.Sorted(maps.Keys(st.Competitors)) {
			key := strings.ToLower(strings.TrimSpace(st.Competitors[id].Name.Full))
			nameCounts[key]++
			existingByName[key] = id
		}
		srcNameCounts := map[string]int{}
		for _, id := range slices.Sorted(maps.Keys(srcState.Competitors)) {
			key := strings.ToLower(strings.TrimSpace(srcState.Competitors[id].Name.Full))
			srcNameCounts[key]++
		}
		ensureComp := func(srcCompID core.EntityID) core.EntityID {
			sc, ok := srcState.Competitors[srcCompID]
			if !ok {
				return ""
			}
			key := strings.ToLower(strings.TrimSpace(sc.Name.Full))
			if nameCounts[key] == 1 && srcNameCounts[key] == 1 {
				if id, found := existingByName[key]; found {
					return id
				}
			}
			newID := stable(targetSessionID, "wb-comp", sourceSessionID, string(srcCompID))
			if _, exists := st.Competitors[newID]; !exists {
				writes = append(writes, store.WriteRequest{
					ID: requestID + "/comp/" + string(srcCompID),
					Draft: store.EventDraft{
						Type: core.CompetitorRegistered,
						Payload: core.Competitor{
							ID:            newID,
							Name:          sc.Name,
							DivisionGroup: divisionName,
						},
						Operator: operator,
					},
				})
				report.AddedPlayers++
			}
			return newID
		}

		for _, b := range srcView.History {
			m := b.Match
			if m.Result == nil || m.Outcome == nil || !m.ResultEvent.Valid() {
				continue
			}
			dedupKey := string(srcState.Tournament.ID) + "|" + m.ResultEvent.String()
			if _, dup := st.AdoptedSources[dedupKey]; dup {
				report.SkippedExisting++
				continue
			}
			redTarget := ensureComp(m.RedID)
			whiteTarget := ensureComp(m.WhiteID)
			if redTarget == "" || whiteTarget == "" || redTarget == whiteTarget {
				continue
			}
			targetMatchID := stable(targetSessionID, "wb-match", sourceSessionID, string(m.ID))
			if _, exists := st.Matches[targetMatchID]; !exists {
				writes = append(writes, store.WriteRequest{
					ID: requestID + "/match/" + string(m.ID),
					Draft: store.EventDraft{
						Type: core.MatchDefined,
						Payload: core.MatchDefinition{
							ID:      targetMatchID,
							StageID: stageID,
							CourtID: courtID,
							RedID:   redTarget,
							WhiteID: whiteTarget,
						},
						Operator: operator,
					},
				})
			}

			mappedOutcome := *m.Outcome
			if mappedOutcome.Winner == m.RedID {
				mappedOutcome.Winner = redTarget
			} else if mappedOutcome.Winner == m.WhiteID {
				mappedOutcome.Winner = whiteTarget
			}
			if mappedOutcome.Affected == m.RedID {
				mappedOutcome.Affected = redTarget
			} else if mappedOutcome.Affected == m.WhiteID {
				mappedOutcome.Affected = whiteTarget
			}
			scoreCopy := m.Score
			adoption := core.ResultAdoption{
				MatchID:            targetMatchID,
				SourceTournamentID: srcState.Tournament.ID,
				SourceEventID:      m.ResultEvent,
				SourceMatchID:      m.ID,
				Outcome:            mappedOutcome,
				Score:              &scoreCopy,
				Note:               fmt.Sprintf("Attached from Whiteboard %q", srcState.Tournament.Name),
			}
			if m.Result != nil && m.Result.ScoreUnreported {
				adoption.Score = nil
				adoption.ScoreUnreported = true
			}
			existingTarget, hasTarget := st.Matches[targetMatchID]
			var supersedes *core.EventID
			op := strings.TrimSpace(operator)
			if hasTarget && existingTarget.Result != nil && existingTarget.ResultEvent.Valid() {
				// Target bout was already attached from an earlier Whiteboard result revision;
				// supersede via ResultAdopted so s.AdoptedSources durably deduplicates the updated source!
				prevEvt := existingTarget.ResultEvent
				supersedes = &prevEvt
				adoption.Note = fmt.Sprintf("Updated from Whiteboard %q (%s)", srcState.Tournament.Name, m.ResultEvent)
				if op == "" {
					op = "HT"
				}
			}
			writes = append(writes, store.WriteRequest{
				ID: requestID + "/adopt/" + string(m.ID) + "/" + m.ResultEvent.String(),
				Draft: store.EventDraft{
					Type:       core.ResultAdopted,
					Payload:    adoption,
					Supersedes: supersedes,
					Operator:   op,
				},
			})
			report.AdoptedBouts++
		}
		if len(writes) == 0 {
			return nil
		}
		return l.writeBatch(writes)
	})
	return report, err
}

// RemoveSession cleanly closes and deletes a verified tournament's SQLite file,
// sidecar WAL/SHM files, and catalog row from this laptop. Strict canonical
// UUID validation, catalog existence verification, and os.OpenRoot containment
// prevent removing the catalog ("sessions.sqlite") or any unrelated files.
func (s *Service) RemoveSession(sessionID string) error {
	if !core.EntityID(sessionID).Valid() {
		return validationError("invalid session ID")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("session service is closed")
	}
	if _, isRemote := s.remoteDisplays[sessionID]; isRemote {
		delete(s.remoteDisplays, sessionID)
		s.mu.Unlock()
		return nil
	}
	var exists int
	if err := s.catalog.QueryRow("SELECT COUNT(1) FROM sessions WHERE id=?", sessionID).Scan(&exists); err != nil {
		s.mu.Unlock()
		return err
	}
	if exists == 0 {
		s.mu.Unlock()
		return notFoundError("session not found", nil)
	}
	if s.removing[sessionID] {
		s.mu.Unlock()
		return conflictError("session removal is already in progress")
	}
	s.removing[sessionID] = true
	clearRemoving := func() {
		s.mu.Lock()
		delete(s.removing, sessionID)
		s.mu.Unlock()
	}
	for {
		hub := s.hubs[sessionID]
		delete(s.hubs, sessionID)
		client := s.clients[sessionID]
		delete(s.clients, sessionID)
		loraRT := s.loras[sessionID]
		delete(s.loras, sessionID)
		if hub == nil && client == nil && loraRT == nil {
			break
		}
		s.mu.Unlock()
		if client != nil {
			client.Stop()
		}
		if hub != nil {
			_ = hub.Stop()
		}
		if loraRT != nil {
			_ = loraRT.Stop()
		}
		s.mu.Lock()
		if s.closed {
			delete(s.removing, sessionID)
			s.mu.Unlock()
			return errors.New("session service is closed")
		}
	}
	l := s.logs[sessionID]
	delete(s.logs, sessionID)
	if idx := slices.Index(s.lru, sessionID); idx >= 0 {
		s.lru = slices.Delete(s.lru, idx, idx+1)
	}
	s.mu.Unlock()

	if l != nil {
		if err := l.db.Close(); err != nil {
			clearRemoving()
			return fmt.Errorf("close session database before removal: %w", err)
		}
	}

	s.mu.Lock()
	defer func() {
		delete(s.removing, sessionID)
		s.mu.Unlock()
	}()
	if s.closed {
		return errors.New("session service is closed")
	}
	tx, err := s.catalog.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("DELETE FROM summaries WHERE id=?", sessionID); err != nil {
		return err
	}
	res, err := tx.Exec("DELETE FROM sessions WHERE id=?", sessionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFoundError("session not found", nil)
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return fmt.Errorf("open data directory for removal: %w", err)
	}
	defer func() { _ = root.Close() }()
	var rmErr error
	for _, name := range []string{sessionID + ".sqlite", sessionID + ".sqlite-wal", sessionID + ".sqlite-shm"} {
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			rmErr = errors.Join(rmErr, err)
		}
	}
	return rmErr
}
