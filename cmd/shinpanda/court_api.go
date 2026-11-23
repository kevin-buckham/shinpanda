package main

import (
	"errors"
	"fmt"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
)

type courtCommand struct {
	Action      string
	RequestID   string
	BoutID      string
	Red         string
	White       string
	RedID       string
	WhiteID     string
	Side        string
	Type        string
	Winner      string
	Initials    string
	Reason      string
	Target      string
	Previous    *string
	ScoreKnown  *bool
	RedPoints   *int
	WhitePoints *int
	Marks       *[]markDTO
}
type markDTO struct {
	Side      string `json:"side"`
	Type      string `json:"type"`
	Origin    string `json:"origin,omitempty"`
	Torikeshi bool   `json:"torikeshi,omitempty"`
}
type historyDTO struct {
	RedPoints   int       `json:"redPoints"`
	WhitePoints int       `json:"whitePoints"`
	ScoreKnown  bool      `json:"scoreKnown"`
	Action      string    `json:"action"`
	Winner      string    `json:"winner,omitempty"`
	Initials    string    `json:"initials"`
	Reason      string    `json:"reason,omitempty"`
	Marks       []markDTO `json:"marks"`
}
type boutDTO struct {
	AllowDraw       bool             `json:"allowDraw"`
	EnchoSeconds    int              `json:"enchoSeconds"`
	EnchoLimit      int              `json:"enchoLimit"`
	IpponToWin      int              `json:"ipponToWin"`
	OutcomeKind     core.OutcomeKind `json:"outcomeKind,omitempty"`
	DurationSeconds int              `json:"durationSeconds"`
	LatestInitials  string           `json:"latestInitials,omitempty"`
	Flags           []string         `json:"flags,omitempty"`
	ID              string           `json:"id"`
	Red             string           `json:"red"`
	White           string           `json:"white"`
	RedPoints       int              `json:"redPoints"`
	WhitePoints     int              `json:"whitePoints"`
	Marks           []markDTO        `json:"marks"`
	Winner          string           `json:"winner"`
	Initials        string           `json:"initials"`
	ScoreKnown      bool             `json:"scoreKnown"`
	Revision        string           `json:"revision"`
	History         []historyDTO     `json:"history"`
}

func eventRef(id core.EventID) string {
	if id.Valid() {
		return id.String()
	}
	return ""
}
func projectMarks(m core.Match, marks []core.ScoreMark) []markDTO {
	out := make([]markDTO, 0, len(marks))
	for _, mark := range marks {
		side := "red"
		if mark.CompetitorID == m.WhiteID {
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
func historyRow(m core.Match, action, initials, reason string, r core.ScoreRevision) historyDTO {
	return historyDTO{Action: action, Initials: initials, Reason: reason, Winner: outcomeSide(m, r.Outcome, r.Score),
		RedPoints: r.Score.RedIppon + r.Score.WhiteHansoku/2, WhitePoints: r.Score.WhiteIppon + r.Score.RedHansoku/2,
		ScoreKnown: !r.ScoreUnreported, Marks: projectMarks(m, r.Marks)}
}
func projectBout(b session.Bout) boutDTO {
	m := b.Match
	row := boutDTO{ID: b.ID, Red: b.Red, White: b.White, Initials: b.Initials, LatestInitials: b.LatestInitials, ScoreKnown: true, Revision: eventRef(m.ScorecardEvent), Marks: projectMarks(m, m.Scorecard),
		RedPoints: m.Score.RedIppon + m.Score.WhiteHansoku/2, WhitePoints: m.Score.WhiteIppon + m.Score.RedHansoku/2}
	if m.Rules != nil {
		row.AllowDraw = m.Rules.Tie.AllowHikiwake
		row.DurationSeconds = m.Rules.DurationSeconds
		row.EnchoSeconds = m.Rules.Tie.EnchoSeconds
		row.EnchoLimit = m.Rules.Tie.EnchoLimit
		row.IpponToWin = m.Rules.IpponToWin
	}
	if m.Result != nil {
		row.OutcomeKind = m.Result.Kind
		row.Flags = m.Result.Flags
		row.Winner = outcomeSide(m, m.Outcome, m.Score)
		row.ScoreKnown = !m.Result.ScoreUnreported
		row.Revision = eventRef(m.ResultEvent)
		row.Marks = projectMarks(m, m.OfficialScorecard)
	}
	confirmed := false
	for i, edit := range m.Corrections {
		if i == 0 && edit.Before.Outcome == nil {
			row.History = append(row.History, historyRow(m, "Before live edit", "", "", edit.Before))
		}
		label := "Edited live marks"
		if edit.Before.Outcome != nil {
			if !confirmed {
				row.History = append(row.History, historyRow(m, "Confirmed", b.Initials, "", edit.Before))
				confirmed = true
			}
			label = "Corrected result"
		}
		row.History = append(row.History, historyRow(m, label, edit.Initials, edit.Note, edit.After))
	}
	if !confirmed && m.Result != nil {
		row.History = append(row.History, historyDTO{Action: "Confirmed", Winner: row.Winner, Initials: b.Initials, Marks: row.Marks, RedPoints: row.RedPoints, WhitePoints: row.WhitePoints, ScoreKnown: row.ScoreKnown})
	}
	return row
}
func courtBouts(v session.View) []boutDTO {
	out := make([]boutDTO, 0, len(v.History)+1)
	if v.Active != nil {
		out = append(out, projectBout(*v.Active))
	}
	for _, b := range v.History {
		out = append(out, projectBout(b))
	}
	return out
}

func applyCourt(s *session.Service, id string, c courtCommand) (session.View, error) {
	switch c.Action {
	case "start":
		return s.StartWithIDs(id, c.RequestID, c.Red, c.White, c.RedID, c.WhiteID)
	case "call":
		return s.StartScheduled(id, c.RequestID, c.BoutID, c.RedID, c.WhiteID)
	case "mark":
		return s.Mark(id, c.RequestID, c.BoutID, c.Side, c.Type, c.Initials)
	}
	var prev *core.EventID
	if c.Previous != nil {
		var parsed core.EventID
		if *c.Previous != "" {
			var err error
			parsed, err = core.ParseEventID(*c.Previous)
			if err != nil {
				return session.View{}, err
			}
		}
		prev = &parsed
	}
	switch c.Action {
	case "undo":
		if prev == nil {
			return session.View{}, errors.New("select the saved scorecard revision")
		}
		target, err := core.ParseEventID(c.Target)
		if err != nil {
			return session.View{}, err
		}
		return s.UndoMark(id, c.RequestID, c.BoutID, c.Initials, c.Reason, target, *prev)
	case "confirm":
		return s.Result(id, c.RequestID, c.BoutID, c.Winner, c.Initials, core.ResultPayload{}, nil, prev)
	case "paper", "correct":
		if c.Action == "correct" && (prev == nil || !prev.Valid()) {
			return session.View{}, errors.New("select the saved result revision")
		}
		p := core.ResultPayload{Source: "paper", Note: c.Reason}
		if c.Marks != nil {
			if c.ScoreKnown != nil && !*c.ScoreKnown {
				return session.View{}, errors.New("a score with marks must be reported")
			}
			var m core.Match
			if c.Action == "paper" && (c.RedID != "" || c.WhiteID != "") {
				m = core.Match{ID: core.EntityID(c.BoutID), RedID: core.EntityID(c.RedID), WhiteID: core.EntityID(c.WhiteID)}
			} else {
				v, err := s.Get(id)
				if err != nil {
					return session.View{}, err
				}

				if v.Active != nil && v.Active.ID == c.BoutID {
					m = v.Active.Match
				} else {
					for _, b := range v.History {
						if b.ID == c.BoutID {
							m = b.Match
							break
						}
					}
				}
			}
			if m.ID == "" {
				return session.View{}, errors.New("unknown bout")
			}
			marks, err := paperMarks(m, *c.Marks)
			if err != nil {
				return session.View{}, err
			}
			p.Scorecard = &marks
		} else if c.ScoreKnown != nil && *c.ScoreKnown {
			if c.RedPoints == nil || c.WhitePoints == nil {
				return session.View{}, errors.New("enter both score totals")
			}
			p.Score = &core.BoutScore{RedIppon: *c.RedPoints, WhiteIppon: *c.WhitePoints}
		} else {
			p.ScoreUnreported = true
		}
		if c.Action == "correct" {
			return s.Result(id, c.RequestID, c.BoutID, c.Winner, c.Initials, p, prev, nil)
		}
		if c.RedID != "" || c.WhiteID != "" {
			return s.ScheduledPaper(id, c.RequestID, c.BoutID, c.RedID, c.WhiteID, c.Winner, c.Initials, p)
		}
		return s.Result(id, c.RequestID, c.BoutID, c.Winner, c.Initials, p, nil, prev)
	default:
		return session.View{}, fmt.Errorf("unknown court action %q", c.Action)
	}
}
func paperMarks(m core.Match, in []markDTO) ([]core.ScoreMark, error) {
	marks := make([]core.ScoreMark, 0, len(in))
	for _, entry := range in {
		mark := core.ScoreMark{Target: entry.Type, Torikeshi: entry.Torikeshi, Kind: core.PointAwarded}
		switch entry.Side {
		case "red":
			mark.CompetitorID = m.RedID
		case "white":
			mark.CompetitorID = m.WhiteID
		default:
			return nil, errors.New("choose red or white")
		}
		switch entry.Type {
		case "men", "kote", "do", "tsuki":
		case "hansoku":
			mark.Kind = core.HansokuGiven
			mark.Target = ""
		default:
			return nil, errors.New("unknown paper mark")
		}
		if entry.Origin != "" {
			origin, err := core.ParseEventID(entry.Origin)
			if err != nil {
				return nil, err
			}
			mark.Origin = origin
		}
		marks = append(marks, mark)
	}
	return marks, nil
}
