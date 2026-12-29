package main

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

// displayMarkDTO carries only the public visual marks needed on a court TV.
type displayMarkDTO struct {
	Side      string `json:"side"`
	Type      string `json:"type"`
	Torikeshi bool   `json:"torikeshi,omitempty"`
}

// displayBoutDTO is a minimized public scoreboard projection. It intentionally
// omits operator names/initials, injury causes, correction history, and notes.
type displayBoutDTO struct {
	ID          string           `json:"id"`
	MatchCode   string           `json:"matchCode,omitempty"`
	Label       string           `json:"label,omitempty"`
	Group       string           `json:"group,omitempty"`
	Stage       string           `json:"stage,omitempty"`
	Red         string           `json:"red"`
	White       string           `json:"white"`
	RedPoints   int              `json:"redPoints"`
	WhitePoints int              `json:"whitePoints"`
	ScoreKnown  bool             `json:"scoreKnown"`
	Encho       int              `json:"encho"`
	Winner      string           `json:"winner,omitempty"`
	OutcomeKind core.OutcomeKind `json:"outcomeKind,omitempty"`
	Marks       []displayMarkDTO `json:"marks"`
}

// displayQueueDTO carries a server-classified public reporting-order row.
// State is one of: "report_now", "on_deck", or "awaiting".
type displayQueueDTO struct {
	ID        string `json:"id"`
	MatchCode string `json:"matchCode,omitempty"`
	Label     string `json:"label,omitempty"`
	Group     string `json:"group,omitempty"`
	Stage     string `json:"stage,omitempty"`
	Red       string `json:"red"`
	White     string `json:"white"`
	State     string `json:"state"`
}

// displayMoveDTO is a strictly public court-move callout (omits operator/notes).
type displayMoveDTO struct {
	MatchCode string `json:"matchCode,omitempty"`
	FromCourt string `json:"fromCourt"`
	ToCourt   string `json:"toCourt"`
}

// displayAnnouncementDTO is a strictly public Head-Table notice banner.
type displayAnnouncementDTO struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	CourtName string `json:"courtName,omitempty"`
}

// displayHallCourtDTO summarizes one court on the Hall Overview TV layout.
type displayHallCourtDTO struct {
	CourtID        string           `json:"courtID"`
	Court          string           `json:"court"`
	ActiveDivision string           `json:"activeDivision,omitempty"`
	Freshness      string           `json:"freshness"` // "local", "online", "delayed", "stale"
	LastVerifiedMs int64            `json:"lastVerifiedMs,omitempty"`
	Active         *displayBoutDTO  `json:"active,omitempty"`
	ReportNow      *displayQueueDTO `json:"reportNow,omitempty"`
	OnDeck         *displayQueueDTO `json:"onDeck,omitempty"`
	RemainingCount int              `json:"remainingCount"`
	RecentMoves    []displayMoveDTO `json:"recentMoves,omitempty"`
}

// displayBracketMatchDTO is a strictly public match node for the Bracket TV layout.
type displayBracketMatchDTO struct {
	ID          string           `json:"id"`
	MatchCode   string           `json:"matchCode,omitempty"`
	Label       string           `json:"label"`
	Stage       string           `json:"stage,omitempty"`
	Round       int              `json:"round"`
	Position    int              `json:"position"`
	CourtName   string           `json:"courtName,omitempty"`
	Red         string           `json:"red"`
	White       string           `json:"white"`
	RedPoints   int              `json:"redPoints,omitempty"`
	WhitePoints int              `json:"whitePoints,omitempty"`
	ScoreKnown  bool             `json:"scoreKnown,omitempty"`
	Winner      string           `json:"winner,omitempty"`
	OutcomeKind core.OutcomeKind `json:"outcomeKind,omitempty"`
	Done        bool             `json:"done,omitempty"`
	Active      bool             `json:"active,omitempty"`
}

// displayPoolStandingDTO is a strictly public pool row for the Bracket/Pool TV layout.
type displayPoolStandingDTO struct {
	Pool         string `json:"pool"`
	Rank         int    `json:"rank"`
	Name         string `json:"name"`
	Played       int    `json:"played"`
	Wins         int    `json:"wins"`
	Draws        int    `json:"draws"`
	Losses       int    `json:"losses"`
	Points       int    `json:"points"`
	IpponFor     int    `json:"ipponFor"`
	IpponAgainst int    `json:"ipponAgainst"`
}

// displayDivisionBoardDTO carries public bracket/pool data for one division.
type displayDivisionBoardDTO struct {
	Group   string                   `json:"group"`
	Format  string                   `json:"format"`
	Matches []displayBracketMatchDTO `json:"matches,omitempty"`
	Pools   []displayPoolStandingDTO `json:"pools,omitempty"`
}

// displayAwardDTO carries strictly public medal-area placings (omits private selector/notes).
type displayAwardDTO struct {
	Group           string   `json:"group"`
	Status          string   `json:"status"`
	First           string   `json:"first,omitempty"`
	Second          string   `json:"second,omitempty"`
	Third           []string `json:"third,omitempty"`
	SpiritRecipient string   `json:"spiritRecipient,omitempty"`
}

// displayAssignedDTO carries server-enforced remote configuration for paired TVs.
type displayAssignedDTO struct {
	DisplayID      string               `json:"displayID"`
	Name           string               `json:"name"`
	Config         shsync.DisplayConfig `json:"config"`
	ConfigRevision int64                `json:"configRevision"`
}

// displayViewDTO is the single strict public projection served across all display transports.
type displayViewDTO struct {
	SessionID          string                    `json:"sessionID"`
	SessionName        string                    `json:"sessionName"`
	CourtID            string                    `json:"courtID"`
	Court              string                    `json:"court"`
	CourtNotFound      bool                      `json:"courtNotFound,omitempty"`
	CourtFreshness     string                    `json:"courtFreshness,omitempty"`
	CourtLastSeenMs    int64                     `json:"courtLastSeenMs,omitempty"`
	Privacy            bool                      `json:"privacy,omitempty"`
	Formal             bool                      `json:"formal"`
	MarkNotation       string                    `json:"markNotation"`
	CircleRule         string                    `json:"circleRule"`
	ActiveDivisionName string                    `json:"activeDivisionName,omitempty"`
	Revision           int64                     `json:"revision"`
	ServerTimeMs       int64                     `json:"serverTimeMs"`
	Assigned           *displayAssignedDTO       `json:"assigned,omitempty"`
	Active             *displayBoutDTO           `json:"active,omitempty"`
	LastCompleted      *displayBoutDTO           `json:"lastCompleted,omitempty"`
	ReportingOrder     []displayQueueDTO         `json:"reportingOrder"`
	RecentMoves        []displayMoveDTO          `json:"recentMoves,omitempty"`
	Announcements      []displayAnnouncementDTO  `json:"announcements,omitempty"`
	HallCourts         []displayHallCourtDTO     `json:"hallCourts,omitempty"`
	Divisions          []displayDivisionBoardDTO `json:"divisions,omitempty"`
	Awards             []displayAwardDTO         `json:"awards,omitempty"`
}

func projectPublicBout(b session.Bout, meta map[core.EntityID]session.QueueRow) *displayBoutDTO {
	full := projectBout(b)
	marks := make([]displayMarkDTO, 0, len(full.Marks))
	for _, mark := range full.Marks {
		marks = append(marks, displayMarkDTO{
			Side:      mark.Side,
			Type:      mark.Type,
			Torikeshi: mark.Torikeshi,
		})
	}
	row := meta[b.Match.ID]
	code := full.MatchCode
	if code == "" {
		code = row.MatchCode
	}
	return &displayBoutDTO{
		ID:          full.ID,
		MatchCode:   code,
		Label:       row.Label,
		Group:       row.Group,
		Stage:       row.Stage,
		Red:         full.Red,
		White:       full.White,
		RedPoints:   full.RedPoints,
		WhitePoints: full.WhitePoints,
		ScoreKnown:  full.ScoreKnown,
		Encho:       full.Encho,
		Winner:      full.Winner,
		OutcomeKind: full.OutcomeKind,
		Marks:       marks,
	}
}

func projectPublicDisplay(v session.View, requestedCourt string) displayViewDTO {
	nowMs := time.Now().UnixMilli()
	localFresh := make(map[core.EntityID]session.CourtFreshnessSnapshot, len(v.Courts)+1)
	for cid := range v.Courts {
		localFresh[cid] = session.CourtFreshnessSnapshot{Status: "local", LastSeenAt: nowMs}
	}
	if v.CourtID != "" {
		localFresh[v.CourtID] = session.CourtFreshnessSnapshot{Status: "local", LastSeenAt: nowMs}
	}
	return projectPublicDisplayWithScope(v, requestedCourt, "", localFresh, nil)
}

func projectPublicDisplayWithScope(
	v session.View,
	requestedCourt string,
	requestedLayout string,
	freshness map[core.EntityID]session.CourtFreshnessSnapshot,
	assigned *shsync.DisplayAssignment,
	requestedDivision ...string,
) displayViewDTO {
	nowMs := time.Now().UnixMilli()
	var assignedDTO *displayAssignedDTO
	effectiveLayout := requestedLayout
	effectiveCourt := requestedCourt
	courtFocusDivision := ""
	bracketDivision := ""
	if len(requestedDivision) > 0 {
		courtFocusDivision = strings.TrimSpace(requestedDivision[0])
	}
	if assigned != nil {
		assignedDTO = &displayAssignedDTO{
			DisplayID:      assigned.DisplayID,
			Name:           assigned.Name,
			Config:         assigned.Config,
			ConfigRevision: assigned.ConfigRevision,
		}
		// Server-side scope enforcement: paired displays NEVER inherit client query params!
		effectiveLayout = assigned.Config.Layout
		effectiveCourt = string(assigned.Config.CourtID)
		courtFocusDivision = assigned.Config.Division
		bracketDivision = assigned.Config.Division
	}

	targetCourt := core.EntityID(effectiveCourt)
	courtNotFound := false
	if targetCourt == "" {
		targetCourt = v.CourtID
	} else if len(v.Courts) > 0 {
		if _, ok := v.Courts[targetCourt]; !ok {
			courtNotFound = true
		}
	}
	includeCourtFields := effectiveLayout == "" || effectiveLayout == "score" || effectiveLayout == "call"
	courtName := v.Court
	if !includeCourtFields {
		if assigned != nil && strings.TrimSpace(assigned.Name) != "" {
			courtName = assigned.Name
		} else if v.Name != "" {
			courtName = v.Name
		}
	} else if courtNotFound {
		courtName = "Court not found"
	} else if name, ok := v.Courts[targetCourt]; ok && name != "" {
		courtName = name
	}
	if courtName == "" {
		courtName = "Court A"
	}

	// Server-side Privacy enforcement: NEVER send competitor names, scores,
	// queues, brackets, or awards on the wire while a paired TV is in Privacy mode!
	if assigned != nil && assigned.Config.ScreenMode == "privacy" {
		return displayViewDTO{
			SessionID:    v.ID,
			SessionName:  v.Name,
			CourtID:      string(targetCourt),
			Court:        courtName,
			Privacy:      true,
			Formal:       v.Mode == "taikai",
			Revision:     v.Revision,
			ServerTimeMs: nowMs,
			Assigned:     assignedDTO,
		}
	}

	notation := v.MarkNotation
	if notation == "" {
		notation = "latin"
	}
	circleRule := v.CircleRule
	if circleRule == "" {
		circleRule = "match-first"
	}

	queueMeta := make(map[core.EntityID]session.QueueRow, len(v.Queue))
	for _, q := range v.Queue {
		queueMeta[q.ID] = q
	}

	// Fail-closed freshness: unknown remote court telemetry defaults to "stale"
	// so reporting calls are never emitted when freshness cannot be verified.
	courtFreshStatus := "stale"
	var courtLastSeen int64
	if f, ok := freshness[targetCourt]; ok {
		courtFreshStatus = f.Status
		courtLastSeen = f.LastSeenAt
	}

	var active *displayBoutDTO
	var activeID core.EntityID
	var lastCompleted *displayBoutDTO
	var order []displayQueueDTO
	var recentMoves []displayMoveDTO
	if includeCourtFields {
		matchesCourt := func(c core.EntityID) bool {
			return targetCourt == "" || c == "" || c == targetCourt
		}
		if targetCourt != "" && v.ActiveBouts != nil {
			if b := v.ActiveBouts[targetCourt]; b != nil {
				active = projectPublicBout(*b, queueMeta)
				activeID = b.Match.ID
			}
		} else if v.Active != nil && matchesCourt(v.Active.Match.CourtID) {
			active = projectPublicBout(*v.Active, queueMeta)
			activeID = v.Active.Match.ID
		}

		for i := len(v.History) - 1; i >= 0; i-- {
			b := v.History[i]
			if !matchesCourt(b.Match.CourtID) || !b.Match.Started {
				continue
			}
			lastCompleted = projectPublicBout(b, queueMeta)
			break
		}

		// Fresh hub, stale court: suppress reporting calls if this court's remote laptop is stale!
		if courtFreshStatus != "stale" {
			order = buildCourtQueueDTO(v, targetCourt, activeID, courtFocusDivision)
		}

		// Strictly public court-move notices (no operator initials or private notes).
		for _, mv := range v.MoveNotices {
			if mv.FromCourtID == targetCourt || mv.ToCourtID == targetCourt {
				recentMoves = append(recentMoves, displayMoveDTO{
					MatchCode: mv.MatchCode,
					FromCourt: mv.FromCourtName,
					ToCourt:   mv.ToCourtName,
				})
				if len(recentMoves) >= 3 {
					break
				}
			}
		}
	}

	// Strictly public announcements targeting all courts or this specific court.
	// Court-only notices stay on that court's TV rather than hijacking Hall TVs.
	var announcements []displayAnnouncementDTO
	for _, a := range v.Announcements {
		if a.TargetCourtID == "" || (includeCourtFields && a.TargetCourtID == targetCourt) {
			announcements = append(announcements, displayAnnouncementDTO{
				ID:        string(a.ID),
				Text:      a.Text,
				CourtName: a.TargetCourtName,
			})
		}
	}

	effectiveActiveDiv := courtFocusDivision
	if effectiveActiveDiv == "" && len(v.Courts) <= 1 {
		effectiveActiveDiv = v.ActiveDivisionName
	}
	if !includeCourtFields {
		effectiveActiveDiv = bracketDivision
	}
	dto := displayViewDTO{
		SessionID:          v.ID,
		SessionName:        v.Name,
		CourtID:            string(targetCourt),
		Court:              courtName,
		CourtNotFound:      courtNotFound,
		CourtFreshness:     courtFreshStatus,
		CourtLastSeenMs:    courtLastSeen,
		Formal:             v.Mode == "taikai",
		MarkNotation:       notation,
		CircleRule:         circleRule,
		ActiveDivisionName: effectiveActiveDiv,
		Revision:           v.Revision,
		ServerTimeMs:       nowMs,
		Assigned:           assignedDTO,
		Active:             active,
		LastCompleted:      lastCompleted,
		ReportingOrder:     order,
		RecentMoves:        recentMoves,
		Announcements:      announcements,
	}

	// Layout-specific DTO scoping: assigned displays ONLY receive the data for their assigned scope.
	if effectiveLayout == "" || effectiveLayout == "hall" {
		dto.HallCourts = buildHallCourtsDTO(v, queueMeta, freshness, nowMs)
	}
	if effectiveLayout == "" || effectiveLayout == "bracket" {
		dto.Divisions = buildDivisionBoardsDTO(v, queueMeta, bracketDivision)
	}
	if effectiveLayout == "" || effectiveLayout == "results" {
		dto.Awards = buildPublicAwardsDTO(v)
	}
	return dto
}

func buildCourtQueueDTO(v session.View, targetCourt, activeID core.EntityID, focusDivision string) []displayQueueDTO {
	matchesCourt := func(c core.EntityID) bool {
		return targetCourt == "" || c == "" || c == targetCourt
	}
	var candidates []session.QueueRow
	for _, q := range v.Queue {
		if q.Done || q.ID == activeID || !matchesCourt(q.CourtID) {
			continue
		}
		candidates = append(candidates, q)
	}
	// Apply explicit per-court focus division when set (or tournament-wide
	// ActiveDivisionName ONLY in single-court mode), matching Desk's exact
	// readiness fallback: only narrow to the focused division if it has at
	// least one ready, non-conflicted bout on this court.
	effectiveFocus := strings.TrimSpace(focusDivision)
	if effectiveFocus == "" && len(v.Courts) <= 1 {
		effectiveFocus = v.ActiveDivisionName
	}
	if effectiveFocus != "" {
		var focused []session.QueueRow
		hasFocusedReady := false
		for _, q := range candidates {
			if q.Group == effectiveFocus {
				focused = append(focused, q)
				if q.Ready && !q.Conflict {
					hasFocusedReady = true
				}
			}
		}
		if hasFocusedReady {
			candidates = focused
		}
	}
	var readyRows, awaitingRows []displayQueueDTO
	for _, q := range candidates {
		red := q.Red
		if red == "" {
			red = q.RedFeed
		}
		white := q.White
		if white == "" {
			white = q.WhiteFeed
		}
		dto := displayQueueDTO{
			ID:        string(q.ID),
			MatchCode: q.MatchCode,
			Label:     q.Label,
			Group:     q.Group,
			Stage:     q.Stage,
			Red:       red,
			White:     white,
		}
		if q.Ready && !q.Started && !q.Conflict {
			if len(readyRows) == 0 {
				dto.State = "report_now"
			} else {
				dto.State = "on_deck"
			}
			readyRows = append(readyRows, dto)
		} else {
			dto.State = "awaiting"
			awaitingRows = append(awaitingRows, dto)
		}
	}
	return append(readyRows, awaitingRows...)
}

func buildHallCourtsDTO(
	v session.View,
	queueMeta map[core.EntityID]session.QueueRow,
	freshness map[core.EntityID]session.CourtFreshnessSnapshot,
	nowMs int64,
) []displayHallCourtDTO {
	courtIDs := slices.SortedFunc(maps.Keys(v.Courts), func(a, b core.EntityID) int {
		return cmp.Or(cmp.Compare(v.Courts[a], v.Courts[b]), cmp.Compare(a, b))
	})
	if len(courtIDs) == 0 && v.CourtID != "" {
		courtIDs = []core.EntityID{v.CourtID}
	}
	out := make([]displayHallCourtDTO, 0, len(courtIDs))
	for _, cid := range courtIDs {
		name := v.Courts[cid]
		if name == "" {
			name = v.Court
		}
		if name == "" {
			name = "Court A"
		}
		fresh := "stale"
		var lastSeen int64
		if f, ok := freshness[cid]; ok {
			fresh = f.Status
			lastSeen = f.LastSeenAt
		}
		var active *displayBoutDTO
		var activeID core.EntityID
		activeDiv := ""
		if v.ActiveBouts != nil {
			if b := v.ActiveBouts[cid]; b != nil {
				active = projectPublicBout(*b, queueMeta)
				activeID = b.Match.ID
				activeDiv = active.Group
			}
		} else if v.Active != nil && (v.Active.Match.CourtID == cid || v.Active.Match.CourtID == "") {
			active = projectPublicBout(*v.Active, queueMeta)
			activeID = v.Active.Match.ID
			activeDiv = active.Group
		}

		remaining := 0
		for _, q := range v.Queue {
			if !q.Done && (q.CourtID == cid || q.CourtID == "") {
				remaining++
			}
		}
		var reportNow, onDeck *displayQueueDTO
		if fresh != "stale" {
			rows := buildCourtQueueDTO(v, cid, activeID, "")
			for i := range rows {
				if rows[i].State == "report_now" && reportNow == nil {
					cp := rows[i]
					reportNow = &cp
					if activeDiv == "" {
						activeDiv = cp.Group
					}
				} else if rows[i].State == "on_deck" && onDeck == nil {
					cp := rows[i]
					onDeck = &cp
				}
			}
		}
		var moves []displayMoveDTO
		for _, mv := range v.MoveNotices {
			if mv.FromCourtID == cid || mv.ToCourtID == cid {
				moves = append(moves, displayMoveDTO{
					MatchCode: mv.MatchCode,
					FromCourt: mv.FromCourtName,
					ToCourt:   mv.ToCourtName,
				})
				if len(moves) >= 2 {
					break
				}
			}
		}
		out = append(out, displayHallCourtDTO{
			CourtID:        string(cid),
			Court:          name,
			ActiveDivision: activeDiv,
			Freshness:      fresh,
			LastVerifiedMs: lastSeen,
			Active:         active,
			ReportNow:      reportNow,
			OnDeck:         onDeck,
			RemainingCount: remaining,
			RecentMoves:    moves,
		})
	}
	return out
}

func buildDivisionBoardsDTO(v session.View, queueMeta map[core.EntityID]session.QueueRow, filterGroup string) []displayDivisionBoardDTO {
	completedByID := make(map[core.EntityID]*displayBoutDTO, len(v.History))
	for _, b := range v.History {
		completedByID[b.Match.ID] = projectPublicBout(b, queueMeta)
	}
	activeIDs := map[core.EntityID]bool{}
	for _, b := range v.ActiveBouts {
		if b != nil {
			activeIDs[b.Match.ID] = true
		}
	}
	if v.Active != nil {
		activeIDs[v.Active.Match.ID] = true
	}

	out := make([]displayDivisionBoardDTO, 0, len(v.Activities))
	for _, act := range v.Activities {
		if filterGroup != "" && act.Group != filterGroup {
			continue
		}
		var matches []displayBracketMatchDTO
		for _, q := range v.Queue {
			if q.Group != act.Group {
				continue
			}
			red := q.Red
			if red == "" {
				red = q.RedFeed
			}
			white := q.White
			if white == "" {
				white = q.WhiteFeed
			}
			node := displayBracketMatchDTO{
				ID:        string(q.ID),
				MatchCode: q.MatchCode,
				Label:     q.Label,
				Stage:     q.Stage,
				Round:     q.Round,
				Position:  q.Position,
				CourtName: v.Courts[q.CourtID],
				Red:       red,
				White:     white,
				Done:      q.Done,
				Active:    activeIDs[q.ID],
			}
			if doneBout := completedByID[q.ID]; doneBout != nil {
				node.RedPoints = doneBout.RedPoints
				node.WhitePoints = doneBout.WhitePoints
				node.ScoreKnown = doneBout.ScoreKnown
				node.Winner = doneBout.Winner
				node.OutcomeKind = doneBout.OutcomeKind
			}
			matches = append(matches, node)
		}
		var pools []displayPoolStandingDTO
		for _, p := range v.PoolStandings {
			if p.Group != act.Group {
				continue
			}
			pools = append(pools, displayPoolStandingDTO{
				Pool:         p.Pool,
				Rank:         p.Rank,
				Name:         p.Name,
				Played:       p.Played,
				Wins:         p.Wins,
				Draws:        p.Draws,
				Losses:       p.Losses,
				Points:       p.Points,
				IpponFor:     p.IpponFor,
				IpponAgainst: p.IpponAgainst,
			})
		}
		out = append(out, displayDivisionBoardDTO{
			Group:   act.Group,
			Format:  act.Format,
			Matches: matches,
			Pools:   pools,
		})
	}
	return out
}

func buildPublicAwardsDTO(v session.View) []displayAwardDTO {
	out := make([]displayAwardDTO, 0, len(v.Awards))
	for _, a := range v.Awards {
		spiritName := ""
		if a.SpiritAward != nil {
			// Strictly omit SelectedBy and Note from public TV displays!
			spiritName = a.SpiritAward.CompetitorName
		}
		out = append(out, displayAwardDTO{
			Group:           a.Group,
			Status:          a.Status,
			First:           a.First,
			Second:          a.Second,
			Third:           slices.Clone(a.Third),
			SpiritRecipient: spiritName,
		})
	}
	return out
}
