# Status and handoff

Where the project stands and what to do next. Update this file at the end of each work session.

Last updated: 2026-11-21.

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
- Manual backups sync their snapshot before publishing it at the requested path. Automatic backup scheduling remains in Phase 2.
- Device identities and signing keys are scoped to each log (D29). Enrollment tooling will provision these identities. Club member and tournament UUIDs provide links across logs.
- Git remote: https://github.com/kevin-buckham/shinpanda (branch `main`). Push over HTTPS: the maintainer's default SSH key belongs to a different GitHub account without access to this repo.
- Logo drafts (AI-generated) are in `docs/branding/logo-ideas/`, deliberately not committed; only the chosen logo will be committed, as a clean SVG/PNG.
- Repository description and topics on GitHub not yet set (candidate: "Offline-first kendo tournament software: run a club practice day or a multi-court taikai, from one laptop to every shiaijo. 🐼").

## Environment

- Maintainer develops on macOS (Apple Silicon) and a Framework laptop running Pop!_OS. Go 1.27.1 on macOS.
- Phase 1 verification uses `go test`, `go vet`, `gofmt`, `golangci-lint`, and no-cgo cross-builds. The linter was installed in a temporary directory for verification.
- Builds must stay `CGO_ENABLED=0` so Windows, macOS, and Linux binaries cross-compile from any machine.
- The maintainer's MuninnDB memory server (an MCP server used for cross-session memory) may be unavailable; the docs in this repo are the source of truth.
- AI agents write the code; the maintainer reviews, tests at the club, and signs releases.

## Next steps

Phase 1 is split into four plans: **1a event log**, 1b tournament model, 1c brackets and teams, 1d simulator and the Phase 1 gate.

1. **Write and execute plan 1c:** single elimination with byes, feed rules, reproducible draws, team matches (point match and kachinuki, any size, daihyosen, someone fighting twice), late-arrival placement. Use the recorded kiken cause and affected competitor for subsequent bout eligibility, medical clearance and team forfeits. Golden-file tests: 37-person bracket with byes, team match with daihyosen, club red/white with uneven teams.
2. **Write and execute plan 1d:** tournament simulator and the **Phase 1 gate:** a recorded 300-competitor tournament replays deterministically from the log.
3. **Then Phase 2:** the single-laptop club session (see DESIGN.md, MVP scope and phases), including results export to Excel, CSV, and PDF (D27). Decide the UI framework (Svelte or React) at the start of Phase 2.

## Still open

- Benchmark durable writes at the 300-person simulator gate. The correctness-first path replays signed history inside the write transaction. Partitioned retries referring to a discarded duplicate score event can require human review.
- Phase 5 arbitration must let the main table adopt a flagged non-owner report when a match has no accepted result. Phase 1b supports main-table corrections to an existing confirmed result.
- Japan: required results paperwork (unconfirmed; export templates are the plan).
- Backup link outside Wi-Fi bands: prototype powerline, Wi-Fi HaLow, and SX1262 at a real venue (Phase 3+).
- Windows laptop verification checklist (DESIGN.md, Implementation notes) before volunteer laptops are used.
- UI framework choice (Svelte or React), at the start of Phase 2.
