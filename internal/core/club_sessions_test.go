package core

import "testing"

func TestMemberAcrossIndependentSessionLogs(t *testing.T) {
	const (
		clubID   EntityID = "00000000-0000-4000-8000-000000000001"
		memberID EntityID = "00000000-0000-4000-8000-000000000002"
	)
	newEnrollment := func(device DeviceID, seed byte) (*Log, *Author) {
		key, public := logTestKey(seed)
		return NewLog(KeyRing{device: public}), NewAuthor(device, key, 0, NewClock(HLC{}))
	}
	appendSigned := func(log *Log, author *Author, typ EventType, payload any) Event {
		t.Helper()
		event, err := author.New(typ, payload, "", nil, 100)
		if err != nil {
			t.Fatal(err)
		}
		requireLogAdd(t, log, event, Added)
		return event
	}
	club, organizer := newEnrollment("club-main", 1)
	clubCreated := appendSigned(club, organizer, ClubCreated, Club{ID: clubID, Name: "Heron Club"})
	name := Name{Full: "ルマ", Nafuda: "Luma", Romanized: "Luma"}
	appendSigned(club, organizer, ClubMemberDefined, ClubMember{ID: memberID, Name: name, Level: "beginner"})
	for i, day := range []struct {
		device                 DeviceID
		tournament, competitor EntityID
	}{
		{"day-one", "00000000-0000-4000-8000-000000000003", "00000000-0000-4000-8000-000000000004"},
		{"day-two", "00000000-0000-4000-8000-000000000005", "00000000-0000-4000-8000-000000000006"},
	} {
		session, main := newEnrollment(day.device, byte(i+2))
		created := appendSigned(session, main, TournamentCreated, Tournament{ID: day.tournament, ClubID: clubID, Name: "Practice"})
		if created.ID.Seq != 1 || created.ID == clubCreated.ID {
			t.Fatalf("first session event ID = %v, first club event ID = %v", created.ID, clubCreated.ID)
		}
		appendSigned(session, main, CompetitorRegistered, Competitor{ID: day.competitor, ClubMemberID: memberID, Name: name})
		appendSigned(club, organizer, ClubSessionLinked, ClubSession{TournamentID: day.tournament})
		requireLogAdd(t, session, clubCreated, Quarantined)
		state := FoldTournament(session, day.device)
		if state.Tournament.ClubID != clubID || state.Competitors[day.competitor].ClubMemberID != memberID || len(state.Diagnostics) != 0 {
			t.Fatalf("session %v lost its club member link, diagnostics = %+v", day.tournament, state.Diagnostics)
		}
	}
	record := FoldClub(club, "club-main")
	if len(record.Members) != 1 || record.Members[memberID].Name != name || len(record.Sessions) != 2 || len(record.Diagnostics) != 0 {
		t.Fatalf("club record = %+v", record)
	}
}
