package main

import (
	"fmt"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
)

type courtCommand struct {
	Action               string     `json:"action"`
	RequestID            string     `json:"requestID"`
	BoutID               string     `json:"boutID"`
	Red                  string     `json:"red"`
	White                string     `json:"white"`
	RedID                string     `json:"redID"`
	WhiteID              string     `json:"whiteID"`
	Side                 string     `json:"side"`
	Type                 string     `json:"type"`
	NewTarget            string     `json:"newTarget,omitempty"`
	Rotate               *bool      `json:"rotate,omitempty"`
	KeepMarksWithSide    bool       `json:"keepMarksWithSide,omitempty"`
	ExpectedCompetitorID string     `json:"expectedCompetitorID,omitempty"`
	InjuryMatchID        string     `json:"injuryMatchID,omitempty"`
	InjuryEvent          string     `json:"injuryEvent,omitempty"`
	ResultEvent          string     `json:"resultEvent,omitempty"`
	Winner               string     `json:"winner"`
	Initials             string     `json:"initials"`
	Reason               string     `json:"reason"`
	Target               string     `json:"target"`
	Previous             *string    `json:"previous"`
	ScoreKnown           *bool      `json:"scoreKnown"`
	RedPoints            *int       `json:"redPoints"`
	WhitePoints          *int       `json:"whitePoints"`
	Marks                *[]markDTO `json:"marks"`
}

type markDTO struct {
	Side      string `json:"side"`
	Type      string `json:"type"`
	Origin    string `json:"origin,omitempty"`
	Torikeshi bool   `json:"torikeshi,omitempty"`
}

type historyDTO struct {
	RedPoints    int              `json:"redPoints"`
	WhitePoints  int              `json:"whitePoints"`
	ScoreKnown   bool             `json:"scoreKnown"`
	Action       string           `json:"action"`
	Winner       string           `json:"winner,omitempty"`
	OutcomeKind  core.OutcomeKind `json:"outcomeKind,omitempty"`
	KikenCause   core.KikenCause  `json:"kikenCause,omitempty"`
	AffectedSide string           `json:"affectedSide,omitempty"`
	Initials     string           `json:"initials"`
	Reason       string           `json:"reason,omitempty"`
	Marks        []markDTO        `json:"marks"`
}

type boutDTO struct {
	AllowDraw            bool             `json:"allowDraw"`
	IsTeam               bool             `json:"isTeam,omitempty"`
	EnchoSeconds         int              `json:"enchoSeconds"`
	EnchoLimit           int              `json:"enchoLimit"`
	IpponToWin           int              `json:"ipponToWin"`
	KikenIppon           *int             `json:"kikenIppon,omitempty"`
	OutcomeKind          core.OutcomeKind `json:"outcomeKind,omitempty"`
	KikenCause           core.KikenCause  `json:"kikenCause,omitempty"`
	AffectedSide         string           `json:"affectedSide,omitempty"`
	DurationSeconds      int              `json:"durationSeconds"`
	LatestInitials       string           `json:"latestInitials,omitempty"`
	Flags                []string         `json:"flags,omitempty"`
	ID                   string           `json:"id"`
	CourtID              string           `json:"courtID,omitempty"`
	CourtName            string           `json:"courtName,omitempty"`
	StartEvent           string           `json:"startEvent,omitempty"`
	MatchCode            string           `json:"matchCode,omitempty"`
	RedID                string           `json:"redID,omitempty"`
	WhiteID              string           `json:"whiteID,omitempty"`
	Red                  string           `json:"red"`
	White                string           `json:"white"`
	RedPoints            int              `json:"redPoints"`
	WhitePoints          int              `json:"whitePoints"`
	RawRedPoints         int              `json:"rawRedPoints"`
	RawWhitePoints       int              `json:"rawWhitePoints"`
	RedHansoku           int              `json:"redHansoku"`
	WhiteHansoku         int              `json:"whiteHansoku"`
	Encho                int              `json:"encho"`
	Marks                []markDTO        `json:"marks"`
	Winner               string           `json:"winner"`
	Initials             string           `json:"initials"`
	ScoreKnown           bool             `json:"scoreKnown"`
	Revision             string           `json:"revision"`
	PaperVerified        bool             `json:"paperVerified,omitempty"`
	PaperVerifiedBy      string           `json:"paperVerifiedBy,omitempty"`
	PaperNote            string           `json:"paperNote,omitempty"`
	InterruptedTakeover  bool             `json:"interruptedTakeover,omitempty"`
	InterruptedFromCourt string           `json:"interruptedFromCourt,omitempty"`
	OwnerGeneration      string           `json:"ownerGeneration,omitempty"`
	History              []historyDTO     `json:"history"`
}

func eventRef(id core.EventID) string {
	if id.Valid() {
		return id.String()
	}
	return ""
}

func projectMarksForPair(redID, whiteID core.EntityID, marks []core.ScoreMark) []markDTO {
	out := make([]markDTO, 0, len(marks))
	for _, mark := range marks {
		if mark.Kind == core.EnchoStarted {
			out = append(out, markDTO{Side: "", Type: "encho", Origin: eventRef(mark.Origin)})
			continue
		}
		side := "red"
		if mark.CompetitorID == whiteID {
			side = "white"
		}
		typ := mark.Target
		if mark.Kind == core.HansokuGiven {
			typ = "hansoku"
		}
		out = append(out, markDTO{Side: side, Type: typ, Origin: eventRef(mark.Origin), Torikeshi: mark.Torikeshi})
	}
	return out
}

func projectMarks(m core.Match, marks []core.ScoreMark) []markDTO {
	return projectMarksForPair(m.RedID, m.WhiteID, marks)
}

func outcomeSide(m core.Match, out *core.RecordedOutcome, score core.BoutScore) string {
	if out == nil {
		return ""
	}
	winner := out.Winner
	if winner == "" && m.Rules != nil {
		winner = core.DeriveResult(m.RedID, m.WhiteID, score, *out, *m.Rules).Winner
	}
	if winner == m.RedID {
		return "red"
	}
	if winner == m.WhiteID {
		return "white"
	}
	return "draw"
}

func displayUndoReason(reason string) string {
	switch reason {
	case "mistake":
		return "Mistaken entry"
	case "torikeshi":
		return "Torikeshi (referee cancelled point)"
	case "withdrawn_hansoku":
		return "Withdrawn hansoku"
	case "target_changed":
		return "Changed target"
	case "tasuki_swapped":
		return "Swapped Red/White tasuki (kept marks with competitor)"
	case "tasuki_swapped_keep_colour":
		return "Swapped Red/White tasuki (kept marks with Red/White colour)"
	default:
		return reason
	}
}

func historyRow(m core.Match, action, initials, reason string, r core.ScoreRevision) historyDTO {
	redID, whiteID := m.RedID, m.WhiteID
	if r.RedID != "" && r.WhiteID != "" {
		redID, whiteID = r.RedID, r.WhiteID
	}
	revMatch := m
	revMatch.RedID = redID
	revMatch.WhiteID = whiteID
	red, white := r.Score.Totals()
	if r.Outcome != nil && (r.Outcome.Kind == core.OutcomeFusen || r.Outcome.Kind == core.OutcomeKiken) && m.Rules != nil {
		derived := core.DeriveResult(redID, whiteID, r.Score, *r.Outcome, *m.Rules)
		if !r.ScoreUnreported || r.Outcome.Kind == core.OutcomeFusen {
			red, white = derived.RedIppon, derived.WhiteIppon
		}
	}
	h := historyDTO{
		Action: action, Initials: initials, Reason: displayUndoReason(reason), Winner: outcomeSide(revMatch, r.Outcome, r.Score),
		RedPoints: red, WhitePoints: white,
		ScoreKnown: !r.ScoreUnreported, Marks: projectMarksForPair(redID, whiteID, r.Marks),
	}
	if r.Outcome != nil {
		h.OutcomeKind = r.Outcome.Kind
		h.KikenCause = r.Outcome.Cause
		if r.Outcome.Affected == redID {
			h.AffectedSide = "red"
		} else if r.Outcome.Affected == whiteID {
			h.AffectedSide = "white"
		}
	}
	return h
}

func projectBout(b session.Bout) boutDTO {
	m := b.Match
	redPoints, whitePoints := m.Score.Totals()
	row := boutDTO{
		ID: b.ID, StartEvent: eventRef(m.StartEvent), MatchCode: m.MatchCode, RedID: string(m.RedID), WhiteID: string(m.WhiteID),
		Red: b.Red, White: b.White, Initials: b.Initials, LatestInitials: b.LatestInitials,
		IsTeam: b.IsTeam, ScoreKnown: true, Revision: eventRef(m.ScorecardEvent), Marks: projectMarks(m, m.Scorecard),
		RedPoints: redPoints, WhitePoints: whitePoints,
		RawRedPoints: redPoints, RawWhitePoints: whitePoints,
		RedHansoku: m.Score.RedHansoku, WhiteHansoku: m.Score.WhiteHansoku, Encho: m.Score.Encho,
		PaperVerified:       m.Result != nil && m.ResultEvent.Valid() && m.PaperVerifiedResult == m.ResultEvent,
		PaperVerifiedBy:     m.PaperVerifiedBy,
		PaperNote:           m.PaperVerifiedNote,
		InterruptedTakeover: m.InterruptedTakeover,
		OwnerGeneration:     eventRef(m.OwnerGeneration),
	}
	if m.Rules != nil {
		row.AllowDraw = m.Rules.Tie.AllowHikiwake
		row.DurationSeconds = m.Rules.DurationSeconds
		row.EnchoSeconds = m.Rules.Tie.EnchoSeconds
		row.EnchoLimit = m.Rules.Tie.EnchoLimit
		row.IpponToWin = m.Rules.IpponToWin
		kikenAward := m.Rules.KikenIppon
		row.KikenIppon = &kikenAward
	}
	if m.Outcome != nil {
		row.KikenCause = m.Outcome.Cause
		if m.Outcome.Affected == m.RedID {
			row.AffectedSide = "red"
		} else if m.Outcome.Affected == m.WhiteID {
			row.AffectedSide = "white"
		}
	}
	if m.Result != nil {
		row.OutcomeKind = m.Result.Kind
		row.Flags = m.Result.Flags
		row.Winner = outcomeSide(m, m.Outcome, m.Score)
		row.ScoreKnown = !m.Result.ScoreUnreported
		row.Revision = eventRef(m.ResultEvent)
		row.Marks = projectMarks(m, m.OfficialScorecard)
		if (m.Result.Kind == core.OutcomeFusen || m.Result.Kind == core.OutcomeKiken) && (!m.Result.ScoreUnreported || m.Result.Kind == core.OutcomeFusen) {
			row.RedPoints = m.Result.RedIppon
			row.WhitePoints = m.Result.WhiteIppon
			if m.Result.Kind == core.OutcomeFusen {
				row.ScoreKnown = true
			}
		}
	}
	confirmed := false
	for i, edit := range m.Corrections {
		if i == 0 && edit.Before.Outcome == nil {
			row.History = append(row.History, historyRow(m, "Before live edit", "", "", edit.Before))
		}
		label := "Edited live marks"
		if edit.Source == "swap" {
			label = "Swapped tasuki"
		}
		if edit.Before.Outcome != nil {
			if !confirmed {
				row.History = append(row.History, historyRow(m, "Confirmed", b.Initials, "", edit.Before))
				confirmed = true
			}
			if edit.After.Outcome == nil {
				label = "Result erased"
			} else {
				label = "Corrected result"
			}
		}
		row.History = append(row.History, historyRow(m, label, edit.Initials, edit.Note, edit.After))
	}
	if !confirmed && m.Result != nil {
		row.History = append(row.History, historyDTO{
			Action: "Confirmed", Winner: row.Winner, OutcomeKind: row.OutcomeKind, KikenCause: row.KikenCause, AffectedSide: row.AffectedSide,
			Initials: b.Initials, Marks: row.Marks, RedPoints: row.RedPoints, WhitePoints: row.WhitePoints, ScoreKnown: row.ScoreKnown,
		})
	}
	return row
}

func courtBouts(v session.View) []boutDTO {
	out := make([]boutDTO, 0, len(v.History)+len(v.ActiveBouts)+1)
	seen := make(map[string]bool)
	owned := make(map[core.EntityID]bool, len(v.Summary.Courts))
	for _, c := range v.Summary.Courts {
		if c.IsMine {
			owned[c.CourtID] = true
		}
	}
	if v.Summary.CourtID != "" {
		owned[v.Summary.CourtID] = true
	}
	addActive := func(b session.Bout) {
		if seen[b.ID] {
			return
		}
		seen[b.ID] = true
		dto := projectBout(b)
		dto.CourtID = string(b.Match.CourtID)
		dto.CourtName = v.Courts[b.Match.CourtID]
		if b.Match.InterruptedFromCourt != "" {
			dto.InterruptedFromCourt = v.Courts[b.Match.InterruptedFromCourt]
		}
		out = append(out, dto)
	}
	if v.Active != nil {
		addActive(*v.Active)
	}
	for _, c := range v.Summary.Courts {
		if !owned[c.CourtID] {
			continue
		}
		if b := v.ActiveBouts[c.CourtID]; b != nil {
			addActive(*b)
		}
	}
	for _, b := range v.History {
		dto := projectBout(b)
		dto.CourtID = string(b.Match.CourtID)
		dto.CourtName = v.Courts[b.Match.CourtID]
		out = append(out, dto)
	}
	return out
}

func toSideMarks(in []markDTO) []session.SideMark {
	out := make([]session.SideMark, len(in))
	for i, item := range in {
		out[i] = session.SideMark{Side: item.Side, Type: item.Type, Origin: item.Origin, Torikeshi: item.Torikeshi}
	}
	return out
}

func applyCourt(s *session.Service, id string, c courtCommand) (session.View, error) {
	var prev *core.EventID
	if c.Previous != nil {
		var parsed core.EventID
		if *c.Previous != "" {
			var err error
			parsed, err = core.ParseEventID(*c.Previous)
			if err != nil {
				return session.View{}, &session.Error{Code: session.CodeValidation, Message: "invalid event revision"}
			}
		}
		prev = &parsed
	}
	switch c.Action {
	case "start":
		return s.StartWithIDs(id, c.RequestID, c.Red, c.White, c.RedID, c.WhiteID)
	case "call":
		rotate := false
		if c.Rotate != nil {
			rotate = *c.Rotate
		}
		return s.StartScheduledWithOptions(id, c.RequestID, c.BoutID, c.RedID, c.WhiteID, rotate)
	case "mark":
		return s.MarkWithGuard(id, c.RequestID, c.BoutID, c.Side, c.Type, c.Initials, c.ExpectedCompetitorID, prev)
	case "encho":
		return s.StartEnchoWithGuard(id, c.RequestID, c.BoutID, c.Initials, prev)
	case "swap":
		return s.SwapSidesWithOptions(id, c.RequestID, c.BoutID, c.Initials, c.KeepMarksWithSide, prev)
	case "cancel-start":
		return s.CancelStart(id, c.RequestID, c.BoutID, c.Initials, c.Reason)
	case "void":
		if prev == nil || !prev.Valid() {
			return session.View{}, &session.Error{Code: session.CodeValidation, Message: "select the saved result to void"}
		}
		return s.VoidResult(id, c.RequestID, c.BoutID, c.Initials, c.Reason, *prev)
	case "verify-paper":
		refStr := c.ResultEvent
		if refStr == "" && c.Previous != nil {
			refStr = *c.Previous
		}
		resEvt, err := core.ParseEventID(refStr)
		if err != nil {
			return session.View{}, &session.Error{Code: session.CodeValidation, Message: "select the confirmed result to check against paper"}
		}
		return s.VerifyPaper(id, c.RequestID, c.BoutID, c.Initials, c.Reason, resEvt)
	case "undo":
		if prev == nil {
			return session.View{}, &session.Error{Code: session.CodeValidation, Message: "select the saved scorecard revision"}
		}
		target, err := core.ParseEventID(c.Target)
		if err != nil {
			return session.View{}, &session.Error{Code: session.CodeValidation, Message: "select the saved mark to undo"}
		}
		return s.UndoMark(id, c.RequestID, c.BoutID, c.Initials, c.Reason, target, *prev)
	case "edit-mark":
		if prev == nil {
			return session.View{}, &session.Error{Code: session.CodeValidation, Message: "select the saved scorecard revision"}
		}
		target, err := core.ParseEventID(c.Target)
		if err != nil {
			return session.View{}, &session.Error{Code: session.CodeValidation, Message: "select the saved mark to edit"}
		}
		return s.EditLiveMark(id, c.RequestID, c.BoutID, c.Initials, c.NewTarget, target, *prev)
	case "confirm":
		return s.Result(id, c.RequestID, c.BoutID, c.Winner, c.Initials, core.ResultPayload{}, nil, prev)
	case "paper", "correct":
		if c.Action == "correct" && (prev == nil || !prev.Valid()) {
			return session.View{}, &session.Error{Code: session.CodeValidation, Message: "select the saved result revision"}
		}
		p := core.ResultPayload{Source: "paper", Note: c.Reason}
		var sideMarks *[]session.SideMark
		if c.Marks != nil {
			if c.ScoreKnown != nil && !*c.ScoreKnown {
				return session.View{}, &session.Error{Code: session.CodeValidation, Message: "a score with marks must be reported"}
			}
			converted := toSideMarks(*c.Marks)
			sideMarks = &converted
		} else if c.ScoreKnown != nil && *c.ScoreKnown {
			if c.RedPoints == nil || c.WhitePoints == nil {
				return session.View{}, &session.Error{Code: session.CodeValidation, Message: "enter both score totals"}
			}
			p.Score = &core.BoutScore{RedIppon: *c.RedPoints, WhiteIppon: *c.WhitePoints}
		} else {
			p.ScoreUnreported = true
		}
		if c.Action == "correct" {
			return s.ResultWithSideMarks(id, c.RequestID, c.BoutID, c.Winner, c.Initials, p, sideMarks, prev, nil)
		}
		if c.RedID != "" || c.WhiteID != "" {
			return s.ScheduledPaperWithSideMarks(id, c.RequestID, c.BoutID, c.RedID, c.WhiteID, c.Winner, c.Initials, p, sideMarks)
		}
		return s.ResultWithSideMarks(id, c.RequestID, c.BoutID, c.Winner, c.Initials, p, sideMarks, nil, prev)
	default:
		return session.View{}, &session.Error{Code: session.CodeValidation, Message: fmt.Sprintf("unknown court action %q", c.Action)}
	}
}
