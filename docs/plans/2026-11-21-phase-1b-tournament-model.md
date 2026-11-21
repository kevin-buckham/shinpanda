# Phase 1b tournament model

Build the club record and individual tournament projections in `internal/core`. The input to each projection is a single verified log and the organizer's enrolled device identity. Its output can be discarded and rebuilt. SQLite continues to store envelopes. See the Data model and Tournament structure sections of `docs/DESIGN.md` and decisions D1, D7–D10, D14 and D16.

## Implementation

The first three tasks have separate source files and can be developed in parallel against agreed types. For each task, write focused failing tests, run them, implement the behavior, rerun tests and commit with the model co-author.

- [x] **Identity, club and tournament replay.** Define UUID-backed references, international names, external IDs, clubs and members, session links, divisions, stages, competitors, teams, courts and matches. Fold the log in canonical order, with exhaustive event dispatch. Take structural authority from the configured main table and match authority from the enrolled court assignment. Record diagnostics with their source event. Exercise invalid references, name edits, unauthorized results and corrections.
- [x] **Match rules and confirmed outcomes.** Model division defaults and stage/round overrides. Capture the rules in force for a started match and support final-result-only recording. Derive normal decisions, hikiwake, hantei, fusen and kiken, preserving explicit out-of-rules results with an advisory. Test the configured tiebreak contributions, injury cause, and rule changes.
- [x] **Pool standings.** Derive the standings from the pool roster and confirmed results. Resolve tied groups by the division's configured criteria, applying head-to-head to a two-person tie. Preserve unresolved ties for a play-off. Test a five-person pool against a checked-in golden table and verify ordering under input permutations.
- [x] **Integration, review and handoff.** Replay signed events through the public log and projection APIs. Check a shuffled, duplicated and partitioned history for the same state and standings. Exercise separate club and tournament histories, non-owner writes, corrections, and future event types. Run tests, race checks, vet, lint, formatting, and no-cgo builds. Review failures and update the roadmap, design decisions and handoff.

Phase 1c adds bracket generation, team bout progression, feed rules and late placement. The 300-competitor replay gate belongs to Phase 1d.
