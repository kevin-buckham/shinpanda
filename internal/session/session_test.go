package session

import (
	"errors"
	"github.com/kevin-buckham/shinpanda/internal/core"
	"os"
	"path/filepath"
	"testing"
)

func TestRestartPractice(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Create("create", "Evening practice")
	if err != nil {
		t.Fatal(err)
	}
	id := v.ID
	v, err = s.Start(id, "start", "River", "River")
	if err != nil {
		t.Fatal(err)
	}
	if v.Active.Match.Rules.DurationSeconds != 120 {
		t.Fatalf("free bout duration = %d", v.Active.Match.Rules.DurationSeconds)
	}
	b := v.Active.ID
	if v.Active.Match.RedID == v.Active.Match.WhiteID {
		t.Fatal("same-name entrants share an identity")
	}
	if _, err = s.Mark(id, "point", b, "red", "men", "AB"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Mark(id, "point", b, "red", "men", "AB")
	if err != nil || len(v.Active.Match.Scorecard) != 1 {
		t.Fatalf("retry %+v %v", v, err)
	}
	v, err = s.Confirm(id, "end", b, "red", "CD")
	if err != nil || v.Completed != 1 {
		t.Fatalf("end %+v %v", v, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err = s.Create("second", "Morning practice"); err != nil {
		t.Fatal(err)
	}
	v, err = s.Get(id)
	if err != nil || len(v.History) != 1 || v.History[0].Initials != "CD" {
		t.Fatalf("continue %+v %v", v, err)
	}
}

func TestPaperRowDuringAnotherBout(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := s.Create("s", "Practice")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "register", "roster", "", PreparationCommand{Group: "Juniors", Names: []string{"Luma", "Tavi", "Aster", "Rin"}})
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Juniors", Format: "round-robin"})
	if err != nil {
		t.Fatal(err)
	}
	live, paper := v.Queue[0], v.Queue[1]
	_, err = s.StartScheduled(v.ID, "start", string(live.ID), string(live.RedID), string(live.WhiteID))
	if err != nil {
		t.Fatal(err)
	}
	p := core.ResultPayload{Source: "paper", ScoreUnreported: true}
	if _, err := s.ScheduledPaper(v.ID, "paper", string(paper.ID), string(paper.WhiteID), string(paper.RedID), "red", "AB", p); err == nil {
		t.Fatal("stale contestants accepted")
	}
	save := func() (View, error) {
		return s.ScheduledPaper(v.ID, "paper", string(paper.ID), string(paper.RedID), string(paper.WhiteID), "red", "AB", p)
	}
	v, err = save()
	if err != nil {
		t.Fatal(err)
	}
	if v.Active.ID != string(live.ID) || len(v.History) != 1 || v.History[0].Match.Started || !v.History[0].Match.Result.ScoreUnreported {
		t.Fatalf("paper save changed court: %+v", v)
	}
	v, err = save()
	if err != nil || len(v.History) != 1 {
		t.Fatalf("paper retry: %v", err)
	}
	m := v.History[0].Match
	v, err = s.Correct(v.ID, "correction", string(paper.ID), "white", "CD", &core.BoutScore{WhiteIppon: 1}, nil, m.ResultEvent)
	if err != nil || v.History[0].Match.Result.Winner != paper.WhiteID || v.History[0].Initials != "AB" || v.History[0].LatestInitials != "CD" {
		t.Fatalf("paper correction %+v: %v", v, err)
	}
}

func TestTwoDesksRetryAndCorrectTheDisplayedCard(t *testing.T) {
	dir := t.TempDir()
	open := func() *Service {
		t.Helper()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	first, second := open(), open()
	v, err := first.Create("create", "Practice")
	if err != nil {
		t.Fatal(err)
	}
	v, err = first.Start(v.ID, "pair", "River", "Aster")
	if err != nil {
		t.Fatal(err)
	}
	id, bout := v.ID, v.Active.ID
	firstMark, err := first.Mark(id, "men", bout, "red", "men", "AB")
	if err != nil {
		t.Fatal(err)
	}
	target := firstMark.Active.Match.ScorecardEvent
	next, err := second.Mark(id, "hansoku", bout, "white", "hansoku", "CD")
	if err != nil {
		t.Fatal(err)
	}
	current := next.Active.Match.ScorecardEvent
	if _, err = first.Result(id, "end", bout, "red", "AB", core.ResultPayload{}, nil, &target); err == nil {
		t.Fatal("confirmed a stale scorecard")
	}
	if _, err = first.Undo(id, "undo", bout, "AB", target, target); err == nil {
		t.Fatal("undid a mark on a stale scorecard")
	}
	undo := func() (View, error) { return first.UndoMark(id, "undo", bout, "AB", "torikeshi", target, current) }
	for range 2 {
		v, err = undo()
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Active.Match.Corrections) != 1 || !v.Active.Match.Scorecard[0].Torikeshi || v.Active.Match.LiveScore.RedIppon != 0 {
			t.Fatalf("bad correction: %+v", v.Active.Match)
		}
	}
	if _, err := second.Start(id, "other", "Mira", "Sol"); err == nil {
		t.Fatal("second desk started another bout")
	}
	if _, err := second.Mark(id, "men", bout, "white", "kote", "AB"); err == nil {
		t.Fatal("retry changed the signed intent")
	}
}

func TestMissingExistingLogCannotResetTheSession(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Create("create", "Evening")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, v.ID+".sqlite")
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := s.Get(v.ID); err == nil {
		t.Fatal("silently replaced a missing log")
	}
	fresh, err := s.Create("healthy-session", "Another practice")
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != 2 || list[0].ID != fresh.ID || list[0].Unavailable != "" || list[1].ID != v.ID || list[1].Unavailable == "" {
		t.Fatalf("welcome lost healthy sessions: %+v, %v", list, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created a replacement: %v", err)
	}
}

func TestUnavailabilityNeedsAnExplicitForfeitDecision(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := s.Create("s", "Practice")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "register", "roster", "", PreparationCommand{Group: "Juniors", Names: []string{"Aster", "Rin"}})
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Juniors", Format: "round-robin"})
	if err != nil {
		t.Fatal(err)
	}
	row := v.Queue[0]
	v, err = s.Prepare(v.ID, "edit", "absent", row.White, PreparationCommand{EntrantID: row.WhiteID, Group: "Juniors", Status: "waiting"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Completed != 0 || v.Queue[0].Ready {
		t.Fatalf("unexpected absence state %+v", v.Queue[0])
	}
	p := core.ResultPayload{Source: "paper", ScoreUnreported: true}
	if _, err := s.ScheduledPaper(v.ID, "decision", string(row.ID), string(row.RedID), string(row.WhiteID), "red", "AB", p); err == nil {
		t.Fatal("normal paper action bypassed readiness")
	}
	v, err = s.ScheduledPaper(v.ID, "decision", string(row.ID), string(row.RedID), string(row.WhiteID), "red-fusen", "AB", p)
	if err != nil {
		t.Fatal(err)
	}
	if m := v.History[0].Match; m.Outcome.Kind != core.OutcomeFusen || m.Result.Winner != row.RedID || m.Outcome.Affected != row.WhiteID {
		t.Fatalf("invalid forfeit %+v", m)
	}
}
