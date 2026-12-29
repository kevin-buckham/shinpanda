# Shinpanda

Offline-first kendo tournament system.

## Start here

1. `docs/STATUS.md`: current state, environment, next steps.
2. `docs/GLOSSARY.md`: kendo and project terms.
3. `docs/ROADMAP.md`: phases, feature checklists, and gates; the source of truth for scope and progress.
4. `docs/DESIGN.md`: the full design; read the relevant section before changing behaviour.
5. `docs/DECISIONS.md`: why decisions were made and what was rejected; don't reopen one without new information.

`AGENTS.md` points other coding agents (e.g. Codex) here; keep this file the single source of agent instructions.

When a decision changes, update `DESIGN.md` and add or amend the entry in `DECISIONS.md`. Tick features in `ROADMAP.md` as they ship. Update `STATUS.md` at the end of each work session. When a phase, major feature, or user-visible UI/workflow changes, also update `README.md` (status badge, roadmap table, architecture, and live screenshots when UI changes materially), `docs/VENUE-GUIDE.md`, `docs/GLOSSARY.md`, and check the GitHub Pages drafts under `docs/design-drafts/` (including `index.html` and `whiteboard.html`) so public links, status notices, and previews stay accurate.

## Current focus

Phases 1–5 software and live **915 MHz Waveshare SX1262 LoRa** hardware sync are implemented and verified under race testing and cross-builds. Next milestones are physical club/venue rehearsals (LAN, USB, 915 MHz LoRa, 8-hour browser TV soak, Windows verification & hardware-token signing) followed by Phase 6 features (formal team divisions UI, manual competitor seeding UI, shinpan rotation, bracket posters/certificates, TV kiosk apps, i18n). Development runs on macOS and Pop!_OS (Linux), with Windows as a primary target for volunteer laptops.

## Design principles (do not violate)

- **Fails like paper.** No single machine or network failure stops a court.
- **Nothing is overwritten.** All changes are appended events; corrections supersede.
- **Record reality, never block.** Rules guide what the UI offers; they never prevent recording what actually happened. Out-of-rules outcomes are recorded and flagged.
- **Humans resolve ambiguity.** Never silently guess; raise a flag.
- **Courts own their matches.** Only the owning court writes a match result.
- **Easy for newcomers.** Users may be new to kendo and to the software. Plain language beside kendo terms, sensible defaults, undo everywhere, no internal jargon in the club flow.
- **Organizer decides.** Tournament rules (tiebreaks, tie policy, consolation eligibility, team order, etc.) are organizer settings with a sensible default and built-in guidance, never hard-coded.
- **Install nothing.** Ship one signed executable per OS that runs a local web server and opens the existing browser. No installer, no runtime, no system web view, no admin rights.

## Invariants (every change must keep these; property-test them)

- **Convergence:** devices that received the same events derive identical state regardless of order, duplication, or partition.
- **Determinism:** replaying a log reproduces brackets, draws (from the recorded seed), and standings exactly.
- **Ownership:** a non-owner's result never changes derived state without a main-table decision.
- **Rules never reject results:** a result outside the configured rules is still applied and only raises an informational flag.
- **Pack safety:** tampered or foreign update packs are refused.

## Code layout and rules

- Go module `github.com/kevin-buckham/shinpanda`, single binary (`cmd/shinpanda`) plus companion RF bench CLI (`cmd/lora-bench`).
- `internal/core`: entities, events, Protocol v2/v3 authority/ownership derivations, canonical Review Inbox reconstruction. Pure functions: no I/O, no `time.Now()`, no unseeded randomness, no goroutines.
- `internal/store`: SQLite (WAL) persistence, quarantine, forked-device isolation, atomic checked writes, and backups via `modernc.org/sqlite` (pure Go, no cgo). No domain logic.
- `internal/session`: coordinates club/taikai sessions, Floor Board oversight, court moves, and LAN/USB/LoRa sync lifecycle.
- `internal/sync`: opt-in mutual-TLS 1.3 LAN hub/client sync, 6-digit SAS pairing, pure-Go mDNS, `.ktpack` v2 & `.shinpanda-enroll` USB files, removable-drive scanner, and ECDSA TLS 1.3 Display LAN Server.
- `internal/lora`: pure-Go (`CGO_ENABLED=0`) raw serial drivers (fail-closed CH343 discovery on macOS/Linux/Windows), Waveshare `Ver1.2` Canadian 915 MHz AT setup, COBS+CRC16 framing, X25519+AES-256-GCM star transport, and Radio Rescue Mode.
- `internal/export`: zero-dependency pure-Go `.xlsx`, formula-safe `.csv`, custom export templates, and print HTML.
- `cmd/shinpanda` serves the loopback HTTP API and the React UI embedded from `web/`. `internal/startupcheck` and `internal/storagecheck` check the laptop. `internal/sim` generates tournament fixtures.
- Keep `CGO_ENABLED=0` builds working for every target; never add a cgo dependency.
- Event types are a closed set: model them as a typed constant (or sealed interface) and switch over them exhaustively; the `exhaustive` linter enforces it.
- Matches reference competitor IDs, never names. Names follow the international name model (full name, nafuda name, optional parts); never assume a Western given/family split.
- Never commit real competitor data. Test fixtures use fictional names.

## Go style

- Standard library first; add a dependency only when it clearly earns its place.
- Errors: wrap with `fmt.Errorf("...: %w", err)`; sentinel errors with `errors.Is`. No panics outside `main` and tests.
- Table-driven tests; golden files under `testdata/`.

## Commands

```sh
go test ./...
go vet ./...
golangci-lint run          # includes the exhaustive linter
gofmt -l .                 # must print nothing

# Cross-compile from any machine (no cgo)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build ./...
```

## Workflow

- Build `internal/core` test-first with golden-file tests (a pool of 5, a 37-person bracket with byes, a team match with daihyosen, a club red/white match with uneven teams) before any UI.
- Build a tournament simulator early; it drives convergence tests and practice mode.
