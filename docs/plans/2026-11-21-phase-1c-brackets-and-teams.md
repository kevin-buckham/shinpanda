# Phase 1c — brackets, teams and late arrivals

Use the signed tournament log, existing court ownership and paper correction paths. Phase 1d owns the 300-competitor simulation and performance gate.

- [x] Exercise a seeded 37-competitor elimination draw, including seed placement, dojo separation, byes and winner feeds. Implement replayable bracket and pool draws, plus winner, loser, pool-rank and eligible first-loss feeds. Preserve the court's recorded pairing after upstream corrections.
- [x] Exercise a tied point encounter, representative bout, uneven club teams, vacancies, injuries and winner-stays-on progression. Implement team projections using independent lineup positions, individual bout results and actual competitors.
- [x] Exercise a late registration against a pool, an open bye, an open first match and a closed bracket. Record the organizer's choice and validate availability on replay.
- [x] Exercise a kiken correction and medical clearance. Tie clearance to the affected competitor and specific injury. Apply configurable consolation eligibility to first-match losses and keep subsequent out-of-rules results recordable.
- [x] Review integration and run an independent devil's-advocate review. Verify signed replay, SQLite restart, golden fixtures, tests, race checks, lint, vet, formatting and no-cgo cross-builds. Update the roadmap and handoff.

For each implementation task, run its failing test first, implement, run the passing test and commit the change with the author's model trailer.

The independent review reproduced three cases and verified the fixes with uncached tests. An administrative feed edit now respects a downstream call. A specific reviewed first-loss result can be closed as a bye and empty branches advance correctly. Terminal team forfeits can be confirmed by the owning court, preserving the award through later clearance. The 37-person fixture plays through six rounds with 27 byes and 36 actual results.
