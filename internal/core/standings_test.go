package core

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

func poolTestState(ids ...EntityID) TournamentState {
	return TournamentState{
		Stages:    map[EntityID]Stage{"stage": {ID: "stage", Kind: RoundRobin, DivisionID: "division"}},
		Pools:     map[EntityID]Pool{"pool": {ID: "pool", StageID: "stage", CompetitorIDs: ids}},
		Divisions: map[EntityID]Division{"division": {ID: "division"}},
		Matches:   map[EntityID]Match{},
	}
}

func addPoolTestResult(s TournamentState, red, white, winner EntityID, redIppon, whiteIppon int) {
	id := red + "-" + white
	kind := OutcomePoints
	if winner == "" {
		kind = OutcomeHikiwake
	}
	rules := MatchRules{}
	rules.Tie.AllowHikiwake = true
	s.Matches[id] = Match{ID: id, StageID: "stage", PoolID: "pool", RedID: red, WhiteID: white, Rules: &rules, Result: &MatchResult{
		Kind: kind, Winner: winner, RedIppon: redIppon, WhiteIppon: whiteIppon,
	}}
}

func TestPoolOfFive(t *testing.T) {
	s := poolTestState("e", "b", "a", "c", "d")
	addPoolTestResult(s, "a", "b", "a", 1, 0)
	addPoolTestResult(s, "a", "c", "c", 0, 2)
	addPoolTestResult(s, "a", "d", "a", 2, 0)
	addPoolTestResult(s, "a", "e", "a", 2, 0)
	addPoolTestResult(s, "b", "c", "b", 2, 0)
	addPoolTestResult(s, "b", "d", "b", 2, 1)
	addPoolTestResult(s, "b", "e", "b", 0, 0)
	m := s.Matches["b-e"]
	m.Result.Kind = OutcomeHantei
	addPoolTestResult(s, "c", "d", "d", 0, 1)
	addPoolTestResult(s, "c", "e", "c", 2, 0)
	addPoolTestResult(s, "d", "e", "", 1, 1)
	s.Matches["void"] = Match{StageID: "stage", PoolID: "pool", RedID: "a", WhiteID: "e"}
	s.Pools["other"] = Pool{ID: "other", StageID: "stage", CompetitorIDs: []EntityID{"f", "g"}}
	s.Matches["other"] = Match{StageID: "stage", PoolID: "other", RedID: "g", WhiteID: "f", Result: &MatchResult{Kind: OutcomePoints, Winner: "g", RedIppon: 1}}
	other, err := s.PoolStandings("other")
	if err != nil || len(other) != 2 || other[0].CompetitorID != "g" || other[0].Wins != 1 {
		t.Fatalf("second pool: %+v, %v", other, err)
	}
	want, err := os.ReadFile("testdata/pool_of_five.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		slices.Reverse(s.Pools["pool"].CompetitorIDs)
		rows, err := s.PoolStandings("pool")
		if err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		got.WriteString("rank\tcompetitor\twins\tdraws\tlosses\tpoints\tippon_for\tippon_against\tplayoff\n")
		for _, r := range rows {
			fmt.Fprintf(&got, "%d\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%t\n", r.Rank, r.CompetitorID, r.Wins, r.Draws, r.Losses, r.Points, r.IpponFor, r.IpponAgainst, r.NeedsPlayoff)
		}
		if got.String() != string(want) {
			t.Fatalf("got standings:\n%s\nwant:\n%s", got.String(), want)
		}
	}
}

func TestPoolTiedGroupCriteria(t *testing.T) {
	for _, tc := range []struct {
		name    string
		order   []Tiebreak
		ids     string
		ranks   []int
		playoff bool
	}{
		{"two-way head-to-head", []Tiebreak{TiebreakIpponFor, TiebreakHeadToHead}, "bac", []int{1, 2, 3}, false},
		{"three-way skips head-to-head", []Tiebreak{TiebreakWins, TiebreakHeadToHead, TiebreakIpponFor}, "abc", []int{1, 1, 3}, false},
		{"playoff preserves group", []Tiebreak{TiebreakWins, TiebreakPlayoff}, "abc", []int{1, 1, 1}, true},
		{"conceded ascending", []Tiebreak{TiebreakIpponAgainst}, "abc", []int{1, 2, 2}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := poolTestState("c", "b", "a")
			addPoolTestResult(s, "a", "b", "b", 1, 2)
			addPoolTestResult(s, "a", "c", "a", 2, 0)
			addPoolTestResult(s, "b", "c", "c", 1, 2)
			s.Divisions["division"] = Division{PoolRules: PoolRules{TiebreakOrder: tc.order}}
			rows, err := s.PoolStandings("pool")
			if err != nil {
				t.Fatal(err)
			}
			for i, r := range rows {
				if string(r.CompetitorID) != tc.ids[i:i+1] || r.Rank != tc.ranks[i] || r.NeedsPlayoff != tc.playoff {
					t.Fatalf("got rows %+v", rows)
				}
			}
		})
	}
}

func TestPoolDrawWeights(t *testing.T) {
	s := poolTestState("a", "b", "c")
	addPoolTestResult(s, "a", "b", "", 1, 1)
	addPoolTestResult(s, "a", "c", "c", 0, 1)
	for _, tc := range []struct {
		allow           bool
		win, draw, want int
	}{{true, 3, 4, 4}, {false, 3, 4, 0}, {true, 1, 0, 0}} {
		s.Matches["a-b"].Rules.Tie.AllowHikiwake = tc.allow
		s.Divisions["division"] = Division{PoolRules: PoolRules{WinPoints: &tc.win, DrawPoints: &tc.draw}}
		rows, err := s.PoolStandings("pool")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.CompetitorID == "c" && r.Points != tc.win || r.CompetitorID != "c" && (r.Draws != 1 || r.Points != tc.want) {
				t.Fatalf("%+v: %+v", tc, rows)
			}
		}
	}
}

func TestPoolUnresolvedPointsArePending(t *testing.T) {
	s := poolTestState("a", "b")
	addPoolTestResult(s, "a", "b", "", 1, 1)
	s.Matches["a-b"].Result.Kind = OutcomePoints
	rows, err := s.PoolStandings("pool")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Wins+r.Draws+r.Losses+r.Points+r.IpponFor+r.IpponAgainst != 0 || r.NeedsPlayoff || r.Rank != 1 {
			t.Fatalf("pending decision changed standings: %+v", r)
		}
	}
}

func TestPoolRepeatedHeadToHead(t *testing.T) {
	s := poolTestState("a", "b")
	s.Divisions["division"] = Division{PoolRules: PoolRules{TiebreakOrder: []Tiebreak{TiebreakHeadToHead, TiebreakPlayoff}}}
	addPoolTestResult(s, "a", "b", "a", 1, 0)
	addPoolTestResult(s, "b", "a", "b", 2, 0)
	rows, err := s.PoolStandings("pool")
	if err != nil {
		t.Fatal(err)
	}
	if !rows[0].NeedsPlayoff || !rows[1].NeedsPlayoff {
		t.Fatalf("split decisions: %+v", rows)
	}
	s.Matches["extra"] = s.Matches["b-a"]
	rows, err = s.PoolStandings("pool")
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].CompetitorID != "b" || rows[0].Rank != 1 || rows[1].Rank != 2 {
		t.Fatalf("deciding bout: %+v", rows)
	}
}

func TestPoolRulesValidation(t *testing.T) {
	negative := -1
	for _, r := range []PoolRules{
		{WinPoints: &negative},
		{DrawPoints: &negative},
		{TiebreakOrder: []Tiebreak{"unknown"}},
		{TiebreakOrder: []Tiebreak{TiebreakWins, TiebreakWins}},
		{TiebreakOrder: []Tiebreak{TiebreakPlayoff, TiebreakWins}},
	} {
		if r.Validate() == nil {
			t.Fatalf("accepted invalid rules %+v", r)
		}
	}
}

func TestPoolTotalsOverflow(t *testing.T) {
	for _, tc := range []struct {
		name          string
		ippon, weight int
	}{{"ippon", math.MaxInt, 1}, {"points", 1, math.MaxInt}} {
		t.Run(tc.name, func(t *testing.T) {
			s := poolTestState("a", "b", "c")
			s.Divisions["division"] = Division{PoolRules: PoolRules{WinPoints: &tc.weight}}
			addPoolTestResult(s, "a", "b", "a", tc.ippon, 0)
			addPoolTestResult(s, "a", "c", "a", 1, 0)
			if _, err := s.PoolStandings("pool"); err == nil {
				t.Fatal("overflow was accepted")
			}
		})
	}
}

func TestUnreportedScoresOnlyBlockIpponTiebreak(t *testing.T) {
	s := poolTestState("a", "b", "c")
	addPoolTestResult(s, "a", "b", "a", 0, 0)
	s.Matches["a-b"].Result.ScoreUnreported = true
	addPoolTestResult(s, "a", "c", "a", 1, 0)
	addPoolTestResult(s, "b", "c", "b", 1, 0)
	rows, err := s.PoolStandings("pool")
	if err != nil || rows[0].NeedsScore || rows[0].Rank != 1 || !rows[0].ScoreUnreported {
		t.Fatalf("decided by wins: %+v %v", rows, err)
	}
	addPoolTestResult(s, "a", "c", "c", 0, 2)
	rows, err = s.PoolStandings("pool")
	for _, row := range rows {
		if err != nil || !row.NeedsScore || row.Rank != 1 || row.NeedsPlayoff {
			t.Fatalf("ippon tiebreak: %+v %v", rows, err)
		}
	}
}
