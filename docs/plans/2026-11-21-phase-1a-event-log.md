# Phase 1a: Event Log Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A signed, append-only event log with hybrid logical clock ordering, idempotent merge, version vectors, and durable SQLite storage — the foundation every later phase builds on.

**Architecture:** `internal/core` holds pure types and logic (HLC, event envelope, signing, the in-memory `Log` with merge, ordering, quarantine, and version vectors); it never reads the clock or touches I/O, so callers pass physical time in. `internal/store` persists events in one SQLite file per log (a tournament or a club record) and knows nothing about domain rules. The app flow (later phases) is: receive event → `Log.Add` decides → persist if Added or Quarantined.

**Tech Stack:** Go 1.27, standard library (`crypto/ed25519`, `encoding/json`, `database/sql`, `math/rand/v2` in tests), `modernc.org/sqlite` (pure Go, no cgo).

**Spec:** `docs/DESIGN.md` (Data model: Event envelope, Ordering and conflicts; Sync and update packs; Failure modes and recovery), `docs/DECISIONS.md` (D1, D19, D20), `CLAUDE.md` (invariants, code rules).

Phase 1 is split into four plans: **1a event log (this plan)**, 1b tournament model (entities, names, club record, divisions, tie policy, round robin, special outcomes), 1c brackets and teams (elimination, feed rules, draws, point match, kachinuki, late arrivals), 1d simulator and the Phase 1 gate. Event payload schemas and folding to tournament state belong to 1b.

## Global Constraints

- Go module `github.com/kevin-buckham/shinpanda`; builds must succeed with `CGO_ENABLED=0` for `GOOS=windows`, `linux`, `darwin`.
- `internal/core`: no I/O, no `time.Now()`, no unseeded randomness, no goroutines.
- No `panic` outside `main` and tests; wrap errors with `fmt.Errorf("...: %w", err)`; sentinel errors compared with `errors.Is`.
- Total order = (HLC, device ID, seq). Wall time is never used for ordering.
- Merge = set union on event ID; re-receiving an event is a no-op.
- Nothing is overwritten: an event ID that arrives with different content is refused and the original kept.
- Events from unenrolled (unknown) devices are quarantined, not rejected.
- Signature: Ed25519 by the authoring device over the event's canonical bytes.
- Clock drift warning threshold: 5 minutes.
- Test fixtures use fictional data; Ed25519 test keys come from fixed seeds.
- Verification for every task: `go test ./...`, `go vet ./...`, `gofmt -l .` prints nothing.

## Review Focus

- **Two different events claiming the same ID** (bug or forgery): refused with `ErrIDConflict`, original kept, in both `Log` (Task 4) and `Store` (Task 6).
- **A laptop clock that is wrong or jumps backwards:** HLC stays monotonic; a remote clock more than 5 minutes off is detectable (Task 1).
- **Events of a type this app version doesn't know** (from a newer version): kept, ordered, and synced onward, never dropped (Task 4).
- **Power loss or crash during a batch import:** nothing from the batch is stored (Task 6, atomic batch; WAL with `synchronous=FULL`).
- **Gaps in a device's sequence** (a USB pack carried events 1, 2, 4): the version vector reports 2 so event 3 is requested again (Task 5).

---

### Task 1: Hybrid logical clock

**Files:**
- Create: `internal/core/hlc.go`
- Test: `internal/core/hlc_test.go`
- Delete: `internal/core/core_test.go` (placeholder, superseded)

**Interfaces:**
- Produces:
  - `type HLC struct { Wall int64; Logical uint32 }` (`Wall` is Unix milliseconds)
  - `func (h HLC) Compare(o HLC) int` (−1, 0, 1; by `Wall`, then `Logical`)
  - `type Clock struct` with `func NewClock(last HLC) *Clock`, `func (c *Clock) Now(physical int64) HLC`, `func (c *Clock) Observe(remote HLC, physical int64) HLC`, `func (c *Clock) Last() HLC`
  - `const MaxDriftMillis int64 = 5 * 60 * 1000`; `func ExcessiveDrift(remote HLC, physical int64) bool` (true when `|remote.Wall − physical| > MaxDriftMillis`)

- [x] **Step 1: Write the failing tests**

```go
func TestCompare(t *testing.T) // table: {1,0}<{2,0}; {2,0}<{2,1}; {2,1}=={2,1}; {3,0}>{2,9}
func TestNowAdvancesWithPhysicalTime(t *testing.T) {
	c := NewClock(HLC{})
	if got := c.Now(1000); got != (HLC{1000, 0}) { t.Fatalf("got %v", got) }
	if got := c.Now(2000); got != (HLC{2000, 0}) { t.Fatalf("got %v", got) }
}
func TestNowMonotonicWhenPhysicalGoesBackwards(t *testing.T) {
	c := NewClock(HLC{})
	a := c.Now(1000)
	b := c.Now(900) // laptop clock set back
	if b.Compare(a) <= 0 || b != (HLC{1000, 1}) { t.Fatalf("got %v after %v", b, a) }
}
func TestObserveRemoteAhead(t *testing.T) {
	c := NewClock(HLC{})
	c.Now(1000)
	if got := c.Observe(HLC{5000, 3}, 1000); got != (HLC{5000, 4}) { t.Fatalf("got %v", got) }
	if next := c.Now(1000); next != (HLC{5000, 5}) { t.Fatalf("got %v", next) }
}
func TestObserveRemoteBehind(t *testing.T) {
	c := NewClock(HLC{})
	c.Now(5000)
	if got := c.Observe(HLC{1000, 7}, 5000); got != (HLC{5000, 1}) { t.Fatalf("got %v", got) }
}
func TestObservePhysicalAhead(t *testing.T) {
	c := NewClock(HLC{1000, 2})
	if got := c.Observe(HLC{1500, 9}, 3000); got != (HLC{3000, 0}) { t.Fatalf("got %v", got) }
}
func TestExcessiveDrift(t *testing.T) // 5 min exactly → false; 5 min + 1 ms ahead or behind → true
```

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/core/ -run 'Compare|Now|Observe|Drift' -v`
Expected: FAIL (undefined: HLC, NewClock, ...)

- [x] **Step 3: Implement `internal/core/hlc.go`**

Standard HLC rules, with `last` the clock's previous value:
- `Now`: `w = max(last.Wall, physical)`; `Logical = last.Logical+1` if `w == last.Wall`, else `0`.
- `Observe`: `w = max(last.Wall, remote.Wall, physical)`; if `w` equals both `last.Wall` and `remote.Wall` → `max(last.Logical, remote.Logical)+1`; else if `w == last.Wall` → `last.Logical+1`; else if `w == remote.Wall` → `remote.Logical+1`; else `0`.
Both update `last` to the returned value.

- [x] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/core/ -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/core/
git commit -m "feat(core): hybrid logical clock"
```

---

### Task 2: Event envelope, event types, and signing

**Files:**
- Create: `internal/core/event.go`, `internal/core/eventtypes.go`, `internal/core/sign.go`
- Test: `internal/core/event_test.go`, `internal/core/sign_test.go`

**Interfaces:**
- Consumes: `HLC` (Task 1)
- Produces:
  - `type DeviceID string`
  - `type EventID struct { Device DeviceID; Seq uint64 }`; `func (id EventID) String() string` → `"<device>/<seq>"`; `func ParseEventID(s string) (EventID, error)` (splits on the last `/`; error on an empty or invalid UTF-8 device or a sequence outside 1..MaxInt64)
  - `type EventType string`; one constant per type in DESIGN.md "Core event types" (e.g. `TournamentCreated EventType = "TournamentCreated"`, ..., `Note EventType = "Note"`), named exactly as listed there; `func (t EventType) Known() bool`
  - `type Event struct { ID EventID; HLC HLC; WallTime int64; Operator string; Type EventType; Payload json.RawMessage; Supersedes *EventID; Sig []byte }`
  - `func (e Event) SigningBytes() []byte`
  - `func (e Event) SameContent(o Event) bool` (equal `SigningBytes` and equal `Sig`)
  - `var ErrBadSignature = errors.New("bad event signature")`
  - `type KeyRing map[DeviceID]ed25519.PublicKey`
  - `func Sign(e Event, key ed25519.PrivateKey) Event`; `func Verify(e Event, pub ed25519.PublicKey) error` (returns `ErrBadSignature`)

- [x] **Step 1: Write the failing tests**

```go
func TestEventIDStringRoundTrip(t *testing.T) // EventID{"dev-a", 42} → "dev-a/42" → same ID; device containing "/" ("a/b",3) round-trips
func TestParseEventIDRejects(t *testing.T)    // "", "dev", "/5", "dev/0", "dev/x" all error
func TestKnownEventTypes(t *testing.T)        // PointAwarded.Known() true; EventType("FromTheFuture").Known() false
func TestSigningBytesDeterministic(t *testing.T) // two Events built from identical field values → bytes.Equal
func TestSigningBytesIgnoresSig(t *testing.T)    // same event with different Sig → identical SigningBytes
func TestSigningBytesCoversEveryField(t *testing.T) // changing each of ID.Device, ID.Seq, HLC, WallTime, Operator, Type, Payload, Supersedes changes the bytes
func TestSignVerifyRoundTrip(t *testing.T)   // key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, 32)); Verify(Sign(e,key), pub) == nil
func TestVerifyRejectsTamperedPayload(t *testing.T) // signed event, then Payload changed → errors.Is(err, ErrBadSignature)
func TestVerifyRejectsWrongKey(t *testing.T)        // verify with seed-2 public key → ErrBadSignature
```

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/core/ -run 'EventID|Known|SigningBytes|Sign|Verify' -v`
Expected: FAIL (undefined identifiers)

- [x] **Step 3: Implement**

`SigningBytes` = the prefix `"shinpanda-event-v1\n"` followed by `json.Marshal` of an unexported struct with fields in this order: `Device, Seq, Wall, Logical, WallTime, Operator, Type, Payload (json.RawMessage), Supersedes (*string, the EventID's String())`. Struct-field order makes the encoding deterministic; `json.Marshal` compacts `RawMessage`, so whitespace differences in a payload do not change the bytes. A nil and an empty payload must encode identically (normalize empty to `null`).

- [x] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/core/ -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/core/
git commit -m "feat(core): event envelope, event types, Ed25519 signing"
```

---

### Task 3: Author (creating this device's events)

**Files:**
- Create: `internal/core/author.go`
- Test: `internal/core/author_test.go`

**Interfaces:**
- Consumes: `Clock`, `Event`, `EventType.Known`, `Sign` (Tasks 1–2)
- Produces:
  - `var ErrUnknownEventType = errors.New("unknown event type")`
  - `func NewAuthor(device DeviceID, key ed25519.PrivateKey, lastSeq uint64, clock *Clock) *Author` (`lastSeq` and `clock` restore state after restart; Task 6 supplies them from the store)
  - `func (a *Author) New(t EventType, payload any, operator string, supersedes *EventID, physical int64) (Event, error)`

- [x] **Step 1: Write the failing tests**

```go
func TestAuthorAssignsSequentialSeqs(t *testing.T)   // three New calls → Seq 1, 2, 3; ID.Device == author's device
func TestAuthorResumesSeq(t *testing.T)              // NewAuthor(dev, key, 41, NewClock(HLC{})) → first event Seq 42
func TestAuthorHLCIncreases(t *testing.T)            // New at physical 1000, 1000, 900 → strictly increasing HLC
func TestAuthorSignsEvents(t *testing.T)             // Verify(ev, pub) == nil; WallTime == physical
func TestAuthorRejectsUnknownType(t *testing.T)      // EventType("Nope") → errors.Is(err, ErrUnknownEventType); next valid event still gets Seq 1
func TestAuthorMarshalsPayload(t *testing.T)         // payload map[string]int{"b":2,"a":1} → Payload == `{"a":1,"b":2}`
```

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/core/ -run Author -v`
Expected: FAIL

- [x] **Step 3: Implement `internal/core/author.go`**

Validate the type and marshal the payload before consuming a sequence number, so a failed call leaves no gap.

- [x] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/core/ -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/core/
git commit -m "feat(core): author creates sequenced, signed events"
```

---

### Task 4: Log with idempotent merge, conflicts, quarantine, ordering

**Files:**
- Create: `internal/core/log.go`
- Test: `internal/core/log_test.go`

**Interfaces:**
- Consumes: `Event`, `KeyRing`, `Verify`, `ErrBadSignature` (Task 2); `Author` in tests (Task 3)
- Produces:
  - `var ErrIDConflict = errors.New("event ID already used with different content")`
  - `type AddResult int` with constants `Added`, `Duplicate`, `Quarantined`
  - `func NewLog(keys KeyRing) *Log`
  - `func (l *Log) Add(e Event) (AddResult, error)`
  - `func (l *Log) Merge(events []Event) (added int, errs []error)` (adds every valid event; collects per-event errors; never stops early)
  - `func (l *Log) Ordered() []Event` (accepted events sorted by HLC, then device, then seq)
  - `func (l *Log) Quarantined() []Event` (same ordering)
  - `func (l *Log) Trust(device DeviceID, pub ed25519.PublicKey) (released int, errs []error)` (adds the key, re-checks that device's quarantined events)
  - `func (l *Log) Len() int` (accepted events only)

Rules for `Add`, in order: an ID already accepted or quarantined → `Duplicate` if `SameContent`, else `ErrIDConflict` (original kept). Invalid event ID or supersedes ID → refused before storage. Device not in the key ring → store in quarantine, `Quarantined`. Signature invalid → `ErrBadSignature`, not stored. Otherwise accepted, `Added`. Unknown event types are accepted like any other (forward compatibility). Stored events and enrolled keys own copies of caller-provided data. Initial key ring entries with invalid device IDs or malformed key lengths are treated as unenrolled. Trust refuses those same entries before mutating the log. Trust rechecks quarantined events with the supplied key and keeps failed events in quarantine. An enrolled key can be corrected only until the device has accepted events, preserving replay with the enrolled key.

- [x] **Step 1: Write the failing tests**

```go
func TestAddThenDuplicate(t *testing.T)            // Add(e) → Added; Add(e) again → Duplicate; Len()==1
func TestAddConflictKeepsOriginal(t *testing.T)    // second event with same ID, different payload, validly signed → ErrIDConflict; Ordered()[0] has the original payload
func TestAddRejectsBadSignature(t *testing.T)      // tampered event → ErrBadSignature; Len()==0
func TestAddQuarantinesUnknownDevice(t *testing.T) // device not in KeyRing → Quarantined; Len()==0; len(Quarantined())==1
func TestTrustReleasesQuarantine(t *testing.T)     // after Trust(dev, pub) → released==1; Len()==1; Quarantined() empty
func TestTrustWithWrongKeyKeepsBadEventsOut(t *testing.T) // Trust with a different key → errs has ErrBadSignature; event not accepted
func TestAddKeepsUnknownEventType(t *testing.T)    // validly signed Event with Type "FromTheFuture" → Added; present in Ordered()
func TestOrderedByHLCThenDeviceThenSeq(t *testing.T) // events with equal HLC from devices "a" and "b" → "a" first; different HLCs → HLC order regardless of insertion order
func TestMergeCollectsErrorsAndContinues(t *testing.T) // [good1, tampered, good2] → added==2, len(errs)==1
```

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/core/ -run 'Add|Trust|Ordered|Merge' -v`
Expected: FAIL

- [x] **Step 3: Implement `internal/core/log.go`**

Two maps keyed by `EventID` (accepted, quarantined); sort on read in `Ordered`/`Quarantined` with `slices.SortFunc` using HLC `Compare`, then device, then seq.

- [x] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/core/ -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/core/
git commit -m "feat(core): event log with idempotent merge, conflicts, quarantine"
```

---

### Task 5: Version vectors, missing events, and convergence property tests

**Files:**
- Create: `internal/core/version.go`
- Test: `internal/core/version_test.go`, `internal/core/convergence_test.go`

**Interfaces:**
- Consumes: `Log`, `Author` (Tasks 3–4)
- Produces:
  - `type VersionVector map[DeviceID]uint64`
  - `func (l *Log) VersionVector() VersionVector` (per device, the highest seq N such that seqs 1..N are all accepted; devices with no seq 1 are omitted)
  - `func (l *Log) Missing(remote VersionVector) []Event` (accepted events with `Seq > remote[device]`, in `Ordered` order)

- [x] **Step 1: Write the failing tests**

```go
func TestVersionVectorContiguous(t *testing.T) // device "a" seqs 1,2,4 accepted → VersionVector()["a"] == 2
func TestVersionVectorOmitsDeviceWithoutFirst(t *testing.T) // only seq 3 → key absent
func TestMissing(t *testing.T)                 // a:1,2,4 and b:1 → Missing({"a":1}) == [a/2, a/4, b/1] in Ordered order; Missing(nil) == all
// convergence_test.go
func TestConvergenceUnderShuffleDuplicationAndPartition(t *testing.T)
```

`TestConvergenceUnderShuffleDuplicationAndPartition`: for seeds 1..200 (`rand.New(rand.NewPCG(seed, 0))`), three authors (`dev-a`, `dev-b`, `dev-c`, keys from seeds 1–3) each create 20 events of type `Note` at random physical times that sometimes go backwards; occasionally an author `Observe`s another's last HLC first. Deliver the full set to log X in one shuffled order with ~20% duplicates; to log Y as two partitions merged in a different shuffled order with a sequence gap on each device, then synced by `Y.Merge(X.Missing(Y.VersionVector()))`. Assert X and Y: equal `Len()`, `SameContent` pairwise over `Ordered()`, equal `VersionVector()`. Also assert `Ordered()` called twice returns identical sequences (determinism).

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/core/ -run 'VersionVector|Missing|Convergence' -v`
Expected: FAIL

- [x] **Step 3: Implement `internal/core/version.go`**

- [x] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/core/ -v -count=1`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/core/
git commit -m "feat(core): version vectors, missing-event sync, convergence property test"
```

---

### Task 6: SQLite store with atomic batches and backups

**Files:**
- Create: `internal/store/store.go`, `internal/store/schema.go`
- Test: `internal/store/store_test.go` (replaces the placeholder)
- Modify: `go.mod`, `go.sum` (add `modernc.org/sqlite`)

**Interfaces:**
- Consumes: `core.Event`, `core.EventID`, `core.ParseEventID`, `core.HLC`, `core.DeviceID`, `core.ErrIDConflict`, `core.Author`/`core.Sign` in tests
- Produces:
  - `func Open(path string) (*Store, error)` (one SQLite file per log; creates the schema if absent)
  - `func (s *Store) Close() error`
  - `func (s *Store) Append(e core.Event) (inserted bool, err error)` (identical existing event → `false, nil`; same ID, different content → `core.ErrIDConflict`)
  - `func (s *Store) AppendBatch(events []core.Event) (inserted int, err error)` (one transaction; any conflict → rollback, nothing from the batch stored)
  - `func (s *Store) Events() ([]core.Event, error)` (ordered by HLC wall, HLC logical, device, seq)
  - `func (s *Store) LastSeq(device core.DeviceID) (uint64, error)` (0 if none)
  - `func (s *Store) MaxHLC() (core.HLC, error)` (zero HLC if empty)
  - `func (s *Store) Backup(dest string) error` (`VACUUM INTO`; error if `dest` exists)

The store persists whatever the caller hands it: accepted and quarantined events alike. Signature checks and quarantine stay in `core.Log`. Use Task 7's `RestoreLog` on load to preserve event IDs from historical quarantine.

Schema (`PRAGMA user_version = 1`):

```sql
CREATE TABLE IF NOT EXISTS events (
  device      TEXT    NOT NULL,
  seq         INTEGER NOT NULL,
  hlc_wall    INTEGER NOT NULL,
  hlc_logical INTEGER NOT NULL,
  wall_time   INTEGER NOT NULL,
  operator    TEXT    NOT NULL,
  type        TEXT    NOT NULL,
  payload     BLOB    NOT NULL,
  supersedes  TEXT,
  sig         BLOB    NOT NULL,
  PRIMARY KEY (device, seq)
);
CREATE INDEX IF NOT EXISTS events_order ON events (hlc_wall, hlc_logical, device, seq);
```

Open with driver `"sqlite"` and DSN `file:<path>?_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)`.

- [x] **Step 1: Add the dependency**

Run: `go get modernc.org/sqlite@latest`
Expected: `go.mod` lists `modernc.org/sqlite`; `CGO_ENABLED=0 GOOS=windows go build ./...` succeeds.

- [x] **Step 2: Write the failing tests** (each uses `filepath.Join(t.TempDir(), "log.db")`)

```go
func TestOpenUsesWAL(t *testing.T)            // PRAGMA journal_mode → "wal"; PRAGMA user_version → 1
func TestAppendRoundTrip(t *testing.T)        // event with Supersedes and a JSON payload → Events()[0].SameContent(original)
func TestAppendIdempotent(t *testing.T)       // Append twice → (true,nil) then (false,nil); one row
func TestAppendConflict(t *testing.T)         // same ID, different payload → errors.Is(err, core.ErrIDConflict); original row unchanged
func TestAppendBatchAtomic(t *testing.T)      // store has e1; batch [e2, e1-modified, e3] → ErrIDConflict; Events() == [e1] only
func TestEventsOrdered(t *testing.T)          // appended out of order → returned in HLC, device, seq order
func TestReopenPersists(t *testing.T)         // Append, Close, Open same path → event present
func TestLastSeqAndMaxHLC(t *testing.T)       // events a/1..3, b/1 → LastSeq("a")==3, LastSeq("zz")==0, MaxHLC == highest HLC
func TestBackup(t *testing.T)                 // Backup(dest) → Open(dest).Events() equals source; Backup to existing dest → error
```

- [x] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/store/ -v`
Expected: FAIL

- [x] **Step 4: Implement `internal/store/schema.go` and `internal/store/store.go`**

`Append` and `AppendBatch` share one helper that, inside a transaction, tries `INSERT ... ON CONFLICT(device, seq) DO NOTHING`; when no row was inserted, it reads the existing row and compares with `SameContent` to return either "duplicate" or `core.ErrIDConflict`. Store `supersedes` as `EventID.String()`, parse back with `core.ParseEventID`. Store `seq` as `int64`.

- [x] **Step 5: Run tests to verify they pass**

Run: `go test ./... && go vet ./... && gofmt -l . && CGO_ENABLED=0 GOOS=windows go build ./... && CGO_ENABLED=0 GOOS=linux go build ./...`
Expected: tests PASS, nothing printed by `gofmt -l`, both builds succeed

- [x] **Step 6: Commit**

```bash
git add go.mod go.sum internal/store/
git commit -m "feat(store): SQLite event store with atomic batches and backups"
```

---

### Task 7: Restart replay, test, and docs

**Files:**
- Create: `internal/store/restore.go`
- Test: `internal/store/restart_test.go`
- Modify: `internal/core/log.go`, `internal/core/log_test.go`, `docs/ROADMAP.md`, `docs/STATUS.md`

**Interfaces:**
- Consumes: `store.Open`, `Store.Events`, `Store.LastSeq`, `core.NewAuthor`, `core.NewClock`, `core.NewLog`, `Log.Merge`, `Log.Trust`
- Produces:
  - `func (s *Store) RestoreLog(keys core.KeyRing) (log *core.Log, diagnostics []error, err error)` (reserves persisted event IDs in quarantine before rechecking them with current enrollment keys; diagnostics are recoverable and a read failure is fatal)
  - `func (l *Log) MaxHLC() HLC` (greatest accepted timestamp, or zero for an empty log)

- [x] **Step 1: Write the restart tests**

Write and persist five events, close the store, then reopen it. Rebuild the log and resume the author using `LastSeq(device)` and `NewClock(log.MaxHLC())`. The durable sequence high-water mark conservatively avoids reusing any persisted ID, including one reserved by quarantine. The clock uses accepted events to ensure a rejected timestamp cannot move it. Verify that the author writes sequence 6 at a strictly greater HLC even when the wall clock goes backwards.

Check that a persisted event that failed enrollment verification still reserves its ID after restart, that the rejected event cannot set the restored clock, and that fatal read errors are separate from verification diagnostics.

- [x] **Step 2: Verify the tests fail before adding the restore APIs**

Run `go test ./internal/store/ -run Restart -v`. Expect compilation to fail on the missing restore APIs.

- [x] **Step 3: Implement and verify restart replay**

Replay into an empty key ring, then enroll devices in device ID order. Check the accepted clock watermark, including empty logs and clocks entirely before the Unix epoch.

- [x] **Step 4: Update docs**

Record the delivered log and persistence features. Automatic backup scheduling remains in Phase 2. Tournament-state folding, convergence, and simulator work remain in Phases 1b–1d. The scope of event IDs across logs and enrollments remains open.

- [x] **Step 5: Commit**

```bash
git add internal/core/log.go internal/core/log_test.go internal/store/restore.go internal/store/restart_test.go docs/ROADMAP.md docs/STATUS.md docs/plans/2026-11-21-phase-1a-event-log.md
git commit -m "feat(store): restore event log and trusted clock across restart"
```
