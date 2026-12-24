# Post-Audit Stabilization & Phase 2 Usability Plan

**Date:** 2026-12-24
**Inputs:**
- [2026-12-23-claude-opus-deep-review.md](2026-12-23-claude-opus-deep-review.md)
- [2026-12-23-codex-astra-deep-review.md](2026-12-23-codex-astra-deep-review.md)
- Maintainer walkthrough decisions (Items 1–8, 2026-12-23/24)

**North star:** Clear, plain-English UX for first-time volunteers; record reality without blocking; reliable offline single-court operation with paper as authority; future-proofed for multi-court live division/match reassignment.

---

## Agreed Product & Kendo Decisions

1. **Swap Red/White tasuki with marks:** If 0 marks exist, swap immediately. If marks already exist, prompt using each competitor's **complete name and dojo**, defaulting to keeping marks with the Red/White flag colour, with an explicit option to keep marks with the competitor who scored. Record the choice on `ParticipantCorrected` so replay stays deterministic; preserve legacy event replay when unset.
2. **Cancel start & Void result:** Add `BoutStartCancelled` (returns an active bout to unscored queue, warning if marks exist) and expose `ResultVoided` in Edit/Correct result (warning and flagging any already-fought downstream bout).
3. **Record reality on paper & live:** `Record from paper` accepts any bout with two known competitors and no result yet—even out of round order or for away/injury-hold competitors—warning clearly and flagging exceptions instead of blocking. `Score live` allows starting known pairings even when an earlier round or round-0 play-in is open (heads-up only; active `kiken` hold prompts for medical clearance).
4. **Generate matches (renamed from *Prepare draw*):** Preview pairings/pools/byes before committing, defaulting to **Shuffle & best-effort dojo separation** (with **Re-shuffle**, same-dojo count, and **Keep roster order** toggle), plus **Discard / redo matches** anytime before the first bout starts. *(Manual top-2/4 seeding noted as follow-up on top of existing `core` seed support.)*
5. **Kendo rules defaults:**
   - **AJKF circled first ippon (`◯`):** Default to **Match's first ippon** (*senkō* / 先取), with optional toggle for *Each side's first ippon*.
   - **Plain-language tie/encho presets:** Quick practice permissive (no false rule-break flags); Pools default to Draw allowed; Elimination chooses *Encho until decided* or *1 Encho, then Hantei*.
   - **Forfeit (`fusen`):** Default to **2–0** in pool standings per AJKF/FIK rules (still displayed as `Fusen` on scorecards), unblocking pool tiebreakers even on winner-only paper entry.
6. **Phase 2 paper authority loop:**
   - Immutable short match codes (`A-1`, `A-2`, …) assigned at draw generation and never shifted by late arrivals or corrections; future-proofed alongside `CourtID` for Phase 3 live match/division court moves.
   - Printable blank court sheets pre-filled with match codes, pairings, dojos, and score boxes.
   - **"Checked against paper"** tick & filter (*Unchecked* / *Missing score* / *Needs review*) on Results, auto-invalidated when a result is later corrected.
7. **Public vs. Full Organizer exports:** Default sharing export (**Public results**) strips volunteer names, raw `kikenCause`, and internal flags; **Full organizer record** retains full audit history. Fix XLSX inline-string apostrophe and split Red/White ippon columns.
8. **Court ergonomics, backups, stable port, & cuts:**
   - **Running now** division pill bar on Court (hidden when 1 division; controls Court *Up next* and TV `REPORT NOW`, cleanly generalizing to Phase 3 court assignments).
   - **Persistent active-bout mini-bar** + lifted millisecond-accurate Timer (never loses time on *yame* or unmounts when switching tabs).
   - **Back up now** button + silent auto-backup after results + tested **Restore** flow; preferred stable localhost port (`127.0.0.1:41905`, fallback to random if busy) so restarts preserve browser preferences.
   - **Cut** Welcome *"Phase 3 preview"* box; **defer** LoRa coding (beyond ISED Gate 0 check), extra TV themes, and announcer desk.

---

## Execution Stages

### Stage 1 — Pre-Club-Trial Correctness & Ergonomics
- Fix all 6 P0s: `kiken` edit serialization, Swap tasuki with full name + dojo choice, Cancel start & Void result, non-blocking Paper/Live calls, late-bye exclusion of omitted withdrawal matches, and stale-tab revision/competitor-ID guards + auto-refresh.
- Fix club-trial P1s: late-pool ordering & withdrawn opponent exclusion, Medical clearance UI + *Injury hold* badge, `FirstConfirmedAt` separation from edit time, `Rematch`/`Winner stays` IDs, `Men → Kote → Torikeshi` target bug, 3-person bracket awards & automatic-final review propagation, millisecond Timer + persistent mini-bar, Generate matches preview/shuffle/discard, Running now division selector, TV privacy/polling/`?court=` hardening, AJKF circling + tie presets + `fusen` 2–0, stable localhost port, `/status` live-bout Quit guard, fictional placeholders.

### Stage 2 — Paper Loop, Exports & Backups
- Permanent short match codes (`A-1`, `A-2`…) in core/session/TV/exports.
- Printable blank court sheets (`/api/sessions/{id}/sheets`).
- `PaperVerified` event + "Checked against paper" tick & reconciliation filter.
- Public vs. Full Organizer exports (XLSX, CSV, Print PDF) + XLSX formatting fixes.
- Back up now + auto-backup + Restore flow in Laptop Status.

### Stage 3 — Dual-Model UX Clarity & Code Review Pass
- Run independent read-only passes with **Codex Astra 6.3** and **Claude Opus 5.6** specifically checking **plain-English clarity, first-time volunteer ease of use, and code correctness** across all changes.
- Apply refinements, verify `gofmt`, `go vet`, `go test -race ./...`, `npm test`, and `CGO_ENABLED=0` cross-builds, update `docs/STATUS.md` and `docs/ROADMAP.md`, and commit cleanly.
