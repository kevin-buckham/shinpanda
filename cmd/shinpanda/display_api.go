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
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Group string `json:"group,omitempty"`
	Stage string `json:"stage,omitempty"`
	Red   string `json:"red"`
	White string `json:"white"`
	State string `json:"state"`
}

// displayViewDTO is the public projection served by GET /api/display/{id}.
type displayViewDTO struct {
	SessionID      string            `json:"sessionID"`
	SessionName    string            `json:"sessionName"`
	CourtID        string            `json:"courtID"`
	Court          string            `json:"court"`
	Formal         bool              `json:"formal"`
	MarkNotation   string            `json:"markNotation"`
	ServerTimeMs   int64             `json:"serverTimeMs"`
	Active         *displayBoutDTO   `json:"active,omitempty"`
	LastCompleted  *displayBoutDTO   `json:"lastCompleted,omitempty"`
	ReportingOrder []displayQueueDTO `json:"reportingOrder"`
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
	return &displayBoutDTO{
		ID:          full.ID,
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
	if targetCourt == "" {
		targetCourt = v.CourtID
	}
	courtName := v.Court
	if courtName == "" {
		courtName = "Court A"
	}
	notation := v.MarkNotation
	if notation == "" {
		notation = "latin"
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
	if v.Active != nil && matchesCourt(v.Active.Match.CourtID) {
		active = projectPublicBout(*v.Active, queueMeta)
		activeID = v.Active.Match.ID
	}

	var lastCompleted *displayBoutDTO
	for i := len(v.History) - 1; i >= 0; i-- {
		b := v.History[i]
		if !matchesCourt(b.Match.CourtID) {
			continue
		}
		lastCompleted = projectPublicBout(b, queueMeta)
		break
	}

	order := make([]displayQueueDTO, 0, len(v.Queue))
	assignedReportNow := false
	for _, q := range v.Queue {
		if q.Done || q.ID == activeID || !matchesCourt(q.CourtID) {
			continue
		}
		state := "awaiting"
		if q.Ready && !q.Started && !q.Conflict {
			if !assignedReportNow {
				state = "report_now"
				assignedReportNow = true
			} else {
				state = "on_deck"
			}
		}
		red := q.Red
		if red == "" {
			red = q.RedFeed
		}
		white := q.White
		if white == "" {
			white = q.WhiteFeed
		}
		order = append(order, displayQueueDTO{
			ID:    string(q.ID),
			Label: q.Label,
			Group: q.Group,
			Stage: q.Stage,
			Red:   red,
			White: white,
			State: state,
		})
	}

	return displayViewDTO{
		SessionID:      v.ID,
		SessionName:    v.Name,
		CourtID:        string(targetCourt),
		Court:          courtName,
		Formal:         v.Mode == "taikai",
		MarkNotation:   notation,
		ServerTimeMs:   time.Now().UnixMilli(),
		Active:         active,
		LastCompleted:  lastCompleted,
		ReportingOrder: order,
	}
}
