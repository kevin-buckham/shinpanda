// Package session runs the single-laptop court and keeps its log-scoped writer identities.
package session

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// Summary describes a session on the Welcome screen.
type Summary struct {
	ID, Name, Date, Court string
	Completed, Total      int
	ActiveBout            string
	Unavailable           string
}

// Bout identifies the actual contestants and the volunteers who confirmed the result.
type Bout struct {
	ID, Red, White, Initials, LatestInitials string
	Match                                    core.Match
}

// View contains the current court, roster, reporting order and confirmed sheets.
type View struct {
	Board
	Summary
	Active  *Bout
	History []Bout
}

// Service opens the local catalog and serializes court operations across browser windows.
type Service struct {
	mu      sync.Mutex
	dir     string
	catalog *sql.DB
	logs    map[string]*local
}
type local struct {
	timingChecked  bool
	id, name, date string
	device         core.DeviceID
	key            ed25519.PrivateKey
	db             *store.Store
}

func stable(parts ...string) core.EntityID {
	data, _ := json.Marshal(parts)
	h := sha256.Sum256(data)
	h[6] = h[6]&15 | 0x80
	h[8] = h[8]&63 | 0x80
	return core.EntityID(fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16]))
}

// Open loads the catalog in the local practice data directory.
func Open(dir string) (*Service, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.ToSlash(filepath.Join(dir, "sessions.sqlite"))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)"}
	// The catalog contains per-log signing seeds. Set its permissions before SQLite opens it.
	if err := privateDatabaseFile(dir, "sessions.sqlite"); err != nil {
		return nil, err
	}
	catalog, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	catalog.SetMaxOpenConns(1)
	_, err = catalog.Exec("CREATE TABLE IF NOT EXISTS sessions (id TEXT PRIMARY KEY, request TEXT UNIQUE NOT NULL, name TEXT NOT NULL, created TEXT NOT NULL, seed BLOB NOT NULL); CREATE TABLE IF NOT EXISTS summaries (id TEXT PRIMARY KEY, revision INTEGER NOT NULL, summary BLOB NOT NULL)")
	if err != nil {
		return nil, errors.Join(err, catalog.Close())
	}
	return &Service{dir: dir, catalog: catalog, logs: make(map[string]*local)}, nil
}

func privateDatabaseFile(dir, name string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return errors.Join(err, root.Close())
	}
	return errors.Join(f.Close(), root.Close())
}

// Close releases every open event log and the catalog.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	for _, l := range s.logs {
		err = errors.Join(err, l.db.Close())
	}
	clear(s.logs)
	return errors.Join(err, s.catalog.Close())
}

// Create recovers an earlier creation on retry, including its original writer key.
func (s *Service) Create(requestID, name string) (View, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.TrimSpace(requestID) == "" {
		return View{}, errors.New("enter a session name and request ID")
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return View{}, err
	}
	id := string(stable("session", fmt.Sprintf("%x", seed)))
	_, err := s.catalog.Exec("INSERT INTO sessions VALUES(?,?,?,?,?) ON CONFLICT(request) DO NOTHING", id, requestID, name, time.Now().Format(time.RFC3339Nano), seed)
	if err != nil {
		return View{}, err
	}
	var saved string
	if err := s.catalog.QueryRow("SELECT id,name FROM sessions WHERE request=?", requestID).Scan(&id, &saved); err != nil {
		return View{}, err
	}
	if saved != name {
		return View{}, store.ErrRequestConflict
	}
	return s.Get(id)
}

// List returns local sessions with the most recently created first.
func (s *Service) List() ([]Summary, error) {
	rows, err := s.catalog.Query("SELECT id,name,substr(created,1,10) FROM sessions ORDER BY julianday(created) DESC,rowid DESC")
	if err != nil {
		return nil, err
	}
	var entries []Summary
	for rows.Next() {
		var e Summary
		if err := rows.Scan(&e.ID, &e.Name, &e.Date); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		entries = append(entries, e)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(entries))
	for _, e := range entries {
		id := e.ID
		var summary Summary
		err := s.with(id, func(l *local, tx *sql.Tx) error {
			revision, err := l.db.Revision()
			if err != nil {
				return err
			}
			var data []byte
			err = tx.QueryRow("SELECT summary FROM summaries WHERE id=? AND revision=?", id, revision).Scan(&data)
			if err == nil {
				return json.Unmarshal(data, &summary)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			v, err := l.view()
			if err != nil {
				return err
			}
			summary = v.Summary
			return saveSummary(tx, revision, summary)
		})
		if err != nil {
			summary = e
			summary.Unavailable = err.Error()
		}
		out = append(out, summary)
	}
	return out, nil
}

// with serializes court actions across windows and separate app processes.
// The catalog's immediate transaction is also the inter-process court lock.
func (s *Service) with(id string, fn func(*local, *sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.catalog.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	l := s.logs[id]
	if l == nil {
		var seed []byte
		l = &local{id: id, device: core.DeviceID(id)}
		if err := tx.QueryRow("SELECT name,created,seed FROM sessions WHERE id=?", id).Scan(&l.name, &l.date, &seed); err != nil {
			return err
		}
		if len(seed) != ed25519.SeedSize {
			return errors.New("invalid local writer seed")
		}
		l.key = ed25519.NewKeyFromSeed(seed)
		var initialized bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM summaries WHERE id=?)", id).Scan(&initialized); err != nil {
			return err
		}
		if !initialized {
			if err := privateDatabaseFile(s.dir, id+".sqlite"); err != nil {
				return err
			}
		}
		l.db, err = store.OpenExisting(filepath.Join(s.dir, id+".sqlite"))
		if err != nil {
			return err
		}
		if !initialized {
			if err := l.initialize(); err != nil {
				return errors.Join(err, l.db.Close())
			}
		}
		s.logs[id] = l
	}
	if err := fn(l, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func saveSummary(tx *sql.Tx, revision int64, s Summary) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO summaries(id,revision,summary) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,summary=excluded.summary WHERE summaries.revision<>excluded.revision", s.ID, revision, data)
	return err
}
func (l *local) write(req string, d store.EventDraft) error {
	_, err := l.db.Write(l.device, l.key, req, d, time.Now().UnixMilli())
	return err
}
func (l *local) writeBatch(requests []store.WriteRequest) error {
	_, err := l.db.WriteBatch(l.device, l.key, requests, time.Now().UnixMilli())
	return err
}
func (l *local) state() (core.TournamentState, error) { return l.db.CurrentTournament() }
func (l *local) initialize() error {
	pub := l.key.Public().(ed25519.PublicKey)
	if err := l.db.Bootstrap(l.device, pub); err != nil {
		return err
	}
	if err := l.db.ActivateWriter(l.device, pub); err != nil {
		return err
	}
	court, div := stable(l.id, "court"), stable(l.id, "division")
	drafts := []store.EventDraft{
		{Type: core.TournamentCreated, Payload: core.Tournament{ID: core.EntityID(l.id), Name: l.name}},
		{Type: core.CourtDefined, Payload: core.Court{ID: court, Name: "Court A", DeviceID: l.device}},
		{Type: core.DivisionDefined, Payload: core.Division{ID: div, CourtID: court, Name: "Practice"}},
		{Type: core.StageDefined, Payload: core.Stage{ID: stable(l.id, "stage"), DivisionID: div, Kind: core.FreeMatches, Name: "Free matches"}},
	}
	writes := make([]store.WriteRequest, 0, len(drafts))
	for _, d := range drafts {
		writes = append(writes, store.WriteRequest{ID: "setup/" + string(d.Type), Draft: d})
	}
	return l.writeBatch(writes)
}

// Get reads the current court from the durable projection.
func (s *Service) Get(id string) (View, error) {
	return s.change(id, func(*local) error { return nil })
}
func (s *Service) change(id string, fn func(*local) error) (View, error) {
	var v View
	err := s.with(id, func(l *local, tx *sql.Tx) error {
		if !l.timingChecked {
			state, err := l.state()
			if err != nil {
				return err
			}
			if state.PracticeTiming == nil {
				if err := l.write("setup/practice-timing", store.EventDraft{Type: core.PracticeTimingChanged, Payload: state.ClubTiming()}); err != nil {
					return err
				}
			}
			l.timingChecked = true
		}
		if err := fn(l); err != nil {
			return err
		}
		var err error
		rev, err := l.db.Revision()
		if err != nil {
			return err
		}
		v, err = l.view()
		if err != nil {
			return err
		}
		return saveSummary(tx, rev, v.Summary)
	})
	return v, err
}
func (l *local) view() (View, error) {
	st, err := l.state()
	if err != nil {
		return View{}, err
	}
	if st.Tournament.ID != core.EntityID(l.id) {
		return View{}, errors.New("event log identity differs from local session")
	}
	v := View{Summary: Summary{ID: l.id, Name: st.Tournament.Name, Date: l.date[:10], Court: st.Courts[stable(l.id, "court")].Name}, History: []Bout{}}
	if st.PracticeDate != "" {
		v.Date = st.PracticeDate
	}
	v.Board = boardFor(st)
	v.Total = len(v.Queue)
	_, labels := rosterFor(st)
	freeStage := stable(l.id, "stage")
	for id, summary := range st.Matches {
		if summary.StageID == freeStage {
			v.Total++
		}
		if !summary.Started && summary.Result == nil {
			continue
		}
		m, found, err := l.db.CurrentBout(id)
		if err != nil {
			return View{}, err
		}
		if !found {
			return View{}, fmt.Errorf("missing bout %s", id)
		}
		b := Bout{ID: string(id), Red: labels[m.RedID], White: labels[m.WhiteID], Match: m}
		if m.Result == nil {
			if v.Active != nil {
				return View{}, errors.New("multiple bouts underway on the court")
			}
			v.Active = &b
			v.ActiveBout = b.ID
			continue
		}
		e, err := l.db.RecordedEvent(m.ResultEvent)
		if err != nil {
			return View{}, err
		}
		b.LatestInitials = e.Operator
		for e.Supersedes != nil {
			e, err = l.db.RecordedEvent(*e.Supersedes)
			if err != nil {
				return View{}, err
			}
		}
		b.Initials = e.Operator
		v.History = append(v.History, b)
	}
	sort.Slice(v.History, func(i, j int) bool { return v.History[i].Match.ResultEvent.Seq < v.History[j].Match.ResultEvent.Seq })
	v.Completed = len(v.History)
	return v, nil
}
