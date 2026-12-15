# UX, Code & Future Plans Review (2026-12-11)

Working document capturing the review of Shinpanda's Phase 2 embedded club desk (`web/src/`), Go backend (`cmd/shinpanda/`, `internal/session/`, `internal/store/`, `internal/core/`), and future plans (`docs/ROADMAP.md`, `docs/DESIGN.md`, `docs/DECISIONS.md`).

Each item has a **Decision / Conclusion** slot to be filled in as we discuss them one by one.

---

## Summary of Strengths to Preserve

- **Pure, deterministic core (`internal/core/`):** Zero I/O, `time.Now()`, or goroutines; exhaustive event switching; rules flag rather than reject reality.
- **SQLite durability (`internal/store/`):** Trigger-based projection invalidation (`schema.go`, `projection.go`, `writer.go`), atomic idempotent writes, crash-safe backups.
- **Strong visual design drafts (`docs/design-drafts/`):** High contrast, clear red/white split, nafuda prominence, spectator TV ergonomics (no countdown clock, centre `×` reserved for confirmed draws).
- **Human-gated phases:** Testing against paper with a first-time volunteer at UVic before moving to Phase 3.

---

## Part 1: New-User UX & Usage Review

### UX-1. Landing & Mental Model: "Whiteboard" vs Prepared Club Day
- **Finding:** Opening a new session in `web/src/app.jsx` lands straight on **Divisions** (`Juniors`/`Adults`, format pickers, changeover/time-budget math, 5-a-side team lineups) with a 6-tab bar (`Divisions`, `Competitors`, `Court`, `Reporting order`, `Draw`, `Results`). `Start a bout` is an underlined side link. `DESIGN.md` promised a zero-setup Whiteboard sheet, while `D40` folded it into a prepared-session workflow.
- **Suggestion:** Split the entry cleanly on Welcome (or session creation) into:
  1. **Quick Whiteboard** — straight to two names + score, with an optional upgrade to organize into a draw later.
  2. **Plan a Club Day** — guided flow (`Roster` → `Divisions & Draws` → `Court`) where draw/order/results tabs stay unobtrusive until a draw exists.
- **Decision / Conclusion:** Agreed on two clear entry doors on Welcome:
  1. **Quick bouts (Whiteboard)** — opens directly to live 2-name scoring with minimal chrome, with an option to upgrade/organize already-entered names into a draw anytime.
  2. **Plan a taikai (tournament)** — unified guided setup (pairing the kendo term *taikai* with *(tournament)* per `D5`) that scales smoothly via presets/progressive disclosure from a simplified 1-court club competition to a full multi-court taikai, keeping post-draw tabs (`Reporting order`, `Draw`, `Results`) unobtrusive until a draw or bout exists.

---

### UX-2. Live Court Visual Contrast & Newcomer Target Hints (`web/src/Court.jsx`)
- **Finding:** Compared to `docs/design-drafts/court-first.png` and `scoresheet.png`, the live embedded court (`Court.jsx` + `court.css`) uses a faint pink Red card (`#fff4f0`) and puts all 5 buttons (`M · men`, `K · kote`, `D · do`, `T · tsuki`, `△ · hansoku`) in one compact flex row with no plain-language target hints (violating `D5`) and no visual separation between scoring strikes and fouls.
- **Suggestion:** Port the strong red/white visual split and 2×2 strike layout + separate Hansoku button from `court-first.png`, and pair kendo terms with concise newcomer subtitles (`Head`, `Wrist`, `Torso`, `Throat`, `Penalty · 2 = opponent ippon`).
- **Decision / Conclusion:** Agreed:
  - Port the high-contrast Red vs White court layout (`court-first.png` style) with a 2×2 ippon grid and visually separated Hansoku button for the scorer desk.
  - Add a **Flip left/right** desk-only display toggle so left on screen matches the competitor on the scorer's physical left without changing Red/White identity in the match log.
  - Keep strike buttons clean by default (`M · Men`, `K · Kote`, `D · Do`, `T · Tsuki`) with an optional newcomer hints toggle/glossary for English target hints; always label Hansoku unambiguously (`△ Hansoku (foul on Red/White)` + `2 fouls = +1 opponent`) to prevent side confusion.
  - Keep scorer desk UI ("use") distinct from external displays (competitors, shinpan, spectators), and support selectable external display formats in Phase 4 (FIK/AJKF standard vs improved/modern spectator-friendly display; carry into `PLAN-4`).

---

### UX-3. Live Undo Ergonomics & Invalid Reason Combinations (`web/src/Court.jsx`, `internal/session/court.go`)
- **Finding:** Undoing a typo requires 5 steps: expand `<details>` ("Undo or cancel a mark") → select mark from dropdown → pick reason → type initials → submit. The dropdown allows invalid combinations (`Torikeshi` on Hansoku, `Withdrawn hansoku` on a point) that fail on submit in `internal/session/court.go`.
- **Suggestion:** Provide a one-click **Undo last mark** button (like `scoresheet.png`) for immediate typo fixes, keep formal Torikeshi / historical mark edits in a secondary drawer, and filter valid reasons by selected mark type.
- **Decision / Conclusion:** Agreed—fast, frictionless undo is high priority (common to accidentally tap Men when it was Kote, or get a Torikeshi call):
  - Add a visible one-click **Undo last mark** button right on the court (no confirmation modal; appends a mistaken-entry correction to the log).
  - Let the scorer click any recorded mark chip (or open a compact edit action) to quickly **change target** (e.g., Men → Kote), **mark Torikeshi** (points only, displayed struck-through like paper), **withdraw hansoku** (fouls only), or **remove as mistaken entry**—never offering invalid reason/mark combinations.

---

### UX-4. Mandatory Volunteer Initials on Every Single Bout (`web/src/Court.jsx`)
- **Finding:** `Volunteer initials` is `required` with `autoComplete="off"` on every bout confirmation. Retyping initials 40–100 times in a club day trains volunteers to enter `"a"` or `"."`, ruining audit value, while silently caching initials without visibility risks Volunteer B signing as Volunteer A after a shift change.
- **Suggestion:** Add a persistent top-bar badge (`Scoring as: KB · Switch volunteer`) used automatically for routine confirmations; require explicit fresh initials only on **corrections** and **referee/shunin overrides**.
- **Decision / Conclusion:** Agreed, with two important refinements:
  - **Organizer-configurable setting for any event size (aligns with "Organizer decides"):** Support a session/taikai setting for volunteer sign-in/attribution (e.g., `Not required` / `Corrections & overrides only` / `All bouts & corrections`).
    - Default for **Quick bouts (Whiteboard) & Club/in-house**: `Not required` (optional only; never blocks scoring, undo, or confirmation).
    - Default for **Full taikai**: `All bouts & corrections` (or `Corrections & overrides only` if organizer prefers), using a visible top-bar pill (`Scoring as: KB · Switch`) so routine bouts never force retyping, while post-match corrections and shunin/referee overrides explicitly confirm who approved them.
  - **Record full names, display initials:** Store the volunteer's/shunin's **full name** (e.g., `"Kevin Buckham"`) in the event log and audit history, while displaying compact initials (`KB`) in tight UI views (with full name in logs/tooltips). Update `D11`/`D30` accordingly when implemented.

---

### UX-5. Result Confirmation Form Always Exposed & Wiped on Every Tap (`web/src/Court.jsx`)
- **Finding:** `ResultForm` is shown open below the court starting at 0–0, and `key={String(b.marks?.length) + String(paper)}` remounts the form on every single strike button tap—wiping anything typed in it.
- **Suggestion:** Keep confirmation tucked behind a clear **"Finish / Confirm bout"** action until a deciding point is scored, the clock expires, or the volunteer clicks it; open it cleanly with the likely outcome pre-selected and without losing form state.
- **Decision / Conclusion:** Agreed: hide the confirmation form during active play behind a secondary **"Finish / Confirm bout"** button (for early finishes or untimed bouts); automatically surface a clean confirmation strip with the displayed leader pre-selected once a deciding point is scored or the timer reaches `0:00`, updating reactively without remounting or losing form state.

---

### UX-6. Bout Timer Hidden & Raw-Seconds Input (`web/src/Timer.jsx`)
- **Finding:** The timer is collapsed inside `<details>` ("Bout clock · Regulation"), resets via browser `window.confirm()`, edits duration in raw **seconds** (`180` instead of `3:00`), and stores state in `sessionStorage` (lost if the tab closes).
- **Suggestion:** Render a slim inline timer bar directly above the scorecards (with a session-level toggle if using a physical stopwatch), use `mm:ss` or presets (`2:00`, `3:00`, `4:00`), and avoid `window.confirm()`.
- **Decision / Conclusion:** Agreed (the club previously used phones and may now use the browser timer):
  - Show a slim inline timer bar directly above the scorecards by default (with a quick toggle to hide it when using a separate physical stopwatch).
  - Big Start/Stop target + Spacebar shortcut (when not focused in an input) for fast *yame*/*hajime* control, plus clear **Prepare Encho** when regulation ends tied.
  - Edit duration in `mm:ss` or presets (`2:00`, `3:00`, `4:00`) via a `Timer setup` popover, use an inline two-click reset instead of `window.confirm()`, persist clock state in `localStorage` across accidental tab reloads, and consider an optional expiry sound toggle (default off/quiet for multi-court halls).

---

### UX-7. Missing Real-World Bout Actions: Swap Sides, Hantei, Kiken, Encho (`web/src/Court.jsx`, `internal/session/court.go`)
- **Finding:**
  - No **Swap Red / White** action for competitors who line up in the wrong tasuki (`DESIGN.md` includes it; Phase 2 doesn't).
  - `ResultForm` and `internal/session/court.go` (`setDecision`) only expose `points`, `hikiwake`, and `fusen`—not `hantei`, `kiken` (with cause/doctor clearance), or `encho`. Recording a winner on a tied bout currently submits `OutcomePoints` and triggers two false-alarm rule-violation flags in `internal/core/outcome.go`.
- **Suggestion:** Wire `hantei`, `kiken`, `encho`, and `swap red/white` through `internal/session` and `Court.jsx` before the club rehearsal.
- **Decision / Conclusion:** Agreed:
  - Wire **Hantei**, **EnchoStarted**, and **Swap Red/White tasuki** now (before/for Phase 2—all are quick and prevent real errors/false flags).
  - Include **Kiken** if quick since `internal/core` already models it (tucked under *"Other outcomes"*), without letting doctor-clearance UI block the UVic rehearsal (UVic has never had a kiken).

---

### UX-8. Roster Paste, Name-Part Parsing & Late-Arrival Flow (`web/src/Preparation.jsx`)
- **Finding:**
  - "Add a list" surfaces comma separator rules, source name order (`Full names only` / `Family name first` / `Given name first`), and two-column spreadsheet hints before the user has typed anything.
  - Registering a late arrival into an already-drawn division saves them silently; the volunteer must notice and reopen their row (`Edit / place late arrival`) to actually schedule them.
- **Suggestion:** Start with a clean paste box + live preview; only ask about commas when commas appear; tuck name-part splitting behind an optional expandable section. Immediately show an inline **"Place [Name] into [Division] now"** banner when adding someone after a draw exists.
- **Decision / Conclusion:** Agreed:
  - Simplify **Add a list** to a clean paste box + live preview; only reveal the comma-separator prompt when commas are actually detected, and tuck name-part splitting (`Name order options`) into a collapsible section.
  - When registering someone into an already-drawn division, immediately surface an inline **"Place [Name] into [Division] now?"** action card with placement choices (plus "Leave unplaced for now") so latecomers aren't left stranded.

---

### UX-9. Absence / Forfeit Triage & Result-Entry Labels (`web/src/Preparation.jsx`, `Absences.jsx`, `app.jsx`)
- **Finding:**
  - Volunteers face 4 separate concepts (`Not ready`, `Withdrawn` + separate `Accept schedule revision`, `Fusen`, `Kiken`) without plain-language guidance.
  - Three similar button labels (`Score live`, `Enter result`, `Enter referee result`) plus `Enter paper result` with two overlapping checkboxes (`Include score totals` / `Enter marks`).
  - Queue rotation on skip (`Q3, Q4, Q1, Q2`) can surprise tables that just wanted to delay `Q1` by one bout.
- **Suggestion:** Add a plain-language absence triage prompt; simplify result entry to **Score live** vs **Record from paper** (radio: *Winner only* / *Final score* / *Full marks*); consider distinguishing "Run Q3 next (keep Q1 right after)" vs "Start round from Q3".
- **Decision / Conclusion:** Agreed on all three:
  - Replace raw availability dropdowns with plain-language triage (**Ready**, **Temporarily away**, **Withdrawn** with immediate inline schedule-revision prompt) plus clear on-court labels for **Fusen** and **Kiken**.
  - Standardize result-entry buttons to **`Score live`** and **`Record from paper`**, and replace the dual checkboxes with a single 3-way choice (**Winner only** / **Final score** / **Full marks**).
  - Keep skipped/delayed bouts up next by default (`Q3 → Q1, Q2, Q4`), with an optional *"Start round from here (rotate earlier bouts to end)"* choice when intentionally starting mid-sheet.

---

### UX-10. App Chrome, Navigation, Practice Mode & In-App Glossary (`web/src/app.jsx`, `cmd/shinpanda/main.go`, `status.html`)
- **Finding:**
  - Top-right **Quit** button immediately kills the server with zero confirmation.
  - Navigating to `/status` leaves the SPA and returns to Welcome rather than the active session.
  - Ephemeral port (`127.0.0.1:0`) means closing the tab leaves a silent background server and relaunching spawns a second instance.
  - **Practice mode** and **Newcomer UX / in-app glossary** are still unchecked in Phase 2 despite being part of the Phase 2 gate.
- **Suggestion:** Confirm Quit (especially with an active bout), keep `/status` returnable to the active session (or inline in SPA), add single-instance handoff (relaunch focuses/opens existing server), and ship a lightweight 1-click sandbox Practice Mode + newcomer glossary before volunteer handoff.
- **Decision / Conclusion:** Agreed on all four for Phase 2:
  - Add confirmation before **Quit** (extra-clear warning if a bout is currently live).
  - Keep **Laptop status** inline in the SPA (or preserve a return link to the active session).
  - Add single-instance lock/port handoff so relaunching focuses/opens the existing local server in the browser (plus a warning if run directly from removable media).
  - Ship a 1-click resettable **Practice Mode** sandbox on Welcome (~8 fictional entrants + short walkthrough checklist) and a lightweight **Glossary / Help** drawer in the header.

---

## Part 2: Code & Architecture Review

### CODE-1. Parallel `Practice*` Event Model in `internal/core/practice.go`
- **Finding:** 7 separate `Practice*` event types live in `internal/core/practice.go` (527 lines) with hardcoded English group names (`"Juniors"`, `"Adults"`, `"Team 1"`, `"Team 2"`), browser UX error strings (`"settings changed in another window..."`), and UI optimistic-lock fields (`Expected`, `InitialDate`) in signed events. `PracticeRosterChanged` mutates `Competitors` without updating `fieldHistory` LWW tracking (`tournament.go`), risking merge divergence with `CompetitorEdited` under multi-device sync.
- **Suggestion:** Decide whether `Practice*` events should be retired/mapped onto standard tournament events before Phase 3 sync, or explicitly bounded and made LWW-compatible, and move UI strings/DTOs out of `internal/core`.
- **Decision / Conclusion:** Agreed to **refactor and converge now** (no external users or production logs exist yet, so now is the cheapest and cleanest time):
  - Retire the parallel `Practice*` event types and emit canonical tournament events (`TournamentCreated`, `DivisionCreated`, `CompetitorRegistered`/`CompetitorEdited`, `StageCreated`, `DrawCommitted`, etc.) for Quick Whiteboard, Club/in-house, and Full taikai alike—fulfilling `D3` and `UX-1`.
  - Move hardcoded default division presets, browser UX error messages, and UI optimistic-lock checks out of `internal/core` into `internal/session` / UI presets.
  - Ensure all competitor edits go through standard LWW `fieldHistory` tracking and standardize JSON naming in core events.

---

### CODE-2. Backup Recovery & Multi-Court Blockers in `internal/session/`
- **Finding:**
  - `session.go:211` hardcodes `device: core.DeviceID(id)`, conflicting with `store.ActivateWriter` requiring a fresh `DeviceID` on backup restore.
  - History sorting (`session.go:372`) and queue rotation (`board.go:347`) compare raw per-device `Seq` numbers instead of HLC / canonical log order—breaks on backup restore (new device starts at `Seq=1`) or a second court.
  - `session.go:351-353` returns a hard error (`"multiple bouts underway on the court"`) if >1 bout is active, which bricks `GET /api/sessions/{id}` and marks the session `Unavailable` once 2+ courts run concurrently.
  - `freeCourt` (`court.go:79-86`) checks all matches globally rather than scoping to the local court; `HasLocalRequest` checks only local SQLite receipts rather than canonical `AppliedRequest`.
- **Suggestion:** Scope active-bout checks per court, order by HLC/canonical order instead of `Seq`, and decouple local writer `DeviceID` from tournament/session ID.
- **Decision / Conclusion:** Agreed—bundle into the `CODE-1` `internal/session/` refactor now:
  - Generate and store a distinct writer `DeviceID` independent of the tournament/session ID so backup recovery (`store.ActivateWriter`) is unblocked (full end-to-end backup restoration / standby promotion UI emitting `MainChanged` + `CourtDeviceChanged` ships with Phase 3 recovery tooling per `PLAN-3`).
  - Order bout history and queue events by HLC / canonical log order instead of raw per-device `Seq`.
  - Scope active-bout checks, `courtID` resolution, and `freeCourt` per `CourtID`.
  - Use canonical `AppliedRequest` for retry idempotency.

---

### CODE-3. Elimination Round Mislabeling Bug (`internal/session/board.go`)
- **Finding:** `board.go:268-278` names elimination rounds by counting non-bye bouts (`4 → Quarterfinal`, `2 → Semifinal`, `1 → Final`). Brackets with byes (e.g., 12 or 20 entrants) can have 4 active bouts in Round 1 and get mislabeled `"Quarterfinal"` alongside the real quarterfinals.
- **Suggestion:** Derive round names from `totalRounds - round` (distance from the final) rather than active bout count.
- **Decision / Conclusion:** Agreed—fix now: derive elimination round labels from `maxRound - round` (`0 → Final`, `1 → Semifinal`, `2 → Quarterfinal`, otherwise `Round N`, keeping `"Opening pair N"` for `opening-split` round 1) and add regression tests for 12- and 20-entrant brackets with byes.

---

### CODE-4. Performance, Memory & Lock Contention (`tournament_snapshot.go`, `session.go`, `store.go`)
- **Finding:**
  - `TournamentSnapshot()` (`internal/core/tournament_snapshot.go`) JSON-marshals/unmarshals the entire `TournamentState` on every `CurrentTournament()` call, and risks silently dropping unexported/`json:"-"` fields.
  - Every live button tap rebuilds the full `sessionDetail` via `l.view()`, including N+1 `CurrentBout` + `RecordedEvent` SQLite queries and double `boardFor()` passes.
  - `Service.List()` opens and caches every historical session's `*store.Store` permanently in `s.logs` (unbounded FD/memory leak).
  - `_txlock=immediate` causes pure reads (`CurrentTournament`, `PublicTrust`, `GET /api/sessions/{id}`) to take exclusive SQLite write locks; `Service.Get` even mutates the event log (`PracticeTimingChanged`) on read.
- **Suggestion:** Replace JSON-roundtrip snapshotting with explicit struct cloning or read-only views; eliminate N+1 queries in `l.view()`; avoid keeping all historical session DBs open from `List()`; use read-only transactions for read paths and stop mutating on `GET`.
- **Decision / Conclusion:** Agreed—implement now:
  - Replace JSON-roundtrip `TournamentSnapshot()` with explicit, lossless deep cloning of `TournamentState` (tested for mutation isolation and preservation of `Withdrawn`/`CheckedIn` and nested slices/maps).
  - Track `ConfirmedOperator` and `LatestOperator` directly on `core.Match` during fold so `l.view()` reads full verified `Match` data directly from `TournamentState` with zero N+1 `CurrentBout` / `RecordedEvent` queries, and reuse `boardFor()` without double-building.
  - Keep `Service.List()` from permanently caching every historical session DB in `s.logs` (open temporarily when rebuilding a missing/stale summary, then close; bound cached handles).
  - Use read-only SQLite transactions (`BeginTx(..., &sql.TxOptions{ReadOnly: true})`) for pure read paths in `internal/store` (`CurrentTournament`, `PublicTrust`, `RestoreLog`) and `Service.Get`/`Service.List`, and stop mutating the event log on `GET`.

---

### CODE-5. HTTP API Shape & Structured User-Facing Errors (`cmd/shinpanda/session_http.go`, `court_api.go`)
- **Finding:**
  - ~18 commands are multiplexed through one flat `command` struct on `POST /api/sessions/{id}` with inconsistent JSON tags (`camelCase`, `snake_case`, and untagged `courtCommand`).
  - `finish()` maps nearly every error to `409 Conflict` and leaks raw Go/SQLite errors (`"scan event: sql: no rows..."`) straight into the volunteer UI.
  - `applyCourt` calls `s.Get(id)` outside `s.Result`'s lock (TOCTOU + double lock) just to map `"red"`/`"white"` to IDs.
  - `court_api.go` duplicates hansoku-to-ippon math and doesn't handle `core.EnchoStarted` in `projectMarks`.
- **Suggestion:** Introduce typed error categories (`validation`, `stale_revision`, `conflict`, `internal`) with plain-language UI messages, move side-to-ID resolution inside `session.Service`, and standardize JSON tags (or split endpoints cleanly as Phase 3 grows).
- **Decision / Conclusion:** Agreed—implement now while preserving full compatibility with `web/`:
  - Add explicit `json` tags on `courtCommand` and separate `POST /api/sessions` creation decoding from session-action decoding so unrelated fields are rejected cleanly.
  - Introduce typed error kinds in `internal/session` (`validation` → 400, `not_found` → 404, `stale_revision` / `conflict` → 409, `internal` → 500) and return structured `{"error": "...", "code": "..."}` with clean user-facing messages (never leaking raw SQLite errors).
  - Move `"red"`/`"white"` mark resolution for paper/correction entries inside `session.Service` to eliminate the TOCTOU + double-lock `s.Get(id)` call in `applyCourt`.
  - Add `BoutScore.Totals()` in `internal/core` (removing duplicated hansoku-to-ippon math in `court_api.go`) and handle `core.EnchoStarted` cleanly in `projectMarks`.

---

### CODE-6. Smaller Reliability Bugs Spotted
- **Finding:**
  - Unchecked `l.date[:10]` slice in `session.go:327` and `preparation.go:119` (panic hazard).
  - `Create()` and `List()` touch `s.catalog` outside `s.mu` while `Close()` locks `s.mu` and closes it.
  - Corrupt `settings.json` cannot be repaired via `POST /settings` on `/status` because `saveSettings` calls `readSettings` first.
  - `main.go` catches `os.Interrupt` but not `SIGTERM`, and if `session.Open` fails it exits without waiting for the startup-check goroutine to clean up its scratch dir.
  - `UndoMark` switches on English UI copy (`"Torikeshi (referee cancelled point)"`) and stores it verbatim in signed events.
- **Suggestion:** Fix as a small hardening pass (use enum/code for undo reasons, guard date slicing, lock `s.catalog`, allow overwriting corrupt settings, catch `SIGTERM`, await `s.done` on startup failure).
- **Decision / Conclusion:** Agreed—implement now:
  - Guard date formatting with a safe helper (no unchecked `[:10]` slice).
  - Protect `s.catalog` operations in `Create()` and `List()` with `s.mu` (race-free with `Close()`).
  - Keep `saveSettings` refusing to silently clobber malformed `settings.json` (preserving `TestMalformedSettingsSurviveSave`), and add an explicit **Reset settings to defaults** recovery action on `/status` when `ConfigError != nil`.
  - Catch `SIGTERM` alongside `os.Interrupt` (cross-platform), await `<-s.done` before exiting if `session.Open` fails, and clean up redundant `os.UserConfigDir()` call on Windows in `dataFolder()`.
  - Canonicalize `UndoMark` reason codes (`"mistake"`, `"torikeshi"`, `"withdrawn_hansoku"`) in signed events while still accepting the existing English UI strings at the boundary.
  - Fsync the destination parent directory on POSIX after `publishBackup` in `internal/store`.

---

## Part 3: Future Plans & Roadmap Review (Phases 2–6)

### PLAN-1. Phase 3 Sync Wire Format: Defer Speculative LoRa Complexity (`DESIGN.md`, `D20`, `D21`)
- **Finding:** `DESIGN.md` specifies custom varint/CBOR codecs, 16-bit UUID lookup tables, delta HLCs, and dual Ed25519/truncated-MAC auth modes for 0.3 kbps LoRa, even though LoRa is exploratory. A full 300-entrant log gzipped as JSON is ~100–300 KB.
- **Suggestion:** Ship Phase 3 LAN & USB sync using plain gzipped JSON of existing signed envelopes; defer compact wire codecs and truncated MACs unless a real radio venue test demands them.
- **Decision / Conclusion:** Agreed—update `DESIGN.md`, `DECISIONS.md` (`D20`/`D21`), and `ROADMAP.md`: Phase 3 LAN and USB sync use plain gzipped JSON of existing signed envelopes; move custom compact wire codecs, 16-bit UUID tables, and truncated-MAC radio auth to *Later/exploratory* until a real radio deployment exists.

---

### PLAN-2. Defer Phase 3 MCP Server (`ROADMAP.md`, `D18`)
- **Finding:** Building and securing an MCP server inside the critical Phase 3 multi-court sync milestone serves a tiny power-user slice while adding maintenance burden.
- **Suggestion:** Move MCP to *Later/exploratory* and focus registration effort on bulletproof Excel/CSV + Google Forms import and Phase 2's Excel/CSV/Print-PDF results export.
- **Decision / Conclusion:** Agreed—move MCP server from Phase 3 to *Later/exploratory* in `ROADMAP.md` and `DECISIONS.md` (`D18`), keeping registration focused on Excel/CSV + Google Forms import and Phase 2 results export.

---

### PLAN-3. Simplify Enrollment, Paper-Check Lookup, USB Sync & Standby Main Recovery (`DESIGN.md`, `D29`, `D32`)
- **Finding:**
  - Holding laptop lid webcams up to screens (Phase 3 QR enrollment) or crumpled paper sheets (Phase 5 paper check) is physically awkward in a gym and hits browser camera permission prompts.
  - `D32` expects volunteers to keep and use a detached private recovery key file (`BackupMain`) during a dead-laptop emergency.
  - Continuous USB mount watching triggers macOS permission prompts and Windows safe-eject locks.
- **Suggestion:**
  - Enroll devices via a **6-character LAN pairing code** or a single `.shinpanda-enroll` USB file.
  - Pre-enroll one designated **standby main laptop** at setup so promotion is one click with its already-enrolled key.
  - Verify paper sheets via **short match codes (`A-12`) / division grid click** rather than per-match QR scanning.
  - Scan removable drives on demand when the user clicks **"Sync with USB"** (+ standard file picker).
- **Decision / Conclusion:** Agreed—update `DESIGN.md`, `DECISIONS.md` (`D29`/`D32`), and `ROADMAP.md` to adopt all four simplifications (6-char LAN pairing code or `.shinpanda-enroll` USB file; pre-enrolled standby main laptop for 1-click promotion with detached recovery key as optional offline backup; short match codes / division grid click for paper checks instead of webcam QR scanning; on-demand "Sync with USB" + file picker instead of continuous OS mount watching).

---

### PLAN-4. Phase 4 Multi-TV `--app` Window Choreography & Wails Fallback (`DESIGN.md`, `D22`)
- **Finding:** Launching multiple Edge/Chrome `--app` windows with `--window-position` and `--user-data-dir` is fragile across Windows DPI scaling, HDMI unplug/sleep, and first-run Edge prompts.
- **Suggestion:** Standardize on **one HDMI TV per court laptop** (drag `/tv` browser tab once + in-page Fullscreen button + auto-reconnect) and cheap browser-at-URL boxes (Raspberry Pi / mini PC) for hall/extra TVs; drop the Wails v3 fallback idea.
- **Decision / Conclusion:** Agreed—update `DESIGN.md`, `DECISIONS.md` (`D22`), and `ROADMAP.md`: standardize on one HDMI TV per court laptop (drag `/tv` tab once + in-page Fullscreen + auto-reconnect) plus inexpensive browser-at-URL devices for extra/hall TVs; drop multi-TV `--app` window-positioning choreography and Wails v3 fallback; include selectable external display formats (FIK/AJKF standard vs improved/modern spectator display, per `UX-2`).

---

### PLAN-5. "No Admin Rights" vs Windows Public Wi-Fi Firewall (`D19`, `D25`, `DESIGN.md`)
- **Finding:** Any hub laptop (main table or court serving TVs/phones) on venue Public Wi-Fi needs a Windows **admin** to click Allow once; a non-admin dismissing the prompt creates permanent block rules. Windows SmartScreen/Smart App Control also remains untested.
- **Suggestion:** Run the Windows verification checklist early (before volunteer laptops enter the picture), document clearly that hub laptops need admin OR a **dedicated travel router set to Private network** as the standard multi-court kit.
- **Decision / Conclusion:** Agreed—update `DESIGN.md`, `DECISIONS.md` (`D19`/`D25`), and `ROADMAP.md` to clearly document the Windows hub-laptop firewall reality, recommend a dedicated travel router configured as a Private network as the standard multi-court kit, and run the Windows verification checklist early.

---

### PLAN-6. "Fails Like Paper" Gaps: Whiteboard "Attach Later" & Blocking Court Transfers (`DESIGN.md`, `ROADMAP.md`, `D35`)
- **Finding:**
  - `DESIGN.md § Whiteboard mode` promises *"Attach later"* so a court can drop to Whiteboard during an outage and reconcile afterward—but it is absent from `ROADMAP.md`.
  - Under `D35`, transferring unstarted matches between courts blocks the destination until the source court acks, interrupting a busy scorer mid-bout.
- **Suggestion:** Add Whiteboard "Attach later" explicitly to the roadmap (Phase 3/5), and auto-ack transfers of *unstarted* matches when the source court is online (showing a calm non-blocking notice on the source court), reserving manual takeover/confirmation for offline or already-started bouts.
- **Decision / Conclusion:** Agreed—update `ROADMAP.md`, `DESIGN.md`, and `DECISIONS.md` (`D35`): add Whiteboard **"Attach later"** explicitly to Phase 3/5 of `ROADMAP.md`, and auto-ack transfers of *unstarted* matches when the source court is online (with a calm non-blocking notice on the source court), reserving manual takeover/confirmation for offline or already-started bouts.
