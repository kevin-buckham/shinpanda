# Phase 4 & Phase 5 Implementation Plan — Displays & Main Table Operations (Revised)

**Date:** 2026-12-25 *(revised after Codex Astra 6.3 Principal Architect + Devil's Advocate review — all 5 P0s and 7 P1s resolved before coding)*  
**Scope:** Complete Phase 4 (Multi-layout TV Displays: Court, Hall Overview, Brackets/Pools, Results/Awards, Announcement Banner, Secure 4-Digit TLS Display Pairing, Per-Court Freshness, Display Confidentiality, Automated Soak & Privacy Tests) and Phase 5 (Main Table Operations: Per-Match Ownership Generations & Transfers, Force Cutoffs, Live-Bout Takeover Preservation, Floor Board Oversight Dashboard, Fast Paper Check by Match Code, Head-Table Awards + Spirit/Kantosho Award, and Export Templates).  
**Constraints:** Pure Go (`CGO_ENABLED=0`), zero new external dependencies (`go.mod` unchanged), strict CSP (`script-src 'self'`), single-laptop loopback-only default, full display confidentiality (enforced server-side and verified with sentinel values), deterministic event-sourced replay, and independent DA + peer reviews before commit.

---

## 1. Core Event Model & Projections (`internal/core/`)

Bump `core.ReducerVersion = 3` (100% backward-compatible with v1/v2 logs: zero-value `OwnerGeneration` matches legacy events, and new collections start empty on legacy logs).

### 1.1 Per-Match Ownership Generation & Transfers (`internal/core/transfers.go`)
Treat **match ownership** independently from **court-device ownership**:
- Add `OwnerGeneration EventID` to `ScheduledMatch` and `Match` (zero before first move; set to the move `EventID` on every accepted `OwnershipTransferAcked` or `OwnershipForced`).
- Add `OwnerGeneration EventID` (`json:"owner_generation,omitempty"`) to `boutContext`, populated automatically by `PrepareMatchPayload` from the match's current `OwnerGeneration`.
- Require `ctx.OwnerGeneration == m.OwnerGeneration` on EVERY ownership-sensitive court action (`MatchCalled`, `MatchStarted`, `PointAwarded`, `HansokuGiven`, `EnchoStarted`, `HanteiDecided`, `MatchEnded`, `Fusen`, `Kiken`, `ResultVoided`, `ScorecardCorrected`, `ResultCorrected`, `PaperVerified`, `BoutStartCancelled`, `ParticipantCorrected`, `MedicalClearanceRecorded`) once `m.OwnerGeneration.Valid()` (defeats `A→B→A` ABA completely!).
- **Deterministic Generation-Scoped Force Cutoffs (2-Pass Pre-Pass):**
  - Include `OwnershipTransferRequested`, `OwnershipTransferAcked`, and `OwnershipForced` in `isAuthorityPrePassEvent`.
  - When `OwnershipForced` succeeds in Pass 1/2, record `matchForceCutoffs[{matchID, ownerGeneration (pre-force), device: SourceDevice}] = ThroughSeq` (the contiguous seq of `SourceDevice` that Main observed before forcing).
  - During replay, any event from `SourceDevice` for `(matchID, pre-force ownerGeneration)` with `e.ID.Seq > ThroughSeq` is rejected and routed to `ReviewInbox` regardless of its HLC wall clock or arrival order! Events with `e.ID.Seq <= ThroughSeq` (already seen by Main) replay normally.
- **Events & State Machine:**
  - `OwnershipTransferRequested` (`OwnershipTransferRequest`):
    - Fields: `TransferID EntityID`, `MatchIDs []EntityID`, `FromCourtID EntityID`, `ToCourtID EntityID`, `ExpectedGenerations map[EntityID]EventID`, `Note string`, `InstructedBy string`.
    - Authority: Active non-display, non-spare enrolled station or Main (preserving D35 routine moves; respecting `deviceRevoked`, `mainCutOff`, `roleCutOff`).
    - Rejects duplicate `TransferID`, `FromCourtID == ToCourtID`, unknown courts, or empty `MatchIDs`.
    - Stores `PendingTransfer` with per-match state (`pending`) and `RequestEvent = e.ID`.
  - `OwnershipTransferAcked` (`OwnershipTransferAck`):
    - Fields: `TransferID EntityID`, `RequestEvent EventID`, `FromCourtID EntityID`, `ToCourtID EntityID`, `AcceptedMatchIDs []EntityID`, `DeclinedMatchIDs map[EntityID]string`, `Assignment EventID`.
    - Authority: Authorized owner of `FromCourtID` (matching `Courts[FromCourtID].DeviceID`, `AssignmentEvent`, `courtCutoffs`, `deviceRevoked`) OR active Main if Main owns `FromCourtID`.
    - Must bind to an open `PendingTransfer` with matching `TransferID` and `RequestEvent`, covering exact requested match membership.
    - Moves each accepted match ONLY if still on `FromCourtID`, matching `ExpectedGeneration`, `!Called`, `!Started`, and `Result == nil`. Updates `CourtID = ToCourtID`, sets `OwnerGeneration = e.ID`, appends `CourtMoveNotice` (`Forced: false`), and closes the `PendingTransfer` with explicit per-match outcomes (`accepted` / `declined`).
  - `OwnershipForced` (`OwnershipForce`):
    - Fields: `TransferID EntityID` (optional), `MatchIDs []EntityID`, `FromCourtID EntityID`, `ToCourtID EntityID`, `ExpectedGenerations map[EntityID]EventID`, `SourceDevice DeviceID`, `ThroughSeq uint64`, `Note string`, `InstructedBy string`.
    - Authority: Active Main ONLY (respecting `mainCutOff` & `deviceRevoked`).
    - Moves every requested match still on `FromCourtID` with `Result == nil` (completed bouts remain on the court where fought) and matching `ExpectedGeneration`.
    - **Live-Bout Takeover Preservation:** If `m.Started == true` (and `Result == nil`), preserves `Started`, `Scorecard`, `LiveScore`, `Rules`, `RedID`, `WhiteID`, moves `CourtID = ToCourtID`, updates `OwnerGeneration = e.ID`, sets `m.InterruptedTakeover = true` + `m.InterruptedFromCourt = FromCourtID`, and records a diagnostic so the destination court explicitly reviews and resumes without losing a single recorded mark!
    - Records `CourtMoveNotice` (`Forced: true`) and closes any matching `PendingTransfer`.

### 1.2 Hall & Court Announcements (`AnnouncementPublished`)
- Authority: **Main-only** (respecting `mainCutOff` & `deviceRevoked`). Survives restarts & Standby promotion automatically via canonical event log!
- Payload: `{ID EntityID, Text string, TargetCourtID EntityID (empty = all screens), Active bool}`.
- State: `TournamentState.Announcements map[EntityID]Announcement`.

### 1.3 Spirit Award / Kantosho (`SpiritAwardRecorded`)
- Authority: **Main-only** (respecting `mainCutOff` & `deviceRevoked`).
- Payload: `{DivisionID EntityID, CompetitorID EntityID (empty clears), SelectedBy string, Note string}`.
- State: `TournamentState.SpiritAwards map[EntityID]SpiritAward`.

---

## 2. Session, Reconciliation, & Export Templates (`internal/session/`, `internal/export/`)

### 2.1 Transactional Auto-Ack Reconciliation (`internal/session/transfers.go`)
- `ReconcilePendingTransfers(sessionID string)` inspects open `PendingTransfer` records where `Courts[FromCourtID].DeviceID == l.device`.
- Executes inside `s.change` + SQLite `store.Append` transactional admission (atomic against concurrent `MatchStarted` / `MatchCalled` taps — if a scorer tapped Start first, that match is cleanly declined with `"already_started"`, never interrupted!).
- Triggered safely outside locks after commit on: (1) session open/startup, (2) LAN sync `onImported`, (3) USB `.ktpack` import, and (4) sync client reconnect.
- When `FromCourtID` is owned by `l.device` (e.g. single-laptop or Main-owned court), `RequestMatchTransfer` emits `OwnershipTransferRequested` + `OwnershipTransferAcked` atomically in one `writeBatch`.

### 2.2 Floor Board Projection (`internal/session/floorboard.go`)
- Served at `GET /api/sessions/{id}/floorboard` (private desk endpoint — loopback only):
  - **Per-Court Summary:** Court name, owning station name, `OnlineStatus` (`"local"`, `"online"`, `"delayed"`, `"offline"`), `LastSeenAt`, active division & bout, next ready pairing (even from another division), remaining/completed counts, estimated remaining minutes & finish timestamp (blending actual recorded bout durations with division duration + changeover budget), and recent moves.
  - **Pending Transfers:** Open requests showing source/destination courts, bout codes, requester, and per-match status (`ready_to_move` vs `called_or_started`).
  - **Actionable Flags:** `ReviewInbox`, `Forks`, `EmptyPlaces`, `UncheckedPaperCount`, `WinnerOnlyCount`, `PendingPlayoffsCount`, and `OutOfRulesMatches`.
  - **Head-Table Awards:** Per-division 1st/2nd/3rd (with confirmed / in-progress / needs-review status) + optional Spirit (*Kantosho*) award.
  - **Fast Paper Check Index:** Compact division-grouped list of completed bouts keyed by permanent short match code (`A-12`, `J-4`) for instant lookup & 1-click verification.
  - **Announcements:** Active hall/court notices.

### 2.3 Configurable Export Templates (`internal/export/templates.go`)
- Built-in presets (`standard`, `compact`, `federation`) plus custom user-defined column mappings persisted in `<dataDir>/export_templates.json` (`0600`), selectable via `?template=<id>` on CSV/XLSX downloads while strictly enforcing Public vs Archive privacy boundaries and formula-injection sanitization!

---

## 3. Phase 4 Public Displays & Secure LAN Display Pairing (`internal/sync/display_lan.go`, `cmd/shinpanda/display_api.go`)

### 3.1 Single Strict Public DTO Allowlist + Per-Court Freshness
- One explicit public projection builder (`projectPublicDisplay`) used across ALL transports (loopback `/api/display/{id}`, mTLS `/sync/display`, and opt-in TLS LAN display server):
  - **Strict Privacy Allowlist:** NEVER includes operator names/initials, `kikenCause`, correction notes/reasons, `MoveNotice.By` / `Note` / `InstructedBy`, `SpiritAward.SelectedBy` / `Note`, registration contact info, or raw internal errors!
  - **Per-Court Freshness:** Tracks each court's `freshness` (`"live"`, `"delayed"`, `"stale"`, `lastVerifiedMs`). When a remote court has not synced for >60s, suppresses its reporting calls (`REPORT NOW`/`ON DECK`) and shows a calm `"Court updates delayed"` badge so competitors are never called from stale state!
  - **Layouts Supported:**
    - `score` / `call` (existing court views + calm recent court-move notice banner + active hall/court announcement banner)
    - `hall` (all courts grid: court name, active division, live bout & score, next up, freshness badge, remaining count; calm page rotation only when >6 courts)
    - `bracket` (live elimination rounds + pool standings tables per division with calm division selector / optional auto-cycle)
    - `results` (medal-area board: confirmed & pending 1st/2nd/3rd + public Spirit award per division)
  - **Server-Side Privacy Mode:** When a paired display's assigned `screenMode == "privacy"`, the server returns ONLY `{privacy: true, sessionName, court, configRevision, serverTimeMs}` — ZERO competitor names, scores, or queues on the wire!

### 3.2 Secure Display Pairing & Opt-In TLS LAN Display Server (`internal/sync/display_lan.go`)
- **Primary managed path:** Existing Phase 3 pinned mTLS `display` station (`RoleDisplay` via 6-digit SAS), upgraded so `DisplayProjectionFunc(devID, requestedCourt)` enforces server-side assigned scope (`layout`, `courtID`, `style`, `division`, `leftSide`, `screenMode`) stored in Main's persisted `displays.json` (`0600`).
- **Secondary browser-at-URL path (Raspberry Pi / smart TVs without installing the binary):**
  - Opt-in **TLS 1.3 HTTPS** display server on Main (default `:41908`, **strictly OFF by default**), using Main's Ed25519 TLS cert and serving **ONLY** static display assets + pairing + authenticated `/api/display-feed` (ZERO desk/write/session APIs!).
  - **Capability Enforcement:**
    - Unpaired TV calls `POST /api/display-pair/register` → gets a single-use **4-digit rendezvous code** (5-min TTL, max 32 pending, rate-limited) + a 256-bit random capability token returned ONLY in the JSON response body (stored in `sessionStorage`, sent via `Authorization: Bearer <token>` header — NEVER in URL query strings!).
    - Head Table enters the 4-digit code, names the TV, and assigns its scope (`layout`, `courtID`, `style`, `division`, `leftSide`, `screenMode`).
    - Every `GET /api/display-feed` requires a valid paired capability token; query-parameter scope overrides are ignored/rejected; unpairing revokes the token immediately (`401`); Privacy mode strips all competitor data server-side!

---

## 4. Clean Frontend UI (`web/src/`)

- **`web/src/display.jsx` + `display.css`:** Add `HallOverviewView`, `BracketPoolView`, `ResultsAwardsView`, `AnnouncementBanner`, `CourtMoveBanner`, `DisplayPairingScreen` (4-digit code over TLS), per-court stale-call suppression, response fencing by `(sessionID, configRevision, revision)`, and remote Head-Table config sync.
- **`web/src/FloorBoard.jsx` + `app.jsx` + `Court.jsx`:**
  - Add clean **`Floor Board`** tab with 4 focused sub-views:
    1. **Courts** *(default)*: Live court cards (status, active bout, next up, remaining + est. finish time, Move Bouts modal) + Pending Transfers + Actionable Flags strip.
    2. **Paper check**: Match-code quick jump (`A-12` + Enter) + compact division verification grid.
    3. **Awards**: Division 1st/2nd/3rd overview + Spirit (*Kantosho*) award selector + Print Awards.
    4. **Displays & Notices**: Hall/court announcements + opt-in TLS LAN Display server + 4-digit TV pairing + remote TV switcher (including mTLS `display` stations).
  - Add calm **non-blocking move notice** and **forced-takeover scorecard review banner** on the Court desk (`Court.jsx` / `app.jsx`).
  - Add **Export Templates** selector & simple template editor on Results (`app.jsx`).

---

## 5. Verification Gates

1. **Core & Adversarial Tests (`internal/core/transfers_test.go`):**
   - `A→B→A` ownership ABA with unchanged court devices, delayed marks, results, requests, and acks.
   - Offline force with earlier, equal, and later HLC imported in all orders (verifying generation-scoped force cutoffs prevent offline overwrite and route to `ReviewInbox`).
   - Forced live-bout takeover preserving scorecard & marks with `InterruptedTakeover` flag.
   - Concurrent transfer requests, partial acks, 0-eligible acks, duplicate `TransferID`, and v2→v3 backward log replay.
2. **Session & Multi-Court Transfer Gate (`internal/sync/phase5_gate_test.go`):**
   - 3-court real LAN sync: auto-ack inside transactional write lock racing against `MatchStarted`, startup/reconnect reconciliation, offline Force move + reconnecting court conflict routed to `ReviewInbox`, canonical derived state & event-set convergence across all stores.
3. **Display Confidentiality, Pairing Security & Accelerated Soak (`cmd/shinpanda/display_soak_test.go`):**
   - Private **sentinel value** tests across ALL layouts (`score`, `call`, `hall`, `bracket`, `results`, `privacy`, error responses, Public CSV/XLSX exports).
   - Unpaired `401`, cross-session refusal, query-override refusal, immediate revocation, server-side Privacy stripping.
   - Accelerated multi-cycle stability soak (polling, hub restart/reconnect, live reassignments, goroutine & memory leak assertions).
   - *(Note: the Roadmap's real-browser 8-hour soak and live multi-court shadow tournament remain human/venue gates — explicitly documented as open in `ROADMAP.md`.)*
4. **Full Build + Dual-Agent Code/DA/Peer Review:**
   - `gofmt`, `go vet ./...`, `go test -race -count=1 ./...`, `cd web && npm run build && npm test`, 6 `CGO_ENABLED=0` cross-builds, and independent peer/DA reviews!
