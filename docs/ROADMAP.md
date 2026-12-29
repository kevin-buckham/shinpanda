# Roadmap

Phases, their features, and the gate each must pass before the next starts. This is the source of truth for scope and progress: tick items as they ship. Section names in parentheses refer to `docs/DESIGN.md`; decision numbers (D#) to `docs/DECISIONS.md`.

Everything is built on the event log from Phase 1, so later phases extend earlier ones rather than replace them.

## Phase 1: Core log and model

Goal: the domain model and log, with no UI, proven by tests.

- [x] Event envelope (ID, HLC, wall time, device, operator, type, payload, supersedes, signature) and Ed25519 signing (Event envelope)
- [x] Event types as a closed set, checked exhaustively (Core event types)
- [x] Hybrid logical clock (Ordering and conflicts)
- [x] Append-only log, merge as set union, idempotent import
- [x] Fold to derived tournament state (Phase 1b)
- [x] Signed bout rules and actual pairings, schedule slots and independent team lineups
- [x] Live and paper scorecard corrections with initials, optional human attribution and an audit trail
- [x] Durable operator writes, replayable authority changes and recovery snapshots with public trust
- [x] Entities with stable IDs; competitor with the international name model and scheme-tagged external IDs (Identity, D14)
- [x] Club record linking members across sessions (Club record, D16)
- [x] Divisions, stages, match rules, tie policy with per-stage/round overrides (Divisions, D10)
- [x] Round robin standings with configurable tiebreak order (Stages, D9)
- [x] Single elimination with byes, feed rules (Stages, Feed rules)
- [x] Reproducible draws from a recorded seed (Draw rules)
- [x] Team matches: point match and kachinuki, any team size, daihyosen, someone fighting twice (Team matches, D15)
- [x] Special outcomes: fusen, kiken with cause, hantei, hikiwake, out-of-rules results flagged not rejected (Special outcomes, D8, D9)
- [x] Late-arrival placement logic (Late arrivals, D12)
- [x] SQLite store (`modernc.org/sqlite`, WAL), atomic writes, manual `Backup`
- [x] Golden-file test: pool of 5
- [x] Golden-file tests: 37-person bracket with byes, team match with daihyosen, club red/white with uneven teams
- [x] Property tests: accepted event ordering and log convergence under shuffle, duplication, and partition (Invariants to test)
- [x] Property tests: individual tournament and pool standings converge after partition and replay from SQLite
- [x] Property tests: full tournament replay including draws, brackets and team progression (Phase 1d)
- [x] Basic tournament simulator (drives tests now, practice mode later)

**Gate passed.** The archived 300-competitor tournament reproduces its results after a court outage, reordered and duplicate deliveries, and a SQLite restart. See the [Phase 1d verification and measurements](plans/2026-11-21-phase-1d-tournament-replay.md).

## Phase 2: Single-laptop club session (first release)

Goal: run a UVic Kendo in-house practice day on one laptop with no TV, usable by people new to kendo (D2–D5).

The [UVic club flow implementation plan](plans/2026-11-23-phase-2-uvic-club-flow.md) sequences the first working session from Welcome through results and awards.

Use a 10–15-person roster for personal walkthroughs. For the real UVic trial, start in Whiteboard mode. A volunteer can enter the first pair and start scoring immediately.

App shell (D22):
- [x] `cmd/shinpanda`: local server on 127.0.0.1, opens the existing browser, single-instance handoff, inline Laptop status & Quit confirmation
- [x] Optional startup check with available memory, disk space, small durable saves and a disposable scoring rehearsal (D36)
- [x] React UI bundled locally and embedded with `go:embed`
- [ ] Builds for macOS, Linux, and Windows (CI cross-build workflow `.github/workflows/release.yml` ready; signed macOS build pending local signing)

Roster (Quick entry, Late arrivals, D4, D12):
- [x] Quick entry: type, Enter, next; paste a list; names shown as typed
- [x] Division-first setup with Add one and Add a list tabs, batch preview, optional given and family names, and division-specific registration
- [x] Batch source name order, session-wide display name order and Latin or kana scorecard marks on the club desk
- [ ] Alternate script forms and per-tournament script selection for public displays
- [x] Distinguish identical display names by division, dojo and a numbered suffix when needed
- [ ] Offer a duplicate-name hint during entry
- [ ] Right-click for details, withdraw, remove
- [x] Mark entrants Not ready, restore them to Ready, and offer placement options for late arrivals
- [ ] Club member list with autocomplete across days

Activities (Club sessions, D3, D13):
- [x] Named divisions, per-division bout lengths and one-court session settings
- [x] Division round robin with bout count and estimated court time
- [ ] Pick an arbitrary subset of the roster for another round robin
- [x] Two optional fixed-order five-a-side training encounters with individual results and no team winner
- [ ] General red/white team match: team builder suggestions, balance indicator, shuffle, drag to swap, uneven teams (someone fights twice); point match default, kachinuki option
- [x] Single elimination and opening-round split with a consolation bracket
- [ ] Free matches: "Next match" box and "Random pair"
- [ ] Quick rule presets (Normal, Short, Lightning, custom), changeable mid-activity

Scoring (Match flow):
- [x] Live strike and hansoku entry, high-contrast court with left/right flip, one-click undo, target edit & torikeshi, swap Red/White tasuki, result confirmation and configurable volunteer attribution
- [x] Complete encho, hantei, and kiken decision handling under the configured tie policy and confirmation for out-of-rules outcomes
- [x] Final-result-only entry from the court, reporting order or draw, including winner-only paper sheets
- [x] Inline court timer using the saved match length, with Spacebar start/stop, two-click reset, mm:ss presets, and encho periods
- [ ] Optional shinpan record per match

Results and export (D27):
- [x] Completed scorecards, correction history and division placements on the club desk
- [x] Consolidated day summary across activities (including pool standings tables)
- [x] Excel export (`.xlsx` via pure-Go stdlib OOXML): one sheet per activity plus Day Summary, All Bouts, and Roster (with Public vs Private Organizer modes)
- [x] CSV export (UTF-8 BOM, formula-injection safe, Public vs Private Organizer modes)
- [x] Print-friendly results page ("Print / Save as PDF") and printable blank court sheets with permanent short match codes (`J-1`, `A-1`, …)
- [x] "Mark as matching paper" reconciliation check & filters on Results (auto-cleared if corrected)

Registration (Registration, D18):
- [ ] Registration inbox with review step
- [ ] Excel/CSV import with remembered column mapping
- [ ] Google Forms via downloaded sheet, plus a ready-made form template

Other:
- [x] Automatic backup after every confirmed result, manual "Back up now", and verified Restore (Failure modes and recovery)
- [x] Interactive Whiteboard design draft for practice walkthroughs with roster paste, format and time comparisons, brackets, scoring and optional team activities.
- [x] Whiteboard mode for the UVic walkthrough: two-door Welcome (*Quick bouts* vs *Plan a taikai*), immediate scoring, roster paste, late-arrival placement, and tournament organization during the session.
- [x] Practice mode: sample 8-competitor club tournament, sandbox marking, one-button reset, guided 5-step checklist (D5)
- [x] Newcomer UX: kendo terms with plain-language explanations, optional target hints, in-app glossary

**Gate:** a UVic in-house tournament run end to end by someone who has not used the app before, after a practice-mode walkthrough; results match the paper record.

## Phase 3: Court stations and sync

Goal: several laptops run courts and stay in sync, with or without a network.

- [x] Court match flow, court-side edits, court authority with attribution (Court stations, D11)
- [x] Device enrollment by 6-character LAN pairing code or `.shinpanda-enroll` USB file (Device enrollment, D43)
- [x] Pre-enrolled standby main laptop with one-click promotion to main (Durable entry and recovery, D32)
- [x] mDNS discovery, connect by code, hub-and-spoke sync with version vectors using gzipped JSON signed envelopes (Network sync, D19, D20)
- [x] 915 MHz Waveshare SX1262 LoRa radio sync (Canadian ISM Ch 53–77, X25519 + Ed25519 + AES-256-GCM, priority delta sync, Radio Rescue Mode, live hardware verified macOS ↔ Linux)
- [x] USB update packs: export, on-demand "Sync with USB" scan + file picker, idempotent import (USB update packs, D43)
- [x] Device replacement (Device replacement)
- [x] Whiteboard "Attach later" to reconcile an offline fallback court back into a running tournament (Whiteboard mode)
- [x] Pre-event self-test, including the Windows firewall check and Private-network travel-router guidance (Failure modes and recovery, D19)
- [x] "Remove this tournament from this laptop" (Hardware reality)
- [ ] CI builds for all OSes; signed Windows release with the hardware token (D25) (cross-builds green in CI; hardware-token Windows signing pending)
- [ ] Windows laptop verification checklist completed early before volunteer laptops enter the picture (Implementation notes, D19, D25)

**Gate passed.** A simulated 6-court event across 9 SQLite stores (Main, Standby Main, 4 LAN courts with drops, Court 3 replacement, 2 USB-only courts, and returning slow-clock Old Main) converges to identical derived state on every device (`internal/sync/gate_test.go`).

## Phase 4: Displays

- [x] Court view, hall overview, bracket view, results view, announcement overlay (Layouts)
- [x] Selectable external display formats: FIK/AJKF standard vs improved/modern spectator display (Layouts, D43)
- [x] Nafuda-name display with same-name disambiguation (Identity, D14)
- [x] One HDMI TV per court laptop (drag `/display` tab + in-page Fullscreen + auto-reconnect) and browser-at-URL boxes (Raspberry Pi / mini PC) via opt-in TLS 1.3 LAN display server for extra/hall TVs (External displays per laptop, D22, D43)
- [x] Display pairing codes (4-digit rendezvous + 256-bit bearer capability over TLS, server-enforced Privacy mode), offline banner, per-court freshness stale-call suppression, and last-update stamp (Pairing a display)

**Gate:** 8 hours of continuous display with no reconnect intervention *(automated sentinel confidentiality, pairing security, and multi-cycle soak gate passed in `cmd/shinpanda/display_soak_test.go`; real-browser 8-hour physical venue soak still pending).*

## Phase 5: Main table operations

- [x] Ownership transfers (per-match `OwnerGeneration` ABA protection, transactional auto-ack for unstarted matches with non-blocking notice, forced moves with generation-scoped cutoffs and preserved live-bout scorecards) (Moving work between courts, D35)
- [x] Corrections and last-minute changes (Last-minute changes)
- [x] Flags inbox and oversight dashboard (`Floor Board`) with estimated finish times (Oversight dashboard)
- [x] Paper check via short match codes (`A-12`) or division grid click on printed sheets (Paper record, D6, D43)
- [x] Head-table awards overview with confirmed and pending placings for individual and team divisions (plus optional Spirit / *Kantosho* award)
- [x] Spreadsheet export templates (D17)

**Gate:** shadow run at a multi-court club tournament; results match the official paper record *(automated 3-court LAN/USB transfer, race, and offline-force convergence gate passed in `internal/sync/phase5_gate_test.go`; physical multi-court club shadow run still pending).*

## Phase 6: Full feature set

- [ ] Formal team divisions: team registration, order modes, substitutions (Team matches)
- [ ] Consolation ladders and feed-rules UI, including live reporting order between main rounds (Feed rules, D9, D37)
- [ ] Dojo separation and seeding in draws (Draw rules) *(dojo separation & re-shuffle shipped in UI; manual competitor seeding UI pending)*
- [ ] Shinpan assignment and rotation; youth name privacy; day-of check-in desk; phone results page; shinai inspection log (Additional features)
- [x] Optional Spirit award (kantosho) selection by division, including who selected the competitor (Awards)
- [ ] Printing: court sheets, pool sheets, bracket posters, placings, certificates *(blank court sheets and print-friendly results/placings shipped; bracket posters and certificates pending)*
- [ ] Fire TV / Google TV kiosk app; Raspberry Pi image (Streaming devices)
- [ ] Internationalized UI: French, then Japanese (D14)
- [ ] Statistics and audit export

**Gate:** shadow run at a large event (e.g. Steveston) driving spectator TVs.

## Phase 7: Primary use

- [ ] The organizer may make the software the official record, with paper as backup (D6)

## Later and exploratory (not scheduled)

- MCP server for AI-assisted registration proposals from messy emails/PDFs (Registration, D18)
- Compact binary sync wire codecs (CBOR/varint, 16-bit UUID tables, delta HLCs) and per-device truncated MACs if a slow radio link ever requires them (D20, D21)
- Announcer's desk with editable read-aloud scripts for court calls and hall notices, followed by optional offline speech through the venue PA
- Registration website feeding the inbox; direct Google Sheets link (D18)
- Court PINs or approval on the shunin's phone (D11)
- Much later, explore a shushin-facing electronic flip board based on the physical cards. Each side shows one red or white point card and a yellow card for its outstanding hansoku. In a standard sanbon-shobu bout a second point ends the bout, so a second point card adds no information for the shushin.
- Recording individual shinpan flags against decisions, for training
- Native Go PDF generation without a browser (D27)
- Federation results formats beyond export templates (D17)
- Backup links outside Wi-Fi bands: powerline, Wi-Fi HaLow *(915 MHz Waveshare SX1262 LoRa shipped in Phase 3, D21)*
