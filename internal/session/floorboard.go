package session

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

// CourtFloorActive describes the active bout on a court for the Floor Board.
type CourtFloorActive struct {
	ID                   core.EntityID `json:"id"`
	MatchCode            string        `json:"matchCode,omitempty"`
	Group                string        `json:"group"`
	Label                string        `json:"label"`
	Red                  string        `json:"red"`
	White                string        `json:"white"`
	RedPoints            int           `json:"redPoints"`
	WhitePoints          int           `json:"whitePoints"`
	Encho                int           `json:"encho"`
	InterruptedTakeover  bool          `json:"interruptedTakeover,omitempty"`
	InterruptedFromCourt string        `json:"interruptedFromCourt,omitempty"`
}

// CourtFloorNext describes the immediate next-up pairing on a court.
type CourtFloorNext struct {
	ID        core.EntityID `json:"id"`
	MatchCode string        `json:"matchCode,omitempty"`
	Group     string        `json:"group"`
	Label     string        `json:"label"`
	Red       string        `json:"red"`
	White     string        `json:"white"`
}

// CourtFloorStatus summarizes one physical court for the Head-Table Floor Board.
type CourtFloorStatus struct {
	CourtID               core.EntityID     `json:"courtID"`
	Name                  string            `json:"name"`
	DeviceID              core.DeviceID     `json:"deviceID"`
	StationName           string            `json:"stationName"`
	OnlineStatus          string            `json:"onlineStatus"` // "local", "online", "delayed", "offline"
	LastSeenAt            int64             `json:"lastSeenAt,omitempty"`
	ActiveDivision        string            `json:"activeDivision,omitempty"`
	ActiveBout            *CourtFloorActive `json:"activeBout,omitempty"`
	NextBout              *CourtFloorNext   `json:"nextBout,omitempty"`
	RemainingCount        int               `json:"remainingCount"`
	MovableCount          int               `json:"movableCount"`
	CompletedCount        int               `json:"completedCount"`
	EstimatedMinutesLeft  int               `json:"estimatedMinutesLeft"`
	EstimatedFinishTimeMs int64             `json:"estimatedFinishTimeMs,omitempty"`
	RecentMoves           []MoveNoticeView  `json:"recentMoves,omitempty"`
}

// PendingTransferView describes an open match-transfer request waiting for court ack.
type PendingTransferView struct {
	TransferID         core.EntityID   `json:"transferID"`
	FromCourtID        core.EntityID   `json:"fromCourtID"`
	FromCourtName      string          `json:"fromCourtName"`
	ToCourtID          core.EntityID   `json:"toCourtID"`
	ToCourtName        string          `json:"toCourtName"`
	MatchIDs           []core.EntityID `json:"matchIDs"`
	MatchCodes         []string        `json:"matchCodes"`
	Operator           string          `json:"operator,omitempty"`
	InstructedBy       string          `json:"instructedBy,omitempty"`
	Note               string          `json:"note,omitempty"`
	AnyStartedOrCalled bool            `json:"anyStartedOrCalled,omitempty"`
	CreatedAtMs        int64           `json:"createdAtMs,omitempty"`
}

// SpiritAwardView describes one division's optional Spirit (Kantosho) award.
type SpiritAwardView struct {
	DivisionID     core.EntityID `json:"divisionID"`
	CompetitorID   core.EntityID `json:"competitorID"`
	CompetitorName string        `json:"competitorName"`
	SelectedBy     string        `json:"selectedBy,omitempty"`
	Note           string        `json:"note,omitempty"`
}

// DivisionAwardSummary consolidates confirmed & pending placings for one division.
type DivisionAwardSummary struct {
	DivisionID   core.EntityID    `json:"divisionID"`
	Group        string           `json:"group"`
	Format       string           `json:"format"`
	Status       string           `json:"status"` // "confirmed", "in_progress", "needs_review"
	First        string           `json:"first,omitempty"`
	Second       string           `json:"second,omitempty"`
	Third        []string         `json:"third,omitempty"`
	PendingNotes []string         `json:"pendingNotes,omitempty"`
	SpiritAward  *SpiritAwardView `json:"spiritAward,omitempty"`
}

// PaperCheckRow represents one completed bout on the Fast Paper Check grid.
type PaperCheckRow struct {
	MatchID         core.EntityID `json:"matchID"`
	MatchCode       string        `json:"matchCode,omitempty"`
	ResultRevision  string        `json:"resultRevision,omitempty"`
	Label           string        `json:"label"`
	CourtName       string        `json:"courtName"`
	Red             string        `json:"red"`
	White           string        `json:"white"`
	Summary         string        `json:"summary"`
	ScoreKnown      bool          `json:"scoreKnown"`
	PaperVerified   bool          `json:"paperVerified"`
	PaperVerifiedBy string        `json:"paperVerifiedBy,omitempty"`
	PaperNote       string        `json:"paperNote,omitempty"`
	NeedsReview     bool          `json:"needsReview,omitempty"`
}

// PaperCheckDivision groups completed bouts by division for fast code lookup.
type PaperCheckDivision struct {
	Group        string          `json:"group"`
	CheckedCount int             `json:"checkedCount"`
	TotalCount   int             `json:"totalCount"`
	Rows         []PaperCheckRow `json:"rows"`
}

// AnnouncementView describes one active public notice.
type AnnouncementView struct {
	ID              core.EntityID `json:"id"`
	Text            string        `json:"text"`
	TargetCourtID   core.EntityID `json:"targetCourtID,omitempty"`
	TargetCourtName string        `json:"targetCourtName,omitempty"`
	UpdatedAtMs     int64         `json:"updatedAtMs,omitempty"`
}

// FloorFlagsSummary aggregates every actionable exception for the Head Table.
type FloorFlagsSummary struct {
	ReviewInbox          []core.InboxItem   `json:"reviewInbox,omitempty"`
	Forks                []store.ForkRecord `json:"forks,omitempty"`
	EmptyPlaces          []emptyPlaceView   `json:"emptyPlaces,omitempty"`
	UncheckedPaperCount  int                `json:"uncheckedPaperCount"`
	WinnerOnlyCount      int                `json:"winnerOnlyCount"`
	PendingPlayoffsCount int                `json:"pendingPlayoffsCount"`
	OutOfRulesCodes      []string           `json:"outOfRulesCodes,omitempty"`
}

// DeclinedMatchView describes one match that stayed on its source court during a move.
type DeclinedMatchView struct {
	MatchID   core.EntityID `json:"matchID"`
	MatchCode string        `json:"matchCode"`
	Reason    string        `json:"reason"`
}

// TransferOutcomeView summarizes a recently completed or partially declined court move.
type TransferOutcomeView struct {
	TransferID     core.EntityID       `json:"transferID"`
	FromCourtID    core.EntityID       `json:"fromCourtID"`
	FromCourtName  string              `json:"fromCourtName"`
	ToCourtID      core.EntityID       `json:"toCourtID"`
	ToCourtName    string              `json:"toCourtName"`
	ResolutionKind string              `json:"resolutionKind"` // "acked", "partial", "declined", "forced"
	MovedCodes     []string            `json:"movedCodes,omitempty"`
	Declined       []DeclinedMatchView `json:"declined,omitempty"`
	TimestampMs    int64               `json:"timestampMs,omitempty"`
}

// FloorBoardView is the complete Phase 5 Head-Table Oversight projection.
type FloorBoardView struct {
	SessionID              string                 `json:"sessionID"`
	SessionName            string                 `json:"sessionName"`
	IsMain                 bool                   `json:"isMain"`
	SelfDeviceID           core.DeviceID          `json:"selfDeviceID"`
	Revision               int64                  `json:"revision"`
	ServerTimeMs           int64                  `json:"serverTimeMs"`
	Courts                 []CourtFloorStatus     `json:"courts"`
	PendingTransfers       []PendingTransferView  `json:"pendingTransfers,omitempty"`
	RecentTransferOutcomes []TransferOutcomeView  `json:"recentTransferOutcomes,omitempty"`
	RecentMoves            []MoveNoticeView       `json:"recentMoves,omitempty"`
	Flags                  FloorFlagsSummary      `json:"flags"`
	Awards                 []DivisionAwardSummary `json:"awards"`
	PaperGrid              []PaperCheckDivision   `json:"paperGrid"`
	Announcements          []AnnouncementView     `json:"announcements,omitempty"`
}

// CourtFreshnessSnapshot reports per-court liveness from the hub's perspective
// so public displays can suppress reporting calls on stale remote courts.
type CourtFreshnessSnapshot struct {
	Status     string // "local", "online", "delayed", "stale"
	LastSeenAt int64
}

// CourtFreshness returns per-court freshness status for sessionID.
func (s *Service) CourtFreshness(sessionID string) map[core.EntityID]CourtFreshnessSnapshot {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return nil
	}
	l, err := s.openLocked(rtx, sessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	if err != nil {
		s.mu.Unlock()
		return nil
	}
	hub := s.hubs[sessionID]
	client := s.ensureRestoredClient(sessionID, l)
	s.mu.Unlock()

	st, err := l.state()
	if err != nil {
		return nil
	}
	var seenMap map[core.DeviceID]shsync.StationSeen
	if hub != nil {
		seenMap = hub.StationsSeen()
	}
	var clientLastSync int64
	if client != nil {
		if stCli := client.Status(); stCli.LastSyncedAt > 0 {
			clientLastSync = stCli.LastSyncedAt
		}
	}
	var loraPeerSeen map[core.DeviceID]int64
	if loraSt := s.LoRaStatus(sessionID); loraSt != nil && loraSt.Running {
		loraPeerSeen = loraSt.PeerLastSeen
	}
	nowMs := time.Now().UnixMilli()
	out := make(map[core.EntityID]CourtFreshnessSnapshot, len(st.Courts))
	for cid, c := range st.Courts {
		if c.DeviceID == l.device {
			out[cid] = CourtFreshnessSnapshot{Status: "local", LastSeenAt: nowMs}
			continue
		}
		var lastAt int64
		if seen, ok := seenMap[c.DeviceID]; ok && seen.LastExchangeAt > 0 {
			lastAt = seen.LastExchangeAt
		} else if hub == nil && clientLastSync > 0 && c.DeviceID == st.Authority.Main {
			lastAt = clientLastSync
		}
		if ts, ok := loraPeerSeen[c.DeviceID]; ok && ts > lastAt {
			if forked, ferr := l.db.IsDeviceForked(c.DeviceID); ferr == nil && !forked {
				lastAt = ts
			}
		}
		if lastAt > 0 {
			ageMs := nowMs - lastAt
			switch {
			case ageMs <= 20_000:
				out[cid] = CourtFreshnessSnapshot{Status: "online", LastSeenAt: lastAt}
			case ageMs <= 60_000:
				out[cid] = CourtFreshnessSnapshot{Status: "delayed", LastSeenAt: lastAt}
			default:
				out[cid] = CourtFreshnessSnapshot{Status: "stale", LastSeenAt: lastAt}
			}
			continue
		}
		out[cid] = CourtFreshnessSnapshot{Status: "stale", LastSeenAt: 0}
	}
	return out
}

// FloorBoard builds the Phase 5 Head-Table Oversight Dashboard projection.
func (s *Service) FloorBoard(sessionID string) (FloorBoardView, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return FloorBoardView{}, errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return FloorBoardView{}, err
	}
	l, err := s.openLocked(rtx, sessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	if err != nil {
		s.mu.Unlock()
		return FloorBoardView{}, err
	}
	hub := s.hubs[sessionID]
	client := s.ensureRestoredClient(sessionID, l)
	s.mu.Unlock()

	st, err := l.state()
	if err != nil {
		return FloorBoardView{}, err
	}
	rev, _ := l.db.Revision()
	forks, _ := l.db.Forks()
	board, labels := boardAndLabelsFor(st)
	var seenMap map[core.DeviceID]shsync.StationSeen
	if hub != nil {
		seenMap = hub.StationsSeen()
	}
	var clientLastSync int64
	if client != nil {
		if stCli := client.Status(); stCli.LastSyncedAt > 0 {
			clientLastSync = stCli.LastSyncedAt
		}
	}
	nowMs := time.Now().UnixMilli()

	// Build map of queue rows by match ID & court.
	queueByID := make(map[core.EntityID]QueueRow, len(board.Queue))
	divMinutesByName := make(map[string]int, len(board.Divisions))
	divIDByName := make(map[string]core.EntityID, len(board.Divisions))
	for _, d := range board.Divisions {
		mins := d.Minutes
		if mins <= 0 {
			mins = board.Timing.Minutes
		}
		if mins <= 0 {
			mins = 3
		}
		divMinutesByName[d.Group] = mins
		divIDByName[d.Group] = d.ID
	}
	for _, q := range board.Queue {
		queueByID[q.ID] = q
	}

	// Estimate average actual completed bout duration (wall clock from start to first result)
	// clamped to [1..12] minutes to avoid outliers from breaks/pauses skewing estimates.
	var actualDurSum float64
	var actualDurCount int
	for _, m := range st.Matches {
		if m.Result == nil || !m.StartEvent.Valid() || !m.FirstResultEvent.Valid() {
			continue
		}
		durMs := m.FirstResultHLC.Wall - m.StartHLC.Wall
		if durMs >= 30_000 && durMs <= 12*60_000 {
			actualDurSum += float64(durMs) / 60_000.0
			actualDurCount++
		}
	}
	changeMin := board.Timing.Change
	if changeMin <= 0 {
		changeMin = 1
	}

	// Convert recent move notices (most recent first, capped to 24).
	allMoves := make([]MoveNoticeView, 0, len(st.MoveNotices))
	for i := len(st.MoveNotices) - 1; i >= 0 && len(allMoves) < 24; i-- {
		mn := st.MoveNotices[i]
		code := mn.MatchCode
		if code == "" {
			code = queueByID[mn.MatchID].MatchCode
		}
		allMoves = append(allMoves, MoveNoticeView{
			EventID:       mn.EventID.String(),
			MatchID:       mn.MatchID,
			MatchCode:     code,
			FromCourtID:   mn.FromCourtID,
			FromCourtName: st.Courts[mn.FromCourtID].Name,
			ToCourtID:     mn.ToCourtID,
			ToCourtName:   st.Courts[mn.ToCourtID].Name,
			Operator:      mn.Operator,
			Forced:        mn.Forced,
			Interrupted:   mn.Interrupted,
			TimestampMs:   mn.HLC.Wall,
		})
	}

	var loraPeerSeen map[core.DeviceID]int64
	if loraSt := s.LoRaStatus(sessionID); loraSt != nil && loraSt.Running {
		loraPeerSeen = loraSt.PeerLastSeen
	}

	// Per-court status cards.
	courtIDs := slices.SortedFunc(maps.Keys(st.Courts), func(a, b core.EntityID) int {
		return cmp.Or(cmp.Compare(st.Courts[a].Name, st.Courts[b].Name), cmp.Compare(a, b))
	})
	courts := make([]CourtFloorStatus, 0, len(courtIDs))
	for _, cid := range courtIDs {
		c := st.Courts[cid]
		sName := string(c.DeviceID)
		if enr, ok := st.Devices[c.DeviceID]; ok && enr.Name != "" {
			sName = enr.Name
		}
		onlineStatus := "offline"
		var lastSeen int64
		if c.DeviceID == l.device {
			onlineStatus = "local"
			lastSeen = nowMs
		} else {
			if seen, ok := seenMap[c.DeviceID]; ok && seen.LastExchangeAt > 0 {
				lastSeen = seen.LastExchangeAt
			} else if hub == nil && clientLastSync > 0 && c.DeviceID == st.Authority.Main {
				lastSeen = clientLastSync
			}
			if ts, ok := loraPeerSeen[c.DeviceID]; ok && ts > lastSeen {
				if forked, ferr := l.db.IsDeviceForked(c.DeviceID); ferr == nil && !forked {
					lastSeen = ts
				}
			}
			if lastSeen > 0 {
				ageMs := nowMs - lastSeen
				switch {
				case ageMs <= 20_000:
					onlineStatus = "online"
				case ageMs <= 60_000:
					onlineStatus = "delayed"
				default:
					onlineStatus = "offline"
				}
			}
		}

		// Find active bout on this court.
		var activeMatch *core.Match
		for _, m := range st.Matches {
			if st.OmittedMatches[m.ID] || m.CourtID != cid || !m.Started || m.Result != nil {
				continue
			}
			mCopy := m
			if activeMatch == nil || core.CompareEventOrder(m.StartHLC, m.StartEvent, activeMatch.StartHLC, activeMatch.StartEvent) > 0 {
				activeMatch = &mCopy
			}
		}
		var activeDTO *CourtFloorActive
		activeDiv := ""
		if activeMatch != nil {
			q := queueByID[activeMatch.ID]
			rPts, wPts := activeMatch.LiveScore.Totals()
			code := activeMatch.MatchCode
			if code == "" {
				code = q.MatchCode
			}
			activeDiv = q.Group
			activeDTO = &CourtFloorActive{
				ID:                   activeMatch.ID,
				MatchCode:            code,
				Group:                q.Group,
				Label:                q.Label,
				Red:                  labels[activeMatch.RedID],
				White:                labels[activeMatch.WhiteID],
				RedPoints:            rPts,
				WhitePoints:          wPts,
				Encho:                activeMatch.LiveScore.Encho,
				InterruptedTakeover:  activeMatch.InterruptedTakeover,
				InterruptedFromCourt: st.Courts[activeMatch.InterruptedFromCourt].Name,
			}
		}

		// Compute remaining, movable, completed, next bout, and estimated finish time.
		remaining := 0
		movable := 0
		completed := 0
		estMinutesFloat := 0.0
		var nextDTO *CourtFloorNext
		for _, q := range board.Queue {
			if q.CourtID != cid {
				continue
			}
			if q.Done {
				completed++
				continue
			}
			remaining++
			if !q.Started && !st.Matches[q.ID].Called && !st.Schedule[q.ID].Called {
				movable++
			}
			boutMin := float64(divMinutesByName[q.Group])
			if boutMin <= 0 {
				boutMin = float64(max(board.Timing.Minutes, 3))
			}
			if actualDurCount >= 3 {
				avg := actualDurSum / float64(actualDurCount)
				boutMin = (boutMin + avg) / 2.0
			}
			estMinutesFloat += boutMin + float64(changeMin)

			if nextDTO == nil && (activeMatch == nil || q.ID != activeMatch.ID) && q.Ready && !q.Started && !q.Conflict {
				nextDTO = &CourtFloorNext{
					ID:        q.ID,
					MatchCode: q.MatchCode,
					Group:     q.Group,
					Label:     q.Label,
					Red:       q.Red,
					White:     q.White,
				}
				if activeDiv == "" {
					activeDiv = q.Group
				}
			}
		}
		estMins := int(estMinutesFloat + 0.5)
		var estFinishMs int64
		if estMins > 0 {
			estFinishMs = nowMs + int64(estMins)*60_000
		}

		var courtMoves []MoveNoticeView
		for _, mv := range allMoves {
			if mv.FromCourtID == cid || mv.ToCourtID == cid {
				courtMoves = append(courtMoves, mv)
				if len(courtMoves) >= 4 {
					break
				}
			}
		}

		courts = append(courts, CourtFloorStatus{
			CourtID:               cid,
			Name:                  c.Name,
			DeviceID:              c.DeviceID,
			StationName:           sName,
			OnlineStatus:          onlineStatus,
			LastSeenAt:            lastSeen,
			ActiveDivision:        activeDiv,
			ActiveBout:            activeDTO,
			NextBout:              nextDTO,
			RemainingCount:        remaining,
			MovableCount:          movable,
			CompletedCount:        completed,
			EstimatedMinutesLeft:  estMins,
			EstimatedFinishTimeMs: estFinishMs,
			RecentMoves:           courtMoves,
		})
	}

	// Open Pending Transfers & Recent Closed/Declined Transfer Outcomes.
	var pendingTransfers []PendingTransferView
	var recentOutcomes []TransferOutcomeView
	for _, tid := range slices.Sorted(maps.Keys(st.PendingTransfers)) {
		tr := st.PendingTransfers[tid]
		matchCodeFor := func(mid core.EntityID) string {
			if c := queueByID[mid].MatchCode; c != "" {
				return c
			}
			if c := st.Matches[mid].MatchCode; c != "" {
				return c
			}
			if len(mid) >= 8 {
				return string(mid)[:8]
			}
			return string(mid)
		}
		if tr.Closed {
			var moved []string
			var declined []DeclinedMatchView
			for _, mid := range tr.MatchIDs {
				code := matchCodeFor(mid)
				status := tr.MatchStatuses[mid]
				if status == "declined" || tr.DeclineReasons[mid] != "" {
					reason := strings.TrimSpace(tr.DeclineReasons[mid])
					switch reason {
					case "already_started":
						reason = "already started"
					case "already_called":
						reason = "already called"
					case "already_completed":
						reason = "already completed"
					case "court_changed":
						reason = "already moved to another court"
					case "generation_mismatch":
						reason = "court assignment changed"
					case "missing_match":
						reason = "bout no longer pending"
					case "":
						reason = "could not be moved"
					}
					declined = append(declined, DeclinedMatchView{
						MatchID:   mid,
						MatchCode: code,
						Reason:    reason,
					})
				} else if status == "accepted" || status == "acked" || status == "forced" {
					moved = append(moved, code)
				}
			}
			// Anchor the 60-minute visibility window and sort order to resolution time
			// (falling back to request time for legacy logs) so late reconnect declines appear.
			resolvedMs := tr.ResolutionHLC.Wall
			if resolvedMs == 0 {
				resolvedMs = tr.RequestHLC.Wall
			}
			ageMs := nowMs - resolvedMs
			if len(declined) > 0 && (resolvedMs == 0 || ageMs <= 60*60*1000) {
				recentOutcomes = append(recentOutcomes, TransferOutcomeView{
					TransferID:     tr.TransferID,
					FromCourtID:    tr.FromCourtID,
					FromCourtName:  st.Courts[tr.FromCourtID].Name,
					ToCourtID:      tr.ToCourtID,
					ToCourtName:    st.Courts[tr.ToCourtID].Name,
					ResolutionKind: tr.ResolutionKind,
					MovedCodes:     moved,
					Declined:       declined,
					TimestampMs:    resolvedMs,
				})
			}
			continue
		}
		codes := make([]string, 0, len(tr.MatchIDs))
		anyStartedOrCalled := false
		for _, mid := range tr.MatchIDs {
			codes = append(codes, matchCodeFor(mid))
			if m, ok := st.Matches[mid]; ok && (m.Started || m.Called) {
				anyStartedOrCalled = true
			} else if sm, ok := st.Schedule[mid]; ok && sm.Called {
				anyStartedOrCalled = true
			}
		}
		pendingTransfers = append(pendingTransfers, PendingTransferView{
			TransferID:         tr.TransferID,
			FromCourtID:        tr.FromCourtID,
			FromCourtName:      st.Courts[tr.FromCourtID].Name,
			ToCourtID:          tr.ToCourtID,
			ToCourtName:        st.Courts[tr.ToCourtID].Name,
			MatchIDs:           tr.MatchIDs,
			MatchCodes:         codes,
			Operator:           tr.Operator,
			InstructedBy:       tr.InstructedBy,
			Note:               tr.Note,
			AnyStartedOrCalled: anyStartedOrCalled,
			CreatedAtMs:        tr.RequestHLC.Wall,
		})
	}
	slices.SortFunc(recentOutcomes, func(a, b TransferOutcomeView) int {
		return cmp.Or(cmp.Compare(b.TimestampMs, a.TimestampMs), cmp.Compare(a.TransferID, b.TransferID))
	})
	if len(recentOutcomes) > 5 {
		recentOutcomes = recentOutcomes[:5]
	}

	// Paper Check Grid + Flag counters.
	uncheckedPaper := 0
	winnerOnly := 0
	var outOfRulesCodes []string
	paperByGroup := map[string][]PaperCheckRow{}
	groupOrder := []string{}
	seenGroup := map[string]bool{}
	for _, a := range board.Activities {
		if !seenGroup[a.Group] {
			seenGroup[a.Group] = true
			groupOrder = append(groupOrder, a.Group)
		}
	}

	var completedMatches []core.Match
	for id, m := range st.Matches {
		if st.OmittedMatches[id] || m.Result == nil {
			continue
		}
		completedMatches = append(completedMatches, m)
	}
	slices.SortFunc(completedMatches, func(a, b core.Match) int {
		return core.CompareEventOrder(a.FirstResultHLC, a.FirstResultEvent, b.FirstResultHLC, b.FirstResultEvent)
	})
	for _, m := range completedMatches {
		q := queueByID[m.ID]
		grp := q.Group
		if grp == "" {
			grp = "Unscheduled"
		}
		if !seenGroup[grp] {
			seenGroup[grp] = true
			groupOrder = append(groupOrder, grp)
		}
		code := m.MatchCode
		if code == "" {
			code = q.MatchCode
		}
		verified := m.ResultEvent.Valid() && m.PaperVerifiedResult == m.ResultEvent
		if !verified {
			uncheckedPaper++
		}
		scoreKnown := !m.Result.ScoreUnreported || m.Result.Kind == core.OutcomeFusen
		if !scoreKnown {
			winnerOnly++
		}
		needsReview := len(m.Result.Flags) > 0
		if needsReview {
			label := code
			if label == "" {
				label = q.Label
			}
			outOfRulesCodes = append(outOfRulesCodes, label)
		}
		summary := "Draw"
		if m.Result.Winner == m.RedID {
			summary = labels[m.RedID] + " wins"
		} else if m.Result.Winner == m.WhiteID {
			summary = labels[m.WhiteID] + " wins"
		}
		if scoreKnown {
			rPts, wPts := m.Score.Totals()
			if m.Result.Kind == core.OutcomeFusen || m.Result.Kind == core.OutcomeKiken {
				rPts, wPts = m.Result.RedIppon, m.Result.WhiteIppon
			}
			summary += fmt.Sprintf(" (%d–%d)", rPts, wPts)
		}
		paperByGroup[grp] = append(paperByGroup[grp], PaperCheckRow{
			MatchID:         m.ID,
			MatchCode:       code,
			ResultRevision:  m.ResultEvent.String(),
			Label:           q.Label,
			CourtName:       st.Courts[m.CourtID].Name,
			Red:             labels[m.RedID],
			White:           labels[m.WhiteID],
			Summary:         summary,
			ScoreKnown:      scoreKnown,
			PaperVerified:   verified,
			PaperVerifiedBy: m.PaperVerifiedBy,
			PaperNote:       m.PaperVerifiedNote,
			NeedsReview:     needsReview,
		})
	}
	paperGrid := make([]PaperCheckDivision, 0, len(groupOrder))
	for _, grp := range groupOrder {
		rows := paperByGroup[grp]
		if len(rows) == 0 {
			continue
		}
		checked := 0
		for _, r := range rows {
			if r.PaperVerified {
				checked++
			}
		}
		paperGrid = append(paperGrid, PaperCheckDivision{
			Group:        grp,
			CheckedCount: checked,
			TotalCount:   len(rows),
			Rows:         rows,
		})
	}

	// Head-Table Awards Overview (one entry per division, including Spirit award).
	awards := buildDivisionAwards(st, board, labels)

	// Active Announcements.
	var announcements []AnnouncementView
	for _, id := range slices.Sorted(maps.Keys(st.Announcements)) {
		a := st.Announcements[id]
		if !a.Active || strings.TrimSpace(a.Text) == "" {
			continue
		}
		announcements = append(announcements, AnnouncementView{
			ID:              a.ID,
			Text:            a.Text,
			TargetCourtID:   a.TargetCourtID,
			TargetCourtName: st.Courts[a.TargetCourtID].Name,
			UpdatedAtMs:     a.UpdatedAt.Wall,
		})
	}
	slices.SortFunc(announcements, func(a, b AnnouncementView) int {
		return cmp.Or(cmp.Compare(b.UpdatedAtMs, a.UpdatedAtMs), cmp.Compare(a.ID, b.ID))
	})

	return FloorBoardView{
		SessionID:              sessionID,
		SessionName:            st.Tournament.Name,
		IsMain:                 st.Authority.Main == l.device,
		SelfDeviceID:           l.device,
		Revision:               rev,
		ServerTimeMs:           nowMs,
		Courts:                 courts,
		PendingTransfers:       pendingTransfers,
		RecentTransferOutcomes: recentOutcomes,
		RecentMoves:            allMoves,
		Flags: FloorFlagsSummary{
			ReviewInbox:          st.ReviewInbox,
			Forks:                forks,
			EmptyPlaces:          board.EmptyPlaces,
			UncheckedPaperCount:  uncheckedPaper,
			WinnerOnlyCount:      winnerOnly,
			PendingPlayoffsCount: len(board.Playoffs),
			OutOfRulesCodes:      outOfRulesCodes,
		},
		Awards:        awards,
		PaperGrid:     paperGrid,
		Announcements: announcements,
	}, nil
}

func buildDivisionAwards(st core.TournamentState, board Board, labels map[core.EntityID]string) []DivisionAwardSummary {
	byGroup := map[string]*DivisionAwardSummary{}
	order := []string{}
	for _, a := range board.Activities {
		if _, ok := byGroup[a.Group]; !ok {
			order = append(order, a.Group)
			byGroup[a.Group] = &DivisionAwardSummary{
				DivisionID: a.ID,
				Group:      a.Group,
				Format:     a.Format,
				Status:     "in_progress",
			}
		}
	}
	// Count distinct pools per division so multi-pool divisions never promote
	// the first pool's 1st place to an arbitrary overall champion.
	poolsByDiv := map[core.EntityID]int{}
	hasElimByDiv := map[core.EntityID]bool{}
	for _, stage := range st.Stages {
		if stage.Kind == core.Elimination {
			hasElimByDiv[stage.DivisionID] = true
		}
	}
	for _, pool := range st.Pools {
		if stage, ok := st.Stages[pool.StageID]; ok {
			poolsByDiv[stage.DivisionID]++
		}
	}

	for _, pl := range board.Placements {
		entry, ok := byGroup[pl.Group]
		if !ok {
			var divID core.EntityID
			for _, d := range st.Divisions {
				if d.Name == pl.Group {
					divID = d.ID
					break
				}
			}
			order = append(order, pl.Group)
			entry = &DivisionAwardSummary{DivisionID: divID, Group: pl.Group, Status: "in_progress"}
			byGroup[pl.Group] = entry
		}
		lbl := strings.ToLower(pl.Label)
		if pl.Pending != "" {
			entry.PendingNotes = append(entry.PendingNotes, fmt.Sprintf("%s: %s", pl.Label, pl.Pending))
			if strings.Contains(strings.ToLower(pl.Pending), "review") || strings.Contains(strings.ToLower(pl.Pending), "conflict") {
				entry.Status = "needs_review"
			}
			continue
		}
		isSinglePoolRR := entry.Format == "round-robin" && poolsByDiv[entry.DivisionID] <= 1 && !hasElimByDiv[entry.DivisionID]
		if entry.Format == "round-robin" && poolsByDiv[entry.DivisionID] > 1 && !hasElimByDiv[entry.DivisionID] {
			note := "Multiple pools — overall podium requires playoff or final"
			if !slices.Contains(entry.PendingNotes, note) {
				entry.PendingNotes = append(entry.PendingNotes, note)
			}
			continue
		}
		switch {
		case (isSinglePoolRR && (lbl == "pool place 1" || strings.HasSuffix(lbl, " place 1"))) || strings.Contains(lbl, "first") || strings.Contains(lbl, "1st") || strings.Contains(lbl, "champion"):
			if entry.First == "" {
				entry.First = pl.Name
			}
		case (isSinglePoolRR && (lbl == "pool place 2" || strings.HasSuffix(lbl, " place 2"))) || strings.Contains(lbl, "second") || strings.Contains(lbl, "2nd") || strings.Contains(lbl, "runner"):
			if entry.Second == "" {
				entry.Second = pl.Name
			}
		case (isSinglePoolRR && (lbl == "pool place 3" || strings.HasSuffix(lbl, " place 3"))) || strings.Contains(lbl, "third") || strings.Contains(lbl, "3rd") || strings.Contains(lbl, "bronze"):
			if pl.Name != "" && !slices.Contains(entry.Third, pl.Name) {
				entry.Third = append(entry.Third, pl.Name)
			}
		}
	}
	out := make([]DivisionAwardSummary, 0, len(order))
	for _, grp := range order {
		entry := byGroup[grp]
		if entry.Status != "needs_review" && entry.First != "" && len(entry.PendingNotes) == 0 {
			entry.Status = "confirmed"
		}
		if entry.DivisionID != "" {
			if sa, ok := st.SpiritAwards[entry.DivisionID]; ok && sa.CompetitorID != "" {
				entry.SpiritAward = &SpiritAwardView{
					DivisionID:     sa.DivisionID,
					CompetitorID:   sa.CompetitorID,
					CompetitorName: labels[sa.CompetitorID],
					SelectedBy:     sa.SelectedBy,
					Note:           sa.Note,
				}
			}
		}
		out = append(out, *entry)
	}
	return out
}
