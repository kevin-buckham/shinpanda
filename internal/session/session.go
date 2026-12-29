// Package session runs the single-laptop court and keeps its log-scoped writer identities.
package session

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
	"github.com/kevin-buckham/shinpanda/internal/store"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

// maxCachedLogs bounds how many session event logs remain open simultaneously
// so listing or switching across many historical sessions never leaks FDs.
const maxCachedLogs = 8

// CourtSummary identifies one physical court and whether this laptop runs it.
type CourtSummary struct {
	CourtID core.EntityID `json:"courtID"`
	Name    string        `json:"name"`
	IsMine  bool          `json:"isMine,omitempty"`
}

// Summary describes a session on the Welcome screen.
type Summary struct {
	ID, Name, Date, Court string
	CourtID               core.EntityID
	StationRole           string
	IsMain                bool
	Courts                []CourtSummary
	Mode                  string
	Practice              bool
	AttributionPolicy     string
	ActiveDivision        core.EntityID
	ActiveDivisionName    string
	Revision              int64
	Completed, Total      int
	ActiveBout            string
	Unavailable           string
}

// CreateOptions configures a newly created session's preset mode and attribution policy.
type CreateOptions struct {
	Name              string
	Mode              string
	Practice          bool
	AttributionPolicy core.AttributionPolicy
}

// Bout identifies the actual contestants and the volunteers who confirmed the result.
type Bout struct {
	ID, Red, White, Initials, LatestInitials string
	IsTeam                                   bool
	Match                                    core.Match
}

// View contains the current court, roster, reporting order and confirmed sheets.
type View struct {
	Board
	Summary
	Active        *Bout
	ActiveBouts   map[core.EntityID]*Bout  `json:"-"`
	Courts        map[core.EntityID]string `json:"-"`
	History       []Bout
	MoveNotices   []MoveNoticeView       `json:"moveNotices,omitempty"`
	Announcements []AnnouncementView     `json:"announcements,omitempty"`
	Awards        []DivisionAwardSummary `json:"awards,omitempty"`
}

// DataDir returns the local directory storing session logs and settings.
func (s *Service) DataDir() string {
	return s.dir
}

// Service opens the local catalog and serializes court operations across browser windows.
type Service struct {
	practiceMu     sync.Mutex
	mu             sync.Mutex
	dir            string
	catalog        *sql.DB
	closed         bool
	logs           map[string]*local
	lru            []string
	hubs           map[string]*shsync.SyncHub
	clients        map[string]*shsync.SyncClient
	loras          map[string]*lora.RadioTransport
	removing       map[string]bool
	remoteDisplays map[string]*remoteDisplayConn
	pendingPairs   map[string]*shsync.PairClientSession
}

type local struct {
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

func datePrefix(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func writerDeviceID(seed []byte) core.DeviceID {
	return core.DeviceID(stable("writer", fmt.Sprintf("%x", seed)))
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
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)"}
	// The catalog contains per-log signing seeds. Set its permissions before SQLite opens it.
	if err := privateDatabaseFile(dir, "sessions.sqlite"); err != nil {
		return nil, err
	}
	catalog, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	catalog.SetMaxOpenConns(1)
	_, err = catalog.Exec(`
		CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			request TEXT UNIQUE NOT NULL,
			name TEXT NOT NULL,
			created TEXT NOT NULL,
			seed BLOB NOT NULL,
			device TEXT NOT NULL DEFAULT '',
			practice INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE IF NOT EXISTS summaries (
			id TEXT PRIMARY KEY,
			revision INTEGER NOT NULL,
			summary BLOB NOT NULL
		)`)
	if err != nil {
		return nil, errors.Join(err, catalog.Close())
	}
	if err := ensureSessionsColumns(catalog); err != nil {
		return nil, errors.Join(err, catalog.Close())
	}
	return &Service{
		dir:            dir,
		catalog:        catalog,
		logs:           make(map[string]*local),
		hubs:           make(map[string]*shsync.SyncHub),
		clients:        make(map[string]*shsync.SyncClient),
		loras:          make(map[string]*lora.RadioTransport),
		removing:       make(map[string]bool),
		remoteDisplays: make(map[string]*remoteDisplayConn),
		pendingPairs:   make(map[string]*shsync.PairClientSession),
	}, nil
}

func ensureSessionsColumns(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(sessions)")
	if err != nil {
		return err
	}
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		cols[name] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if !cols["device"] {
		if _, err := db.Exec("ALTER TABLE sessions ADD COLUMN device TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	if !cols["practice"] {
		if _, err := db.Exec("ALTER TABLE sessions ADD COLUMN practice INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if !cols["replicated"] {
		if _, err := db.Exec("ALTER TABLE sessions ADD COLUMN replicated INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if !cols["sync_hub_addr"] {
		if _, err := db.Exec("ALTER TABLE sessions ADD COLUMN sync_hub_addr TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	return nil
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

// Close releases every open event log, sync listener/client, and the catalog.
func (s *Service) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	hubs := make([]*shsync.SyncHub, 0, len(s.hubs))
	for _, h := range s.hubs {
		hubs = append(hubs, h)
	}
	clear(s.hubs)
	clients := make([]*shsync.SyncClient, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	clear(s.clients)
	loras := make([]*lora.RadioTransport, 0, len(s.loras))
	for _, rt := range s.loras {
		loras = append(loras, rt)
	}
	clear(s.loras)
	clear(s.remoteDisplays)
	clear(s.pendingPairs)
	logs := make([]*local, 0, len(s.logs))
	for _, l := range s.logs {
		logs = append(logs, l)
	}
	clear(s.logs)
	s.lru = nil
	s.mu.Unlock()

	for _, c := range clients {
		c.Stop()
	}
	var err error
	for _, h := range hubs {
		err = errors.Join(err, h.Stop())
	}
	for _, rt := range loras {
		err = errors.Join(err, rt.Stop())
	}
	for _, l := range logs {
		err = errors.Join(err, l.db.Close())
	}
	return errors.Join(err, s.catalog.Close())
}

func (s *Service) touchLRU(id string) {
	if idx := slices.Index(s.lru, id); idx >= 0 {
		s.lru = append(slices.Delete(s.lru, idx, idx+1), id)
	} else {
		s.lru = append(s.lru, id)
	}
	for len(s.lru) > maxCachedLogs {
		evictIdx := -1
		for i, candidate := range s.lru {
			if _, hasHub := s.hubs[candidate]; hasHub {
				continue
			}
			if _, hasClient := s.clients[candidate]; hasClient {
				continue
			}
			if _, hasLoRa := s.loras[candidate]; hasLoRa {
				continue
			}
			evictIdx = i
			break
		}
		if evictIdx < 0 {
			break
		}
		evict := s.lru[evictIdx]
		s.lru = slices.Delete(s.lru, evictIdx, evictIdx+1)
		if l, ok := s.logs[evict]; ok {
			_ = l.db.Close()
			delete(s.logs, evict)
		}
	}
}

func (s *Service) beginCatalogRead() (*sql.Tx, error) {
	return s.catalog.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
}

// Create recovers an earlier creation on retry, including its original writer key.
func (s *Service) Create(requestID, name string) (View, error) {
	return s.CreateWithOptions(requestID, CreateOptions{Name: name})
}

// CreateWithOptions creates a session with an optional entry mode and attribution policy.
func (s *Service) CreateWithOptions(requestID string, opts CreateOptions) (View, error) {
	name := strings.TrimSpace(opts.Name)
	if name == "" || strings.TrimSpace(requestID) == "" {
		return View{}, validationError("enter a session name and request ID")
	}
	if err := core.ValidateSessionMode(opts.Mode); err != nil {
		return View{}, validationError(err.Error())
	}
	if err := opts.AttributionPolicy.Validate(); err != nil {
		return View{}, validationError(err.Error())
	}
	if opts.Mode == "" {
		opts.Mode = "club"
	}
	if opts.AttributionPolicy == "" {
		if opts.Mode == "taikai" {
			opts.AttributionPolicy = core.AttributionAll
		} else {
			opts.AttributionPolicy = core.AttributionNone
		}
	}
	opts.Name = name
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return View{}, err
	}
	id := string(stable("session", fmt.Sprintf("%x", seed)))
	device := writerDeviceID(seed)
	created := time.Now().Format(time.RFC3339Nano)
	practiceFlag := 0
	if opts.Practice {
		practiceFlag = 1
	}

	var v View
	err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return errors.New("session service is closed")
		}
		tx, err := s.catalog.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.Exec("INSERT INTO sessions(id,request,name,created,seed,device,practice) VALUES(?,?,?,?,?,?,?) ON CONFLICT(request) DO NOTHING", id, requestID, name, created, seed, string(device), practiceFlag); err != nil {
			return err
		}
		var saved string
		var savedPractice int
		if err := tx.QueryRow("SELECT id,name,practice FROM sessions WHERE request=?", requestID).Scan(&id, &saved, &savedPractice); err != nil {
			return err
		}
		if saved != name || (savedPractice != 0) != opts.Practice {
			return wrapCode(CodeConflict, store.ErrRequestConflict.Error(), store.ErrRequestConflict)
		}
		l, err := s.openLocked(tx, id, true, opts)
		if err != nil {
			return err
		}
		evictOnFail := true
		defer func() {
			if evictOnFail {
				_ = l.db.Close()
				delete(s.logs, id)
				if idx := slices.Index(s.lru, id); idx >= 0 {
					s.lru = slices.Delete(s.lru, idx, idx+1)
				}
			}
		}()
		rev, err := l.db.Revision()
		if err != nil {
			return err
		}
		v, err = l.view()
		if err != nil {
			return err
		}
		if v.Mode != opts.Mode || v.Practice != opts.Practice || v.AttributionPolicy != string(opts.AttributionPolicy) {
			return wrapCode(CodeConflict, store.ErrRequestConflict.Error(), store.ErrRequestConflict)
		}
		if err := saveSummary(tx, rev, v.Summary); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		evictOnFail = false
		return nil
	}()
	return v, err
}

// List returns local sessions with the most recently created first.
// Historical databases not already open in memory are opened temporarily and
// closed immediately so listing never leaks file descriptors.
func (s *Service) List() ([]Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		return nil, err
	}
	rows, err := rtx.Query("SELECT id,name,substr(created,1,10),seed,device,practice FROM sessions ORDER BY julianday(created) DESC,rowid DESC")
	if err != nil {
		_ = rtx.Rollback()
		return nil, err
	}
	type entry struct {
		Summary
		seed   []byte
		device string
	}
	var entries []entry
	for rows.Next() {
		var e entry
		var practiceInt int
		if err := rows.Scan(&e.ID, &e.Name, &e.Date, &e.seed, &e.device, &practiceInt); err != nil {
			_ = rows.Close()
			_ = rtx.Rollback()
			return nil, err
		}
		e.Practice = practiceInt != 0
		entries = append(entries, e)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		_ = rtx.Rollback()
		return nil, err
	}
	type cachedSummary struct {
		rev  int64
		data []byte
	}
	cached := make(map[string]cachedSummary, len(entries))
	srows, err := rtx.Query("SELECT id,revision,summary FROM summaries")
	if err != nil {
		_ = rtx.Rollback()
		return nil, err
	}
	for srows.Next() {
		var id string
		var cs cachedSummary
		if err := srows.Scan(&id, &cs.rev, &cs.data); err != nil {
			_ = srows.Close()
			_ = rtx.Rollback()
			return nil, err
		}
		cached[id] = cs
	}
	if err := errors.Join(srows.Err(), srows.Close()); err != nil {
		_ = rtx.Rollback()
		return nil, err
	}
	_ = rtx.Rollback()

	out := make([]Summary, 0, len(entries))
	type summaryUpdate struct {
		rev     int64
		summary Summary
	}
	var updates []summaryUpdate

	for _, e := range entries {
		sum, rev, dirty, err := s.summarizeEntryLocked(e.ID, e.Name, e.Date, e.seed, e.device, cached[e.ID].rev, cached[e.ID].data)
		if err != nil {
			sum = e.Summary
			sum.Unavailable = "Session file could not be opened."
		} else if dirty {
			updates = append(updates, summaryUpdate{rev: rev, summary: sum})
		}
		out = append(out, sum)
	}
	if len(updates) > 0 {
		if wtx, err := s.catalog.Begin(); err == nil {
			for _, u := range updates {
				_ = saveSummary(wtx, u.rev, u.summary)
			}
			_ = wtx.Commit()
		}
	}
	return out, nil
}

func (s *Service) summarizeEntryLocked(id, name, date string, seed []byte, device string, cachedRev int64, cachedData []byte) (Summary, int64, bool, error) {
	l := s.logs[id]
	temp := false
	if l == nil {
		if len(seed) != ed25519.SeedSize {
			return Summary{}, 0, false, errors.New("invalid local writer seed")
		}
		db, err := store.OpenExisting(filepath.Join(s.dir, id+".sqlite"))
		if err != nil {
			return Summary{}, 0, false, err
		}
		dev := core.DeviceID(device)
		if dev == "" {
			// Legacy rows created before the device column existed used session ID as active writer.
			dev = core.DeviceID(id)
		}
		l = &local{id: id, name: name, date: date, device: dev, key: ed25519.NewKeyFromSeed(seed), db: db}
		temp = true
	}
	if temp {
		defer func() { _ = l.db.Close() }()
	}
	revision, err := l.db.Revision()
	if err != nil {
		return Summary{}, 0, false, err
	}
	if len(cachedData) > 0 && cachedRev == revision {
		var sum Summary
		if err := json.Unmarshal(cachedData, &sum); err == nil {
			return sum, revision, false, nil
		}
	}
	v, err := l.view()
	if err != nil {
		return Summary{}, 0, false, err
	}
	return v.Summary, revision, true, nil
}

// openLocked loads a session into s.logs. Caller must hold s.mu.
// Only createIfNew=true (used during Create) initializes a brand-new database file.
func (s *Service) openLocked(q interface {
	QueryRow(string, ...any) *sql.Row
}, id string, createIfNew bool, opts CreateOptions) (*local, error) {
	if s.removing[id] {
		return nil, conflictError("session is being removed")
	}
	if l := s.logs[id]; l != nil {
		s.touchLRU(id)
		return l, nil
	}
	var seed []byte
	var name, created, device string
	if err := q.QueryRow("SELECT name,created,seed,device FROM sessions WHERE id=?", id).Scan(&name, &created, &seed, &device); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFoundError("session not found", err)
		}
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("invalid local writer seed")
	}
	dev := core.DeviceID(device)
	if dev == "" {
		// Legacy rows created before the device column existed used session ID as active writer.
		dev = core.DeviceID(id)
	}
	l := &local{id: id, name: name, date: created, device: dev, key: ed25519.NewKeyFromSeed(seed)}
	var initialized bool
	if err := q.QueryRow("SELECT EXISTS(SELECT 1 FROM summaries WHERE id=?)", id).Scan(&initialized); err != nil {
		return nil, err
	}
	if !initialized && createIfNew {
		if err := privateDatabaseFile(s.dir, id+".sqlite"); err != nil {
			return nil, err
		}
	}
	db, err := store.OpenExisting(filepath.Join(s.dir, id+".sqlite"))
	if err != nil {
		return nil, err
	}
	l.db = db
	if !initialized && createIfNew {
		if err := l.initialize(opts); err != nil {
			return nil, errors.Join(err, l.db.Close())
		}
	}
	s.logs[id] = l
	s.touchLRU(id)
	return l, nil
}

// with serializes court writes across windows and separate app processes.
// The catalog's immediate transaction is also the inter-process court lock.
func (s *Service) with(id string, fn func(*local, *sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("session service is closed")
	}
	tx, err := s.catalog.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	l, err := s.openLocked(tx, id, false, CreateOptions{})
	if err != nil {
		return err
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
	_, err = tx.Exec("INSERT INTO summaries(id,revision,summary) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,summary=excluded.summary WHERE summaries.revision<excluded.revision", s.ID, revision, data)
	return err
}

func (l *local) write(req string, d store.EventDraft) error {
	_, err := l.db.Write(l.device, l.key, req, d, time.Now().UnixMilli())
	return classifyStoreErr(err)
}

func (l *local) writeBatch(requests []store.WriteRequest) error {
	_, err := l.db.WriteBatch(l.device, l.key, requests, time.Now().UnixMilli())
	return classifyStoreErr(err)
}

func (l *local) writeBatchChecked(requests []store.WriteRequest, check func(log *core.Log, st core.TournamentState) error) error {
	_, err := l.db.WriteBatchChecked(l.device, l.key, requests, time.Now().UnixMilli(), check)
	return classifyStoreErr(err)
}

func classifyStoreErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrRequestConflict) {
		return wrapCode(CodeConflict, store.ErrRequestConflict.Error(), err)
	}
	var se *Error
	if errors.As(err, &se) {
		return err
	}
	if errors.Is(err, store.ErrRejected) {
		msg := err.Error()
		if strings.Contains(msg, "must reference the latest") ||
			strings.Contains(msg, "changed; review") ||
			strings.Contains(msg, "must supersede") ||
			strings.Contains(msg, "stale") {
			return wrapCode(CodeStaleRevision, msg, err)
		}
		return wrapCode(CodeConflict, msg, err)
	}
	// Preserve storage/SQLite/I/O failures as internal errors so ClassifyError
	// returns HTTP 500 with a safe generic message instead of 409 with raw SQL.
	return err
}

func (l *local) hasAppliedRequest(reqID string) (bool, error) {
	_, ok, err := l.db.AppliedRequestFor(l.device, reqID)
	if err != nil {
		return false, err
	}
	if ok {
		return true, nil
	}
	return l.db.HasLocalRequestFor(l.device, reqID)
}

func (l *local) state() (core.TournamentState, error) { return l.db.CurrentTournament() }

func (l *local) courtID(st core.TournamentState) core.EntityID {
	defaultCourt := stable(l.id, "court")
	if c, ok := st.Courts[defaultCourt]; ok && c.DeviceID == l.device {
		return defaultCourt
	}
	var owned []core.Court
	for _, c := range st.Courts {
		if c.DeviceID == l.device {
			owned = append(owned, c)
		}
	}
	if len(owned) > 0 {
		slices.SortFunc(owned, func(a, b core.Court) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
		})
		return owned[0].ID
	}
	// If courts already exist in this tournament and none is assigned to this
	// station (e.g. freshly joined Court B approved with "Assign later", or a
	// Standby/Helper/Spare laptop), do NOT impersonate Court A.
	if len(st.Courts) > 0 {
		return ""
	}
	return defaultCourt
}

func (l *local) initialize(opts CreateOptions) error {
	pub := l.key.Public().(ed25519.PublicKey)
	if err := l.db.Bootstrap(l.device, pub); err != nil {
		return err
	}
	if err := l.db.ActivateWriter(l.device, pub); err != nil {
		return err
	}
	court := stable(l.id, "court")
	freeDiv := stable(l.id, "division")
	timing := core.DefaultTimingBudget()
	drafts := []store.EventDraft{
		{Type: core.TournamentCreated, Payload: core.Tournament{
			ID:                core.EntityID(l.id),
			ProtocolVersion:   2,
			Name:              l.name,
			Date:              datePrefix(l.date),
			Mode:              opts.Mode,
			Practice:          opts.Practice,
			AttributionPolicy: opts.AttributionPolicy,
			Timing:            &timing,
		}},
		{Type: core.CourtDefined, Payload: core.Court{ID: court, Name: "Court A", DeviceID: l.device}},
		{Type: core.DivisionDefined, Payload: core.Division{ID: freeDiv, CourtID: court, Name: "Practice", Rules: core.RuleOverride{Tie: &core.TiePolicy{AllowHikiwake: true, EnchoLimit: -1, EnchoSeconds: 180}}}},
		{Type: core.StageDefined, Payload: core.Stage{ID: stable(l.id, "stage"), DivisionID: freeDiv, Kind: core.FreeMatches, Name: "Free matches"}},
		{Type: core.DivisionDefined, Payload: core.Division{ID: divisionID(l.id, "Juniors"), CourtID: court, Name: "Juniors", PlannedFormat: "round-robin"}},
		{Type: core.DivisionDefined, Payload: core.Division{ID: divisionID(l.id, "Adults"), CourtID: court, Name: "Adults", PlannedFormat: "opening-split"}},
	}
	writes := make([]store.WriteRequest, 0, len(drafts))
	for i, d := range drafts {
		writes = append(writes, store.WriteRequest{ID: fmt.Sprintf("setup/%d/%s", i, d.Type), Draft: d})
	}
	return l.writeBatch(writes)
}

func divisionID(sessionID, group string) core.EntityID {
	return stable(sessionID, "activity", group)
}

// Get reads the current court from the durable projection without acquiring a
// catalog write lock or mutating the event log.
func (s *Service) Get(id string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return View{}, errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		return View{}, err
	}
	defer func() { _ = rtx.Rollback() }()
	l, err := s.openLocked(rtx, id, false, CreateOptions{})
	if err != nil {
		return View{}, err
	}
	v, err := l.view()
	if err != nil {
		return View{}, err
	}
	// If this session has open incoming transfer requests targeting a court owned
	// by this laptop (e.g. after restart or USB import), reconcile asynchronously
	// outside s.mu without mutating inside the read transaction!
	if st, serr := l.state(); serr == nil {
		for _, tr := range st.PendingTransfers {
			if !tr.Closed && st.Courts[tr.FromCourtID].DeviceID == l.device {
				go func(sid string) {
					if _, rerr := s.ReconcilePendingTransfers(sid); rerr != nil {
						log.Printf("reconcile pending transfers for %s: %v", sid, rerr)
					}
				}(id)
				break
			}
		}
	}
	return v, nil
}

func (s *Service) change(id string, fn func(*local) error) (View, error) {
	var v View
	err := s.with(id, func(l *local, tx *sql.Tx) error {
		if err := fn(l); err != nil {
			return err
		}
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
	if err == nil {
		s.notifySyncChanged(id, true)
	}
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
	courtID := l.courtID(st)
	date := st.Tournament.Date
	if date == "" {
		date = datePrefix(l.date)
	}
	rev, _ := l.db.Revision()
	activeDiv := st.Tournament.ActiveDivision
	activeDivName := ""
	if activeDiv != "" {
		if d, ok := st.Divisions[activeDiv]; ok {
			activeDivName = d.Name
		} else {
			activeDiv = ""
		}
	}
	courtsMap := make(map[core.EntityID]string, len(st.Courts))
	courtSummaries := make([]CourtSummary, 0, len(st.Courts))
	for _, cid := range slices.SortedFunc(maps.Keys(st.Courts), func(a, b core.EntityID) int {
		return cmp.Or(cmp.Compare(st.Courts[a].Name, st.Courts[b].Name), cmp.Compare(a, b))
	}) {
		c := st.Courts[cid]
		courtsMap[cid] = c.Name
		courtSummaries = append(courtSummaries, CourtSummary{
			CourtID: cid,
			Name:    c.Name,
			IsMine:  c.DeviceID == l.device,
		})
	}
	stationRole := string(core.RoleCourt)
	if enr, ok := st.Devices[l.device]; ok && enr.Role != "" {
		stationRole = string(enr.Role)
	} else if st.Authority.Main == l.device {
		stationRole = string(core.RoleMain)
	}
	isMain := st.Authority.Main == l.device
	v := View{
		Summary: Summary{
			ID:                 l.id,
			Name:               st.Tournament.Name,
			Date:               date,
			Court:              st.Courts[courtID].Name,
			CourtID:            courtID,
			StationRole:        stationRole,
			IsMain:             isMain,
			Courts:             courtSummaries,
			Mode:               st.Tournament.Mode,
			Practice:           st.Tournament.Practice,
			AttributionPolicy:  string(st.Attribution()),
			ActiveDivision:     activeDiv,
			ActiveDivisionName: activeDivName,
			Revision:           rev,
		},
		ActiveBouts: make(map[core.EntityID]*Bout),
		Courts:      courtsMap,
		History:     []Bout{},
	}
	board, labels := boardAndLabelsFor(st)
	v.Board = board
	v.Awards = buildDivisionAwards(st, board, labels)
	for _, id := range slices.Sorted(maps.Keys(st.Announcements)) {
		a := st.Announcements[id]
		if !a.Active || strings.TrimSpace(a.Text) == "" {
			continue
		}
		v.Announcements = append(v.Announcements, AnnouncementView{
			ID:              a.ID,
			Text:            a.Text,
			TargetCourtID:   a.TargetCourtID,
			TargetCourtName: st.Courts[a.TargetCourtID].Name,
			UpdatedAtMs:     a.UpdatedAt.Wall,
		})
	}
	queueCodes := make(map[core.EntityID]string, len(board.Queue))
	for _, q := range board.Queue {
		if q.MatchCode != "" {
			queueCodes[q.ID] = q.MatchCode
		}
	}
	seenMoveMatch := make(map[core.EntityID]bool)
	nowMs := time.Now().UnixMilli()
	const moveNoticeTTLMs = 30 * 60 * 1000
	for i := len(st.MoveNotices) - 1; i >= 0 && len(v.MoveNotices) < 20; i-- {
		mn := st.MoveNotices[i]
		if seenMoveMatch[mn.MatchID] {
			continue
		}
		seenMoveMatch[mn.MatchID] = true
		// Suppress notices for already-completed bouts or moves older than 30 min.
		if m, ok := st.Matches[mn.MatchID]; ok && m.Result != nil {
			continue
		}
		if mn.HLC.Wall > 0 && nowMs > mn.HLC.Wall && nowMs-mn.HLC.Wall > moveNoticeTTLMs {
			continue
		}
		code := mn.MatchCode
		if code == "" {
			code = queueCodes[mn.MatchID]
		}
		v.MoveNotices = append(v.MoveNotices, MoveNoticeView{
			EventID:       mn.EventID.String(),
			MatchID:       mn.MatchID,
			MatchCode:     code,
			FromCourtID:   mn.FromCourtID,
			FromCourtName: st.Courts[mn.FromCourtID].Name,
			ToCourtID:     mn.ToCourtID,
			ToCourtName:   st.Courts[mn.ToCourtID].Name,
			Operator:      mn.Operator,
			Forced:        mn.Forced,
			Interrupted:   mn.Interrupted,
			TimestampMs:   mn.HLC.Wall,
		})
	}
	v.Total = len(v.Queue)
	freeStage := stable(l.id, "stage")
	ownedCourts := make(map[core.EntityID]bool, len(st.Courts))
	for cid, c := range st.Courts {
		if c.DeviceID == l.device {
			ownedCourts[cid] = true
		}
	}
	if courtID != "" {
		ownedCourts[courtID] = true
	}
	for id, m := range st.Matches {
		if st.OmittedMatches[id] {
			continue
		}
		if m.StageID == freeStage {
			v.Total++
		}
		if !m.Started && m.Result == nil {
			continue
		}
		b := Bout{
			ID:             string(id),
			Red:            labels[m.RedID],
			White:          labels[m.WhiteID],
			Initials:       m.ConfirmedOperator,
			LatestInitials: m.LatestOperator,
			IsTeam:         st.TeamBouts[id] != "" || st.Stages[m.StageID].Kind == core.TeamActivity,
			Match:          m,
		}
		if m.Result == nil {
			boutCopy := b
			if existing := v.ActiveBouts[m.CourtID]; existing == nil || core.CompareEventOrder(m.StartHLC, m.StartEvent, existing.Match.StartHLC, existing.Match.StartEvent) > 0 {
				v.ActiveBouts[m.CourtID] = &boutCopy
			}
			// Only track active bouts owned by any court assigned to this laptop so
			// secondary locally-owned courts remain scorable while remote courts stay isolated.
			if !ownedCourts[m.CourtID] {
				continue
			}
			// Use the exact same deterministic selection rule as ActiveBouts.
			if v.Active == nil || core.CompareEventOrder(m.StartHLC, m.StartEvent, v.Active.Match.StartHLC, v.Active.Match.StartEvent) > 0 {
				v.Active = &boutCopy
				v.ActiveBout = b.ID
			}
			continue
		}
		v.History = append(v.History, b)
	}
	sort.Slice(v.History, func(i, j int) bool {
		a, b := v.History[i].Match, v.History[j].Match
		aHLC, aEvt := a.FirstResultHLC, a.FirstResultEvent
		if !aEvt.Valid() {
			aHLC, aEvt = a.ResultHLC, a.ResultEvent
		}
		bHLC, bEvt := b.FirstResultHLC, b.FirstResultEvent
		if !bEvt.Valid() {
			bHLC, bEvt = b.ResultHLC, b.ResultEvent
		}
		return core.CompareEventOrder(aHLC, aEvt, bHLC, bEvt) < 0
	})
	v.Completed = len(v.History)
	return v, nil
}
