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
- Repository scaffolded: Go module `github.com/kevin-buckham/shinpanda`, empty `internal/core` and `internal/store` packages with placeholder tests, lint config, Apache-2.0 licence. No domain code yet.
- Git remote: https://github.com/kevin-buckham/shinpanda (branch `main`).

## Environment

- Maintainer develops on macOS (Apple Silicon) and a Framework laptop running Pop!_OS. Go 1.27.1 on macOS.
- `golangci-lint` is not installed yet (`brew install golangci-lint`). `go test`, `go vet`, and `gofmt` work.
- Builds must stay `CGO_ENABLED=0` so Windows, macOS, and Linux binaries cross-compile from any machine.
- The maintainer's MuninnDB memory server (an MCP server used for cross-session memory) may be unavailable; the docs in this repo are the source of truth.
- AI agents write the code; the maintainer reviews, tests at the club, and signs releases.

## Next steps

1. **Write the Phase 1 implementation plan** (`docs/plans/`) from the Phase 1 checklist in `docs/ROADMAP.md`, covering:
   - Event envelope, event types as a closed set, signing (Ed25519).
   - Hybrid logical clock.
   - Append-only log and fold to derived state; merge as set union.
   - Entities and IDs: competitor (international name model), club record and members, division, stage, match, team.
   - Derived views: round robin standings with configurable tiebreaks, single elimination with byes, point-match team results, kachinuki.
   - SQLite store (`modernc.org/sqlite`, WAL), atomic writes, backups.
   - Golden-file tests: pool of 5, 37-person bracket with byes, team match with daihyosen, club red/white with uneven teams; property tests for convergence and determinism.
2. **Phase 1 gate:** a recorded 300-competitor tournament replays deterministically from the log.
3. **Then Phase 2:** the single-laptop club session (see DESIGN.md, MVP scope and phases), including results export to Excel, CSV, and PDF (D27). Decide the UI framework (Svelte or React) at the start of Phase 2.

## Still open

- Japan: required results paperwork (unconfirmed; export templates are the plan).
- Backup link outside Wi-Fi bands: prototype powerline, Wi-Fi HaLow, and SX1262 at a real venue (Phase 3+).
- Windows laptop verification checklist (DESIGN.md, Implementation notes) before volunteer laptops are used.
- UI framework choice (Svelte or React), at the start of Phase 2.
