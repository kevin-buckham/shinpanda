# Phase 3 Implementation Plan: Multi-Court Sync, Enrollment, USB Packs & LoRa Bench

**Date:** 2026-12-25 (Revised after Claude Opus 5.6 & Codex Astra 6.3 Architecture Reviews)  
**Status:** Approved Architecture — Ready for Implementation  
**Constraints:** Pure Go (`CGO_ENABLED=0`), minimal/stdlib dependencies (`go.mod` stays `modernc.org/sqlite` + `golang.org/x/sys`), strict CSP (`script-src 'self'`), single-laptop mode binds `127.0.0.1` only (never triggers firewall until multi-court sync is explicitly enabled).

## Core Architectural Invariants (Addressing All P0/P1 Review Findings)

1. **Separate Signature Validity, Enrollment, Authority, and Ownership:**
   - Public keys authenticate signatures only; **authority and roles are decided exclusively by deterministic replay**.
   - Phase 3 tournaments set `Tournament.ProtocolVersion = 2` (immutable). Under `ProtocolVersion >= 2`, enrollment is **default-deny**: no unenrolled device may write, and new device IDs are derived from their Ed25519 public key (`dev-<hex(sha256(pub)[:8])>`) so two keys can never claim the same ID. Legacy `ProtocolVersion == 0` logs remain 100% backward compatible.
   - `Court.DeviceID` is the single source of truth for court ownership (`DeviceEnrollment` carries role/name/revocation, never a duplicate `CourtID`).
2. **Deterministic Authority Pre-Pass, Per-Role Cutoffs (`ThroughSeq`), and ABA-Proof Assignments:**
   - HLC is author-controlled and cannot prove authorization time. Therefore `CourtDeviceChanged`, `MainChanged`, and `DeviceEnrolled` (revocation/role downgrade) carry `ThroughSeq uint64` — the last accepted sequence seen from the outgoing device in that role.
   - `replayTournament` executes a **deterministic authority & enrollment pre-pass** before folding match/roster/draw events, resolving Main transitions (validating `MainChanged` against the cited `Designation` event rather than only exact latest `Revision`, preventing partitioned old Main from invalidating Standby promotion), computing deterministic winners on concurrent double promotions (flagging conflicts visibly), and recording per-role/per-court `ThroughSeq` cutoffs.
   - Every court assignment gets an immutable `Court.AssignmentEvent` (`EventID` of `CourtDefined` / `CourtDeviceChanged`). Under `ProtocolVersion >= 2`, every court-authored match mutation binds `Assignment` (`EventID`), defeating `L1 → L2 → L1` ABA replays.
   - Any signed event exceeding its role's `ThroughSeq` cutoff or carrying a stale `Assignment` is **never silently dropped and never silently overwrites the new owner** — it is routed deterministically to `TournamentState.ReviewInbox` for Main review, where Main can adopt it via `ResultAdopted`.
3. **Separate Content-Addressed SQLite Quarantine & Fork Detection:**
   - Schema V5 adds a dedicated `quarantine` table keyed by `content_sha256` (with per-device and global byte/count caps). Unverified events **never** enter `events`, preventing `(device, seq)` primary-key poisoning and keeping `Store.MaxHLC()` strictly over verified events.
   - `Store.ImportVerified` runs inside one SQLite transaction: verifies known-device signatures, quarantines unknown-device events, resolves `DeviceEnrolled` / invite claims via canonical replay to a fixed point (releasing matching quarantined events atomically), skips/flags per-event `ErrIDConflict` as a fork instead of rolling back valid events, and invalidates the cached reducer.
   - Every sync vector carries per-device chained prefix digests (`SyncDigest`) so cloned/restored writers with identical contiguous `(device, seq)` vectors are caught immediately as forks. Restoring a backup in a multi-station session creates a fresh writer identity rather than reusing old sequence numbers.
   - HLC enforces a fixed wall-time ceiling so a corrupted max-HLC event cannot freeze local writes.
4. **Zero Portable Station Private Keys & Signed Full-Envelope `.ktpack`:**
   - `.ktpack` v2 removes unsigned trust blocks completely; keys travel only as Main-signed `DeviceEnrolled` events chained to the persisted bootstrap anchor. The signature covers the complete envelope (`version`, `reducer_version`, `tournament_id`, `bootstrap_main`, `bootstrap_pub`, `sender`, `event_count`, `compressed_sha256`, `uncompressed_sha256`) with strict pre-allocation size/count bounds and `DisallowUnknownFields()`.
   - `.shinpanda-enroll` uses a **one-time invite keypair** authorized by a Main-signed invite event (preserving the single-trip USB experience without cloning station private keys!). The joining laptop displays Main's 8-char bootstrap fingerprint for comparison, generates its **own local Ed25519 keypair**, and emits a claim signed by both the invite key and its own key. Any second claim of the same invite is rejected and flagged in `ReviewInbox`. Atomic `Store.ProvisionStation` provisions fresh stations in one transaction.
5. **Mutual TLS 1.3 + Commit-Then-Reveal 6-Digit SAS + Display Confidentiality:**
   - LAN sync uses dedicated optional **TLS 1.3** (single-laptop mode remains `127.0.0.1` only). Every authenticated sync endpoint (`/sync/exchange`, `/sync/wait`, `/sync/display`, `/sync/ktpack`) uses **mutual TLS** with station Ed25519 keys verified in `tls.Config.VerifyConnection` (covering resumed TLS sessions and working cleanly even with severe laptop clock skew!).
   - Both `Main` and `Standby` public keys are pinned from verified replay state so courts fail over automatically after Standby promotion.
   - Pairing uses **commit-then-reveal** with a single-use, short-lived, globally rate-limited 6-char room code, client key-possession proof, and a **6-digit SAS** derived from the full length-prefixed transcript (including `tournamentID`, `pairID`, `code`, both keys & nonces, station name, role). Head Table types/confirms the 6 digits before approval.
   - **Display isolation:** Enrolled `display` stations receive only scoped credentials and `/sync/display` minimized public projections — never `.ktpack` or `/sync/exchange` (`403 Forbidden`).
   - All sync handshakes and packs carry `ReducerVersion` and refuse version mismatches in plain language.
6. **Non-Stranding Court Handoff & Explicit `ResultAdopted`:**
   - Clicking **Hand over Court** keeps L1 as owner (with Cancel) until L1 receives Main's signed `CourtDeviceChanged`.
   - `ResultAdopted` allows Main to adopt either a stranded `ReviewInbox` result or an offline Whiteboard bout with durable `(SourceTournamentID, SourceResultEventID)` deduplication and full audit trail.
7. **LoRa Transport (Separated from Phase 3 Gate):**
   - Uses Go stdlib **AES-256-GCM** (full 16-byte tag) with ephemeral **X25519** (`crypto/ecdh`) + Ed25519-authenticated handshake + SHA-256 HKDF deriving fresh directional session keys on every boot, restore, replacement, promotion, or counter exhaustion. Never persisted/resumed; full metadata AAD; authenticate before advancing replay bitmap; separate frame ACK from durable persistence ACK.

---

## Milestones & Implementation Order

### Milestone 3A — Core Authority Pre-Pass, Enrollment, Cutoffs, Quarantine & Fork Detection (`internal/core`, `internal/store`)
1. `internal/core/enrollment.go`:
   - `StationRole` (`main`, `standby`, `helper`, `court`, `spare`, `display`), `DeviceEnrollment`, `DeviceEnrollmentPayload` (direct enrollment, role change, revocation with `ThroughSeq`, invite issuance, and invite claim with `InviteProof`).
   - `DerivedDeviceID(pub ed25519.PublicKey) DeviceID` (`dev-<16-hex>`).
   - `ResultAdoption` payload + `ResultAdopted` event type (`EventType` + `Known()`).
   - `InboxItem` (`EventID`, `Device`, `Type`, `MatchID`, `Summary`, `Reason`) and `AdoptedSources map[string]EventID` on `TournamentState`.
2. `internal/core/authority.go`, `internal/core/tournament.go`, `internal/core/match_fold.go`, `internal/core/hlc.go`:
   - `Tournament.ProtocolVersion int` (2 for Phase 3; 0 for legacy).
   - `Court.AssignmentEvent EventID`, `CourtReassignment.{ExpectedAssignment, ThroughSeq}`, `MainHandoff.{Designation, ThroughSeq}`, `BackupDesignation.{ExpectedRevision, ForceReplace}`, `boutContext.Assignment`.
   - Deterministic authority & enrollment pre-pass in `replayTournament` computing active/historical keys, Main lineage, per-role/per-court cutoffs, double-promotion flags, and routing post-cutoff / stale-assignment events to `state.ReviewInbox`.
   - Exhaustive role authorization checks across all event types (including `TeamForfeitsConfirmed`, `MedicalClearanceRecorded`, `PaperVerified`, `BoutStartCancelled`, `CompetitorWithdrawn`, `ResultAdopted`, and non-revoked recovery proofs).
   - Fixed HLC wall ceiling check in `HLC` / `validateLocalEnvelope`.
3. `internal/core/version.go`:
   - `SyncState{Vector VersionVector, Digests map[DeviceID]string}` + `Log.SyncState()` + `DetectForks(local, remote SyncState) []DeviceID`.
4. `internal/store/schema.go`, `internal/store/trust.go`, `internal/store/import.go`, `internal/store/store.go`:
   - Schema V5: `quarantine` table (keyed by `content_sha256`), `forks` table.
   - `Store.ProvisionStation(bootstrapMain, bootstrapPub, stationDevice, stationPub)` (atomic fresh-station provisioning).
   - `Store.ImportVerified(events []core.Event) (ImportReport, error)` with fixed-point replay enrollment, quarantine caps (256/device, 1 MiB/device, 4096/global, 16 MiB/global), fork recording without aborting valid events, and `MaxHLC()` strictly over verified `events`.
   - Update `internal/session/backup.go` so restoring a multi-station session activates a fresh writer identity instead of `ResumeTrustedWriter`.

### Milestone 3B — Signed `.ktpack` v2, Invite `.shinpanda-enroll` & On-Demand USB Scanner (`internal/sync`)
1. `internal/sync/ktpack.go`:
   - Full-envelope signed `.ktpack` v2 export/import with `ReducerVersion`, strict pre-allocation limits (16 MiB file, 32 MiB gunzip, 100k events, 256 KiB payload, `DisallowUnknownFields()`, no trailing JSON tokens), atomic temp+fsync+rename+dir-fsync.
2. `internal/sync/enroll.go`:
   - Main creates `.shinpanda-enroll` with one-time invite keypair + Main-signed invite event + `.ktpack` snapshot + 8-char human-readable bootstrap fingerprint.
   - Joining laptop verifies Main's signature, creates local fresh Ed25519 keypair, provisions store via `ProvisionStation`, imports snapshot, and writes signed invite claim event (single USB trip, zero cloned private keys!).
   - Also supports optional 2-trip `.shinpanda-req` (public-key-only request file) for high-security organizers.
3. `internal/sync/usb_darwin.go`, `usb_linux.go`, `usb_windows.go`, `usb_other.go`:
   - On-demand removable drive scanner (zero background OS watchers, zero startup permission popups).

### Milestone 3C — Mutual-TLS LAN Hub-and-Spoke Sync, Commit-Reveal Pairing, mDNS & Operations (`internal/sync`, `internal/session`, `cmd/shinpanda`)
1. `internal/sync/lan.go`:
   - Optional dedicated TLS 1.3 listener (`VerifyConnection` pin enforcement on both server and client, supporting both Main and Standby pins).
   - Commit-then-reveal pairing (`/sync/pair/commit`, `/sync/pair/reveal`, `/sync/pair/status`) with single-use 6-char room code, global rate limit, 6-digit transcript SAS, Head Table confirmation, and strict `display` credential isolation.
   - Mutual-TLS `/sync/exchange` (with `SyncState` fork detection + `ReducerVersion` check + 250ms live-mark batching), `/sync/wait` long-poll wakeup, `/sync/display` minimized public endpoint (`403` for displays on `/sync/exchange` and `/sync/ktpack`).
2. `internal/sync/mdns.go`:
   - Pure-Go RFC 6762 UDP multicast announcer/browser for `_shinpanda._tcp.local.` (silent fallback to manual IP when venue Wi-Fi blocks multicast).
3. `internal/session/sync.go` & `cmd/shinpanda/sync_api.go`:
   - Session APIs for: Enable/Disable LAN sync, pairing approval/rejection, Designate Standby, Promote Standby to Main (with per-court sync ages & old-Main authority banner), Court handoff request/cancel/complete, Emergency replacement, Adopt `ReviewInbox` item, Whiteboard Attach-Later (with durable dedup & human confirmation), Export/Import `.ktpack` & `.shinpanda-enroll`, Scan USB, and Remove tournament from laptop.

### Milestone 3D — Sync & Stations UI + Pre-Event Network Self-Test (`web/src/`, `internal/startupcheck/`)
1. Welcome screen: **"Join a taikai"** card (mDNS discovery + IP/code commit-reveal with 6-digit SAS + `.shinpanda-enroll` import with fingerprint check) and **"Remove from laptop"** action.
2. `web/src/SyncPanel.jsx`:
   - Main view: Start/Stop LAN sync, room code & LAN IPs, pending join approvals (type 6-digit SAS + choose role/court), station readiness table (Reassign / Designate Standby / Revoke), Review Inbox (with Adopt / Dismiss), USB `.ktpack` & `.shinpanda-enroll`, Attach Whiteboard.
   - Court / Standby / Helper view: persistent plain-language sync footer, **Hand over court** (non-stranding, with Cancel), **Promote to Main** (Standby only), USB `.ktpack` sync.
3. `internal/startupcheck/`: LAN interface & Private-network firewall check + `.ktpack` round-trip sign/verify self-test.

### Milestone 3E — Phase 3 Convergence + Adversarial Gate (`internal/sync/gate_test.go`) & LoRa Bench (`internal/lora/`, `cmd/lora-bench/`)
1. **Phase 3 Gate (`internal/sync/gate_test.go`):**
   - 8 real SQLite-backed stations (Main + Standby + 4 LAN courts with randomized drops + 2 USB-only courts + mid-event Court 3 replacement + Main failure & Standby promotion) + ALL 9 adversarial fixtures:
     1. `L1 → L2 → L1` ABA with delayed original marks → stale marks in `ReviewInbox`, standings unchanged
     2. Revoked standby with detached recovery proof → promotion refused
     3. Modified pack envelope / substituted bootstrap → refused, zero trusted-state mutation
     4. Duplicate writer IDs / restored backup with equal vectors → fork detected
     5. Forged quarantine entry preceding valid `(device, seq)` → valid event survives & imports cleanly across restart
     6. Partitioned dual Main / old Main writing with slow clock / reversed delivery → identical authority, diagnostics, inbox, and standings
     7. Double promotion / partitioned Main re-designating standby → deterministic winner, visible flag
     8. Whiteboard imported twice, then corrected → single adopted result with audit history
     9. Display requests `/sync/exchange` or `.ktpack` → `403`, zero private data released
     10. Enrollment file opened on two laptops → first succeeds, second claim flagged in `ReviewInbox`, zero sequence collision
   - Asserts identical accepted events, effective authority, enrollments, quarantine disposition, inbox, diagnostics, and standings after SQLite close/reopen across randomized delivery permutations — AND asserts every confirmed result is either applied or in Main's `ReviewInbox`!
2. **Waveshare SX1262 LoRa Transport & Bench CLI (`internal/lora/`, `cmd/lora-bench/`):**
   - Pure-Go `AT`/`+++` Canadian 915 MHz profile verifier (refusing EU Ch 18 default).
   - COBS framing + bounded event batches + ephemeral X25519 + Ed25519-signed handshake + SHA-256 HKDF + **AES-256-GCM** (full 16-byte tag, full metadata AAD, authenticate-before-bitmap sliding replay window, separate frame & durable persistence ACKs, restart rekeying).
   - 5-tier priority queue + Radio Rescue Mode + lossy/reordered/restart RF simulator tests + `cmd/lora-bench` CLI.
