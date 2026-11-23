package core

import "encoding/json"

// TournamentSnapshot returns an independent public read model. Check-in and
// withdrawal belong to events separate from registration and are deliberately
// excluded from a Competitor's registration JSON.
func (r *WriteReducer) TournamentSnapshot() (TournamentState, error) {
	var snapshot TournamentState
	data, err := json.Marshal(r.tournament)
	if err != nil {
		return snapshot, err
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return snapshot, err
	}
	for id, c := range snapshot.Competitors {
		original := r.tournament.Competitors[id]
		c.Withdrawn = original.Withdrawn
		c.CheckedIn = original.CheckedIn
		snapshot.Competitors[id] = c
	}
	return snapshot, nil
}
