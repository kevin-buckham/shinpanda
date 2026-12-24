package main

import (
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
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

// displayViewDTO is the public projection served by GET /api/display/{id}.
type displayViewDTO struct {
	SessionID          string            `json:"sessionID"`
	SessionName        string            `json:"sessionName"`
	CourtID            string            `json:"courtID"`
	Court              string            `json:"court"`
	CourtNotFound      bool              `json:"courtNotFound,omitempty"`
	Formal             bool              `json:"formal"`
	MarkNotation       string            `json:"markNotation"`
	CircleRule         string            `json:"circleRule"`
	ActiveDivisionName string            `json:"activeDivisionName,omitempty"`
	Revision           int64             `json:"revision"`
	ServerTimeMs       int64             `json:"serverTimeMs"`
	Active             *displayBoutDTO   `json:"active,omitempty"`
	LastCompleted      *displayBoutDTO   `json:"lastCompleted,omitempty"`
	ReportingOrder     []displayQueueDTO `json:"reportingOrder"`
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
	targetCourt := core.EntityID(requestedCourt)
	courtNotFound := false
	if targetCourt == "" {
		targetCourt = v.CourtID
	} else if len(v.Courts) > 0 {
		if _, ok := v.Courts[targetCourt]; !ok {
			courtNotFound = true
		}
	}
	courtName := v.Court
	if courtNotFound {
		courtName = "Court not found"
	} else if name, ok := v.Courts[targetCourt]; ok && name != "" {
		courtName = name
	}
	if courtName == "" {
		courtName = "Court A"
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

	matchesCourt := func(c core.EntityID) bool {
		return targetCourt == "" || c == "" || c == targetCourt
	}

	var active *displayBoutDTO
	var activeID core.EntityID
	if targetCourt != "" && v.ActiveBouts != nil {
		if b := v.ActiveBouts[targetCourt]; b != nil {
			active = projectPublicBout(*b, queueMeta)
			activeID = b.Match.ID
		}
	} else if v.Active != nil && matchesCourt(v.Active.Match.CourtID) {
		active = projectPublicBout(*v.Active, queueMeta)
		activeID = v.Active.Match.ID
	}

	var lastCompleted *displayBoutDTO
	for i := len(v.History) - 1; i >= 0; i-- {
		b := v.History[i]
		if !matchesCourt(b.Match.CourtID) || !b.Match.Started {
			continue
		}
		lastCompleted = projectPublicBout(b, queueMeta)
		break
	}

	// Follow the organizer's "Running now" division when set (falling back to all
	// divisions if the selected division has no remaining bouts).
	var candidates []session.QueueRow
	for _, q := range v.Queue {
		if q.Done || q.ID == activeID || !matchesCourt(q.CourtID) {
			continue
		}
		candidates = append(candidates, q)
	}
	if v.ActiveDivisionName != "" {
		var focused []session.QueueRow
		for _, q := range candidates {
			if q.Group == v.ActiveDivisionName {
				focused = append(focused, q)
			}
		}
		if len(focused) > 0 {
			candidates = focused
		}
	}

	// Put ready pairings first so awaiting rows never push REPORT NOW off the TV.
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
	order := append(readyRows, awaitingRows...)

	return displayViewDTO{
		SessionID:          v.ID,
		SessionName:        v.Name,
		CourtID:            string(targetCourt),
		Court:              courtName,
		CourtNotFound:      courtNotFound,
		Formal:             v.Mode == "taikai",
		MarkNotation:       notation,
		CircleRule:         circleRule,
		ActiveDivisionName: v.ActiveDivisionName,
		Revision:           v.Revision,
		ServerTimeMs:       time.Now().UnixMilli(),
		Active:             active,
		LastCompleted:      lastCompleted,
		ReportingOrder:     order,
	}
}
