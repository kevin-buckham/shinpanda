package session

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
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
	// Live start still blocks an away competitor, while paper entry records reality
	// (including both forfeit and actual played outcomes if the competitor returned).
	if _, err := s.StartScheduled(v.ID, "live-absent", string(row.ID), string(row.RedID), string(row.WhiteID)); err == nil {
		t.Fatal("live start bypassed absence readiness")
	}
	v, err = s.ScheduledPaper(v.ID, "decision", string(row.ID), string(row.RedID), string(row.WhiteID), "red-fusen", "AB", p)
	if err != nil {
		t.Fatal(err)
	}
	if m := v.History[0].Match; m.Outcome.Kind != core.OutcomeFusen || m.Result.Winner != row.RedID || m.Outcome.Affected != row.WhiteID {
		t.Fatalf("invalid forfeit %+v", m)
	}
}

func TestGetIsReadOnlyAndListBoundsOpenLogs(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	var firstID string
	for i := range maxCachedLogs + 4 {
		v, err := s.Create(fmt.Sprintf("req-%d", i), fmt.Sprintf("Session %d", i))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstID = v.ID
		}
	}
	// Verify Get does not mutate the event log revision.
	if _, err := s.Get(firstID); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	revBefore, err := s.logs[firstID].db.Revision()
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(firstID); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	revAfter, err := s.logs[firstID].db.Revision()
	s.mu.Unlock()
	if err != nil || revBefore != revAfter {
		t.Fatalf("GET mutated revision: before=%d after=%d err=%v", revBefore, revAfter, err)
	}

	// Reopen cleanly so s.logs is empty, then List all sessions and ensure FDs aren't leaked.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != maxCachedLogs+4 {
		t.Fatalf("list len=%d err=%v", len(list), err)
	}
	s.mu.Lock()
	openCount := len(s.logs)
	s.mu.Unlock()
	if openCount != 0 {
		t.Fatalf("List() leaked %d open session DBs in cache", openCount)
	}
	// Touching every session via Get should stay bounded by maxCachedLogs.
	for _, item := range list {
		if _, err := s.Get(item.ID); err != nil {
			t.Fatal(err)
		}
	}
	s.mu.Lock()
	openCount = len(s.logs)
	s.mu.Unlock()
	if openCount > maxCachedLogs {
		t.Fatalf("open session count %d exceeded cap %d", openCount, maxCachedLogs)
	}
}

func TestMultiCourtActiveBoutsAndHLCOrderingAndDistinctDeviceID(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	v, err := s.Create("multi", "Multi-court")
	if err != nil {
		t.Fatal(err)
	}
	id := v.ID
	if _, err := s.Start(id, "court-a-bout", "Red A", "White A"); err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	l := s.logs[id]
	if string(l.device) == id {
		s.mu.Unlock()
		t.Fatal("writer DeviceID must be distinct from tournament/session ID")
	}
	// Define a second court with its own enrolled device and append an active bout on Court B.
	pubB, privB, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	devB := core.DerivedDeviceID(pubB)
	if err := l.db.Enroll(devB, pubB); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	courtB := stable(id, "court-b")
	redB, whiteB, matchB := stable(id, "red-b"), stable(id, "white-b"), stable(id, "match-b")
	if err := l.writeBatch([]store.WriteRequest{
		{ID: "mc/enrollB", Draft: store.EventDraft{Type: core.DeviceEnrolled, Payload: core.DeviceEnrollmentPayload{DeviceID: devB, PublicKey: pubB, Name: "Court B Laptop", Role: core.RoleCourt}}},
		{ID: "mc/courtB", Draft: store.EventDraft{Type: core.CourtDefined, Payload: core.Court{ID: courtB, Name: "Court B", DeviceID: devB}}},
		{ID: "mc/redB", Draft: store.EventDraft{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: redB, DivisionGroup: "Adults", Name: core.Name{Full: "Red B", Nafuda: "Red B"}}}},
		{ID: "mc/whiteB", Draft: store.EventDraft{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: whiteB, DivisionGroup: "Adults", Name: core.Name{Full: "White B", Nafuda: "White B"}}}},
		{ID: "mc/matchB", Draft: store.EventDraft{Type: core.MatchDefined, Payload: core.MatchDefinition{ID: matchB, StageID: stable(id, "stage"), CourtID: courtB, Round: 1, RedID: redB, WhiteID: whiteB}}},
	}); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	stNow, err := l.state()
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	maxHLC, err := l.db.MaxHLC()
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	authorB := core.NewAuthor(devB, privB, 0, core.NewClock(maxHLC))
	startedPayload, err := stNow.PrepareMatchPayload(core.MatchStarted, struct {
		core.MatchRef
		core.BoutParticipants
	}{core.MatchRef{MatchID: matchB}, core.BoutParticipants{RedID: redB, WhiteID: whiteB}}, "KB", nil)
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	startedB, err := authorB.New(core.MatchStarted, startedPayload, "KB", nil, maxHLC.Wall+50)
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	if _, err := l.db.Append(startedB); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	s.mu.Unlock()

	// Get and List must succeed even while Court B has a concurrent active bout!
	got, err := s.Get(id)
	if err != nil {
		t.Fatalf("Get failed with concurrent second-court bout: %v", err)
	}
	if got.Active == nil || got.Active.Red != "Red A" {
		t.Fatalf("expected Court A active bout, got %+v", got.Active)
	}
	// Confirm Court A first (high Seq on devA), then append a later result on Court B (Seq=2 on devB, higher HLC).
	got, err = s.Confirm(id, "end-a", got.Active.ID, "red", "AA")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	maxHLC, err = l.db.MaxHLC()
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	stNow, err = l.state()
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	authorB = core.NewAuthor(devB, privB, 1, core.NewClock(maxHLC))
	endedPayload, err := stNow.PrepareMatchPayload(core.MatchEnded, core.ResultPayload{MatchID: matchB, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints, Winner: redB}, Score: &core.BoutScore{RedIppon: 2}}, "BB", nil)
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	endedB, err := authorB.New(core.MatchEnded, endedPayload, "BB", nil, maxHLC.Wall+50)
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	if _, err := l.db.Append(endedB); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	s.mu.Unlock()

	got, err = s.Get(id)
	if err != nil || len(got.History) != 2 {
		t.Fatalf("history len=%d err=%v", len(got.History), err)
	}
	if got.History[0].Initials != "AA" || got.History[1].Initials != "BB" {
		t.Fatalf("expected HLC history order [AA, BB], got [%s, %s]", got.History[0].Initials, got.History[1].Initials)
	}
}

func TestUndoMarkCanonicalizesReasonAndSafeDatePrefix(t *testing.T) {
	if datePrefix("") != "" || datePrefix("2026") != "2026" || datePrefix("2026-12-15T10:00:00Z") != "2026-12-15" {
		t.Fatal("unexpected datePrefix behavior")
	}
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	v, err := s.Create("u", "Undo test")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Start(v.ID, "b1", "Red", "White")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Mark(v.ID, "m1", v.Active.ID, "red", "men", "AB")
	if err != nil {
		t.Fatal(err)
	}
	target := v.Active.Match.ScorecardEvent
	v, err = s.UndoMark(v.ID, "u1", v.Active.ID, "AB", "Torikeshi (referee cancelled point)", target, target)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Active.Match.Corrections[0].Note; got != "torikeshi" {
		t.Fatalf("expected canonical undo code 'torikeshi', got %q", got)
	}
}

func TestCourtIDPrefersDeviceOwnedCourtOverDefault(t *testing.T) {
	l := &local{id: "00000000-0000-4000-8000-000000000001", device: "court-b-device"}
	courtA := stable(l.id, "court")
	courtB := stable(l.id, "court-b")
	st := core.TournamentState{
		Courts: map[core.EntityID]core.Court{
			courtA: {ID: courtA, Name: "Court A", DeviceID: "court-a-device"},
			courtB: {ID: courtB, Name: "Court B", DeviceID: "court-b-device"},
		},
	}
	if got := l.courtID(st); got != courtB {
		t.Fatalf("courtID() = %s, want Court B (%s)", got, courtB)
	}
}

func TestPreparationRetriesIdempotentAfterStateChanges(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	v, err := s.Create("retry-session", "Retry test")
	if err != nil {
		t.Fatal(err)
	}
	id := v.ID

	// 1. division-format on a brand-new division: identical retry must succeed, conflicting format must fail.
	fmtCmd := PreparationCommand{Group: "Novice", Format: "single"}
	if _, err = s.Prepare(id, "division-format", "fmt-novice", "", fmtCmd); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "division-format", "fmt-novice", "", fmtCmd); err != nil {
		t.Fatalf("identical division-format retry failed: %v", err)
	}
	if _, err = s.Prepare(id, "division-format", "fmt-novice", "", PreparationCommand{Group: "Novice", Format: "round-robin"}); err == nil {
		t.Fatal("conflicting division-format retry accepted")
	}

	// 2. division on a brand-new division: identical retry must succeed.
	divCmd := PreparationCommand{Group: "Open", Minutes: 4}
	if _, err = s.Prepare(id, "division", "div-open", "", divCmd); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "division", "div-open", "", divCmd); err != nil {
		t.Fatalf("identical new-division retry failed: %v", err)
	}

	// 3. division update on an existing division: identical retry must succeed even after prepareDraw adds TiePolicy.
	if _, err = s.Prepare(id, "division", "div-juniors-3", "", PreparationCommand{Group: "Juniors", Minutes: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "register", "reg-juniors", "", PreparationCommand{Group: "Juniors", Names: []string{"A", "B", "C"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "prepare", "draw-juniors", "", PreparationCommand{Group: "Juniors", Format: "round-robin"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "division", "div-juniors-3", "", PreparationCommand{Group: "Juniors", Minutes: 3}); err != nil {
		t.Fatalf("division retry after prepareDraw failed: %v", err)
	}
	// 4. prepareDraw auto-entrant retry after another entrant registers must succeed; conflicting format must fail.
	if _, err = s.Prepare(id, "register", "reg-late", "", PreparationCommand{Group: "Juniors", Names: []string{"D"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "prepare", "draw-juniors", "", PreparationCommand{Group: "Juniors", Format: "round-robin"}); err != nil {
		t.Fatalf("prepareDraw retry after late registration failed: %v", err)
	}
	if _, err = s.Prepare(id, "prepare", "draw-juniors", "", PreparationCommand{Group: "Juniors", Format: "single"}); err == nil {
		t.Fatal("conflicting prepareDraw retry accepted")
	}

	// 5. editCompetitor rejects reserved team names and supports retry after intervening edit.
	v, err = s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	p := v.Roster[0]
	if _, err = s.Prepare(id, "edit", "bad-team", p.Name, PreparationCommand{EntrantID: p.ID, Group: "Team 1", Status: "ready"}); err == nil {
		t.Fatal("editCompetitor allowed reserved Team 1 division")
	}
	editCmd := PreparationCommand{EntrantID: p.ID, Group: "Adults", Status: "ready"}
	if _, err = s.Prepare(id, "edit", "edit-1", "Alpha One", editCmd); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "edit", "edit-2", "Alpha Two", editCmd); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(id, "edit", "edit-1", "Alpha One", editCmd); err != nil {
		t.Fatalf("editCompetitor retry after intervening edit failed: %v", err)
	}

	// 6. ClassifyError never leaks raw storage error strings on CodeInternal.
	code, msg := ClassifyError(errors.New("sqlite busy: disk I/O error"))
	if code != CodeInternal || msg == "" || msg == "sqlite busy: disk I/O error" {
		t.Fatalf("ClassifyError leaked internal error: code=%s msg=%q", code, msg)
	}
}
