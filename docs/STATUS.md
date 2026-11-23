# Status and handoff

Where the project stands and what to do next. Update this file at the end of each work session.

Last updated: 2026-11-23.

## Reading order for a new agent

1. `CLAUDE.md`: principles, invariants, code rules, commands.
2. This file: current state and next steps.
3. `docs/GLOSSARY.md`: kendo and project terms (read before the design if you don't know kendo).
4. `docs/ROADMAP.md`: phases, feature checklists, and gates. Tick items as they ship.
5. `docs/DESIGN.md`: the full design. For Phase 1–2 work, focus on Data model, Tournament structure (especially Club sessions, Late arrivals, Special outcomes), Paper mode, Registration, Implementation notes.
6. `docs/DECISIONS.md`: why things are the way they are. Don't reopen a decision without new information.

## Current state

- Design complete enough to start Phases 1 and 2. All original open questions are resolved except those listed below.
- Go module `github.com/kevin-buckham/shinpanda`. `internal/core` implements signed envelopes, authoring, hybrid logical clocks, quarantine, deterministic event ordering, and version vectors. `internal/store` provides the SQLite event store, atomic writes, manual backups, and restart replay.
- Phase 1a and Phase 1b are complete. Core replay produces club records, tournament rosters, courts, divisions, stages, pools, teams, individual results and pool standings. The five-person pool has a golden fixture. Signed tournament histories converge under partition, duplication and reordering and reproduce their standings after a SQLite restart.
- Post-1b core supports recorded rule snapshots, scheduled entrants and actual bouts, independent team lineups, editable paper scorecards with attributed history, durable idempotent writes, portable public trust, and temporal main/court roles. See D30–D32. The operator UI, account sign-in and verification of external approval receipts are future work.
- Phase 1c adds seeded pool and elimination draws, manual seeds and dojo separation. Winner, loser, pool rank and eligible first-loss feeds follow corrections. The 37-person fixture plays six rounds with 27 byes and 36 actual results. A durable SQLite test changes a semifinal before and after a final was fought.
- Team encounters support point match, kachinuki, daihyosen and repeated lineup positions. A doctor’s clearance is recorded against the injury, even when an opponent’s foul made the injured competitor the winner. Late arrivals can enter an active or new pool, take an open bye, enter a play-in, or join an organizer-selected consolation or friendly activity.
- Phase 1d passed using a checked-in fictional tournament with 300 entrants, four courts, 32 completed pools, a 32-person elimination ladder and a team representative bout. The replay gate reads 1,652 signed events, verifies the pool standings, champion and paper edit, reconciles disconnected courts and reopens SQLite with its stored trust data. The simulator also generates smaller seeded practice events.
- Phase 2's local status window opens in the existing browser. It runs an optional same-volume storage and scoring check once per launch. The app and JSON config share the setting. On this M3 Pro the whole check took 21–31 ms across two smoke-test launches. Free space under 1 GiB, available RAM below 256 MiB, repeated small syncs of at least 250 ms, and a rehearsal score write of at least 250 ms trigger advisories. Windows and Linux have cross-build coverage for this feature and still need a laptop run.
- The durable writer now saves the actual bout, confirmed result and retry receipt with its signed event. CurrentBout reads it directly. Imports or trust changes trigger a verified rebuild on demand. See D34 and the production measurements below.
- Manual backups sync their snapshot before publishing it at the requested path. Automatic backup scheduling remains in Phase 2.
- Device identities and signing keys are scoped to each log (D29). Enrollment tooling will provision these identities. Club member and tournament UUIDs provide links across logs.
- Git remote: https://github.com/kevin-buckham/shinpanda (branch `main`). Push over HTTPS: the maintainer's default SSH key belongs to a different GitHub account without access to this repo.
- The discussion drafts use the red-tie referee panda on ivory from the project’s five logo studies. The GitHub README displays the same wordmark at 144 pixels wide. The gallery shows the full wordmark, and the desks and court TV use the compact referee mark. The two court TV gallery cards use screenshots of the current score-first and call-first layouts. Refresh those images when the TV designs change. Offline PNG assets are in `docs/design-drafts/branding/`. The original studies remain in `docs/branding/logo-ideas/` locally.
- Repository description and topics on GitHub not yet set (candidate: "Offline-first kendo tournament software: run a club practice day or a multi-court taikai, from one laptop to every shiaijo. 🐼").

## Environment

- Maintainer develops on macOS (Apple Silicon) and a Framework laptop running Pop!_OS. Go 1.27.1 on macOS.
- Phase 1 verification uses `go test`, `go vet`, `gofmt`, `golangci-lint`, and no-cgo cross-builds. The linter was installed in a temporary directory for verification.
- Builds must stay `CGO_ENABLED=0` so Windows, macOS, and Linux binaries cross-compile from any machine.
- The maintainer's MuninnDB memory server (an MCP server used for cross-session memory) may be unavailable; the docs in this repo are the source of truth.
- AI agents write the code; the maintainer reviews, tests at the club, and signs releases.

## Next steps

Phase 1 is complete. See the [Phase 1d plan](plans/2026-11-21-phase-1d-tournament-replay.md) for the recorded fixture, replay command and timing methodology.

Plan the first Phase 2 walkthrough around a 15-person UVic roster, with a 10-person example for a smaller practice. Start by pasting the whole roster, scoring a bout and reopening the saved session.

1. **Continue Phase 2 with the single-laptop club session.** Try the [competing desk and court TV drafts](design-drafts/index.html) with a scorer and a waiting competitor. Decide between Svelte and React for the embedded UI. Use the roadmap's first club workflow to connect quick entry, match scoring and paper corrections to the durable writer. Keep court queues keyed by bout ID so Phase 5 can reassign pending work, including whole rounds. D35 allows any table to initiate a routine move and leaves formal sign-off to a future tournament setting.
2. Deliver practice mode and day-results export to Excel, CSV and PDF as part of Phase 2 (D27).

## Still open

- The division reporting projection supports an optional first-loss consolation stage between the first two main rounds (D37). The [Junior kyu desk example](design-drafts/court-first.html?scenario=consolation) has four consolation bouts. Confirm R8 to see its loser fill C4 and its winner fill Q4. Wiring this projection to production desks and TV and the organizer’s setup UI remains open.
- The [four-court](design-drafts/board-first.html) and [seven-court](design-drafts/board-first.html?scenario=seven-courts) Floor Board examples label each current and on-deck assignment with its division. The [free-court example](design-drafts/board-first.html?scenario=free-court) keeps Court B available for the assignment walkthrough.
- The Floor Board’s [Awards](design-drafts/board-first.html#awards) view follows the live example bracket and includes fictional junior, senior and mixed team encounters. It shows shared third, a bronze playoff and results awaiting confirmation. Pool awards await final standings. Optional shunin-selected Spirit awards are on the roadmap.
- On the court desk, Previous bouts appears before the full draw. The quarterfinal example lists its eight completed opening bouts on Court A. Court C shows that it is waiting for semifinalists.
- The discussion drafts now cover direct strike and hansoku entry, Canadian or Japanese marks, first-point circles, and an optional bout clock with a yellow timekeeper flag. The shared 16-entrant example opens in numerical quarterfinal order. Starting Q3 from Reporting order previews Q3, Q4, Q1, Q2 and preserves the draw. The court TV labels the current bout **On court** and the next pairing **On deck**, with the two following matches also visible when scheduled. The separate paper-correction example opens with Q2 already completed. The final is on the right by default, the direction is selectable, and unresolved feeder slots are greyed out. The 16-person example uses fictional names informed by the [Vancouver tournament results](https://www.vancouverkendoclub.com/events/tournament/) and [Renbu’s results archive](https://renbudojo.com/tournament-results/). The fictional entrants use B.C. event dojo codes, including UBC, SFU, VAN and YOU. Registration design allows different printed abbreviations for the same dojo at different tournaments. Each competitor’s affiliation appears on on-deck calls and follows them through the draw. All three desk drafts group **Timer setup** and **Scorecard marks** beside the division name below the desk title. The TV presenter toolbar includes scorecard notation. The 1–2 dan timer uses 3:00 regulation and one 2:00 encho. Timer setup also offers unlimited encho, normally in 3:00 periods. Each period stops at zero and the timekeeper starts the next when the shushin resumes. **Prepare encho** stays with the live clock. The junior desk preset uses 2:00 regulation and 1:00 encho. Duration edits keep elapsed time, while a confirmed reset restores the active period. A stopped clock turns the panel yellow. Expiry adds three slow pulses, with a steady signal for reduced motion. The desk prompts for result confirmation at two ippon in regulation or on a deciding encho point. Each desk preselects the displayed leader. Volunteers can override the selection or choose the referee’s decision for a tied elimination bout. All three live desk drafts offer Undo last entry and let the volunteer choose an earlier mark. The history distinguishes a mistaken entry, a referee’s torikeshi, and a withdrawn hansoku, with the correcting volunteer’s initials. A shushin-facing electronic flip board is a separate, unscheduled idea based on the physical point and penalty cards.
- The [scoresheet draft](design-drafts/scoresheet.html) shows one bout per row with names, event dojo codes, chronological ippon and separate outstanding hansoku. Signed corrections are available from completed rows, including outcomes recorded from totals alone. A feeder under review waits for reconfirmation before the next court calls that pairing. The [score-first](design-drafts/court-tv.html?layout=score) and [call-first](design-drafts/court-tv.html?layout=call) TVs flank a single off-white, ruled score panel with red and white name panels. The names and ippon share one horizontal row, with short writing lines under the six point positions. Outstanding hansoku line up with the dojo affiliations below. A centre × follows a confirmed draw. The charcoal call-first view leads with the next three pairings when available. Both TVs can swap the left tasuki to match the physical court. The desks and TVs share an event preference for circling each side’s first point or just the opening point. Try both from the actual competitors’ waiting area before settling on the public display.
- The proposed announcer’s desk is unscheduled. The design covers human-readable PA scripts first and optional offline spoken playback later. At a club trial, check whether the announcer and on-deck display direct competitors to the same court after a move.
- Measure the durable writer and startup rehearsal on a club laptop. On the M3 Pro, production medians were 0.329 ms for a live point and 1.279 ms for a correction, including commit. The slowest calls after importing the fixture reached 114.5 ms and 183.2 ms respectively. See the [benchmark method and results](plans/2026-11-21-phase-1d-tournament-replay.md#production-writer). Partitioned retries referring to a discarded duplicate score event can require human review.
- Phase 5 arbitration must let the main table adopt a flagged non-owner report when a match has no accepted result. Phase 1b supports main-table corrections to an existing confirmed result.
- Japan: required results paperwork (unconfirmed; export templates are the plan).
- Backup link outside Wi-Fi bands: prototype powerline, Wi-Fi HaLow, and SX1262 at a real venue (Phase 3+).
- Windows laptop verification checklist (DESIGN.md, Implementation notes) before volunteer laptops are used.
- UI framework choice (Svelte or React), at the start of Phase 2.
