# Shinpanda — Independent design, usability and code audit

**Repository** `/Users/kbuckham/git/taikai`  
**Revision reviewed** `b9c0f93`  
**Audit date** December 23, 2026  
**Scope** Read-only research and source review

## Executive summary

**My assessment is that Shinpanda has a strong foundation and a promising single-court application, but it needs a focused correctness and recovery pass before an unsupervised club tournament.** I would proceed with supervised practice rehearsals now, retain paper and a physical timer as authoritative, and delay the preview release until the highest-risk findings are resolved.

The biggest opportunity is to make the existing application trustworthy under ordinary tournament interruptions.

### Top five takeaways

| Priority | Finding | Recommendation |
|---|---|---|
| 1 | A kiken correction can submit the original decision despite the volunteer selecting a different cause or injured competitor. I reproduced this against the React form handlers. | Fix before the club trial. Test the complete correction journey. `web/src/Court.jsx:82–88,307–329,505–530` |
| 2 | Late arrivals, withdrawals and stale scoring windows can create incorrect or unreachable tournament states. | Harden participant identity, schedule changes and revision checks before expanding functionality. `internal/core/late.go:121–152,251–265`, `internal/core/withdrawal.go:41–73`, `internal/session/court.go:280–368` |
| 3 | The timer loses precision during ordinary stops, disappears when navigating away from Court, and cannot reliably recover across process restarts. | Give the timer a persistent owner within the session UI and make uncertain recovery explicit. `web/src/Timer.jsx:53–87,157–182`, `web/src/app.jsx:1220–1271` |
| 4 | The external TV has improved substantially, but its privacy, freshness and multi-court assumptions are incomplete. | Keep HDMI and browser-based presentation. Finish correctness and physical verification before adding more display formats. `web/src/display.jsx:397–456,481–503,584–603`, `cmd/shinpanda/display_api.go:89–174` |
| 5 | Phase 3's hardest problem is preserving authoritative tournament decisions across disconnected machines. The proposed radio prioritization can currently separate results from the marks needed to interpret them. | Implement and test authority, durable import, gap repair and reconciliation over LAN/USB first. `internal/core/match_fold.go:184–230`, `docs/plans/2026-12-16-lora-multicourt-design.md:35–45,105–112` |

The project's north star remains exactly right. A volunteer should be able to open one executable, enter two names, record what the shinpan decided, recover from a mistake, and hand the laptop to someone else without a technical explanation.

---

## Scope, methodology and verification limits

I reviewed the project instructions, status, design, decisions, roadmap, glossary, the UVic implementation plan, the December UX review, the revised TV and LoRa designs, and relevant sections of the December 16 devil's-advocate review.

I traced the implementation through the requested Go packages, React components, JavaScript models and tests, embedded HTML, CSS, asset-loading boundaries, and release workflow. I also reviewed relevant Go tests for replay, scoring, withdrawal, corrections, persistence, public projections and exports.

### What I verified directly

- **All 15 frontend JavaScript tests passed** using the repository's existing Node test setup.
- The four generated frontend bundles, `app.js`, `app.css`, `display.js` and `display.css`, matched an in-memory esbuild compilation of the reviewed source byte for byte.
- I reproduced the kiken correction defect by exercising the actual `ResultForm` component with an in-memory hook harness.
- Git status was unchanged at the end of the audit. The pre-existing untracked `docs/branding/` directory was left untouched.

### What I did not verify

- I did not run the Go suite, race detector, lint, cross-compilation or application startup. These operations create temporary databases, binaries or caches, which I avoided in this strictly read-only session.
- I did not conduct a real UVic volunteer trial, browser interaction walkthrough, eight-hour TV soak, Windows verification, physical HDMI test, SQLite crash-injection test or multi-device simulation.
- I did not open generated workbooks in Excel or LibreOffice or physically print the reports.
- I did not verify radio hardware, Canadian radio certification, venue coverage or radio performance.
- I sampled the earlier Phase 1 plans and long historical review material. I did not independently re-audit every historical plan, test fixture, vendored dependency, design mock-up or binary asset.
- The findings below are source-derived unless specifically identified as reproduced. Proposed severity and effort ratings are my engineering judgment.

The report is provided here without creating or modifying repository files, including `docs/STATUS.md` and `docs/ROADMAP.md`.

---

# Part 1 — Design vs. Requirements Audit

## 1.1 Overall architectural assessment

| Area | Assessment | Confidence |
|---|---|---|
| Offline single-laptop operation | Strong architecture | High |
| Durable event recording | Strong, with several recovery and retry gaps | High |
| First-time club application | Promising, requires human validation | Medium |
| Paper coexistence | Good underlying model, incomplete operational workflow | High |
| Scoring and correction | Several release-blocking edge cases | High |
| Draws and standings | Strong core, material boundary-case problems | High |
| External court TV | Substantial progress, incomplete operational hardening | High |
| Regional tournament management | Significant planned functionality remains | High |
| Multi-court synchronization | Good primitives, missing integration and authority guarantees | High |
| Radio backup | Interesting exploratory design | Low until measured |

The design targets a 300-competitor tournament, unreliable networks, ordinary volunteer laptops and locally connected TVs. Those are sensible constraints. `docs/DESIGN.md:7–20,34–42`

The immediate milestone is much narrower. `docs/ROADMAP.md:44–50,99` and `docs/STATUS.md:63–67` explicitly place a first-time volunteer and paper agreement at the center of Phase 2.

That distinction should drive development priorities.

---

## 1.2 What is genuinely strong and worth protecting

### A. The single-binary, local-browser architecture

The application embeds its frontend, listens on loopback and uses the user's existing browser.

- `web/embed.go:9–13`
- `web/assets/index.html:7–10`
- `web/assets/display.html:6–12`
- `cmd/shinpanda/main.go:373–381,399–410`

This is an excellent fit for a school gym or dojo.

Protect these properties:

- No internet dependency.
- No separate database installation.
- No mandatory account.
- No browser extension.
- No venue infrastructure requirement for one-court operation.
- No separate deployment system for the TV.

I agree with the revised external-display proposal to avoid native monitor-management machinery.

`docs/plans/2026-12-16-external-tv-display-design.md:59–69`

### B. Durable local writes and a reconstructable tournament

The event-store design is unusually appropriate for tournaments where historical results and subsequent corrections matter.

Important strengths include:

| Mechanism | Evidence |
|---|---|
| WAL, full synchronization, bounded SQLite connections | `internal/store/store.go:49–76` |
| Transactional multi-event writes with rollback | `internal/store/writer.go:59–85` |
| Signed request receipts and intent digests | `internal/core/event.go:61–78`, `internal/store/writer.go:95–99,163–194` |
| Canonical event ordering | `internal/core/event.go:50–59`, `internal/core/hlc.go:14–52` |
| Effective rules and actual pairing captured with an event | `internal/core/scorecard.go:241–304` |
| Recovery snapshots with local writing disabled | `internal/store/backup.go:11–33` |
| Replay tests covering partitions and restart | `internal/store/tournament_replay_test.go:15`, `internal/core/convergence_test.go:11` |

I would retain the Go/SQLite architecture and event model. Replacing them would introduce considerable risk while leaving the immediate volunteer problems unresolved.

### C. Recording actual tournament history

Three decisions deserve particularly strong protection.

1. A corrected upstream bout preserves the actual participants in a downstream bout that already occurred.
2. A winner-only paper result can advance a bracket without inventing an ippon score.
3. An informational rule violation can remain recorded.

Relevant implementation:

- `internal/core/schedule.go:243–260`
- `internal/core/match_fold.go:184–218`
- `internal/core/standings.go:177–195`
- `internal/session/board.go:484–511`

This is how a tournament application should behave when people are already on the floor and a paper discrepancy appears.

### D. Progressive disclosure and Practice Mode

The separation between quick bouts and planned competition is sound.

Practice Mode also provides real value because it exercises the production session model with fictional competitors.

- `internal/session/practice.go:79–116`
- `web/src/app.jsx:278–340,815–827,990–998`
- `web/src/Preparation.jsx:350–418,457–515`

Preserve the ability to start a bout before completing registration. It is one of Shinpanda's most compelling practical advantages.

### E. The direction of the December reviews

The December reviews have already eliminated several avoidable problems.

Particularly good decisions include:

- Retiring the parallel practice event model.
- Keeping skipped bouts next by default.
- Using human-readable paper identifiers.
- On-demand USB synchronization.
- A pre-enrolled spare main laptop.
- One HDMI TV per court.
- Deferring custom radio codecs, MCP and native window choreography.

Evidence: `docs/DECISIONS.md:158–164`, `docs/plans/2026-12-11-ux-code-roadmap-review.md:101–110,211–260`.

These decisions should remain intact.

---

## 1.3 Design drift and contradictory promises

### 1.3.1 The scoring milestone is overstated

`docs/ROADMAP.md:73–77` marks configured encho, hantei and kiken handling, including confirmation for out-of-rules outcomes, complete.

The core supports considerable flexibility. The embedded desk exposes only part of that flexibility.

| Documented behavior | Actual implementation |
|---|---|
| Organizer chooses tie policy per division, stage or round | The Go model supports it. The preparation UI mainly exposes duration and format. |
| Out-of-policy decisions require confirmation | Outcomes can be saved directly, with some warnings appearing afterward. |
| Further encho can be entered when ordered by the shinpan | The timer hides extension controls when its configured limit is reached. |
| Kiken clearance can permit a return | The core has a clearance event. The desk lacks a corresponding command. |

Evidence:

- `docs/DECISIONS.md:29–48`
- `docs/DESIGN.md:216–218,309,319`
- `internal/core/rules.go:6–69`
- `internal/session/preparation.go:403–432,663–672`
- `web/src/DivisionSettings.jsx:233–255,310–315`
- `web/src/Court.jsx:360–456`
- `web/src/Timer.jsx:241–254,322–334`

This matters in British Columbia. The historical [2013 Steveston tournament rules](https://eanet.com/sckf/articles/2013/130223/invite.pdf) specify different overtime periods by division, exceptions for semifinals and finals, and junior-specific restrictions.

Those rules demonstrate why local configuration matters. They should not be treated as a permanent Canadian rules template.

The [FIK regulations](https://www.kendo-fik.org/wp-content/uploads/2025/04/Regulations-of-Kendo-Shiai-and-Shinpan-EN_Jul2023.pdf) also distinguish match duration, decision procedures and injury outcomes. Organizers should confirm the applicable rules for their actual event.

**Recommendation:** Reopen the roadmap item until the configuration, advisory confirmation and recovery journeys have been tested together.

### 1.3.2 Queue rotation has three different specifications

The November plan explicitly expects starting Q3 to produce Q4, Q1, Q2.

`docs/plans/2026-11-23-phase-2-uvic-club-flow.md:23–26`

The December UX review deliberately changes the default so Q1 and Q2 remain next.

`docs/plans/2026-12-11-ux-code-roadmap-review.md:101–110`

The current implementation follows the December decision in the HTTP/UI path.

- `cmd/shinpanda/court_api.go:239–244`
- `web/src/app.jsx:415–432`

However, `docs/DESIGN.md:313–315` still describes rotation and switching away from an underway bout. The service explicitly rejects another start while one is active.

`internal/session/court.go:93–109`

**Recommendation:** Keep the newer default. Update the design and acceptance criteria to describe both choices. Keep one active bout per court for Phase 2.

Suspending and resuming multiple partially fought bouts should wait until the timer and recovery model can support it safely.

### 1.3.3 Paper authority exists in the model, but lacks a complete workflow

D6 and D43 establish the correct mental model.

`docs/DECISIONS.md:24–25,162–164`

The default tournament record is indeed paper.

`internal/core/tournament.go:154–159`

The design promises immutable match codes, paper verification, unchecked-result visibility and bulk paper entry.

`docs/DESIGN.md:352–356`

The actual application provides paper entry, correction history, placements and results exports. Those are useful foundations. It currently uses dynamically generated bout labels and history positions as visible identifiers.

- `internal/session/board.go:440–448`
- `internal/export/export.go:146–175,210–223`
- `web/src/Court.jsx:1280–1360`

The central paper check remains assigned to Phase 5, and preprinted court sheets to Phase 6.

`docs/ROADMAP.md:129–147`

**This is the most significant sequencing problem in the roadmap.**

A minimal version of paper identification and reconciliation belongs in Phase 2. It does not require multi-court sync, a head-table dashboard or formal approval infrastructure.

### 1.3.4 The drawer is deterministic but can unintentionally seed by registration order

The design calls for recorded random seeds, manual seeding and dojo separation.

`docs/DESIGN.md:283–287`

The core contains deterministic seeded ordering.

`internal/core/draw.go:139–160`

The embedded preparation path uses the roster order and directly generates the selected draw.

- `web/src/preparation-model.mjs:64–75`
- `web/src/DivisionSettings.jsx:292–305`
- `internal/session/preparation.go:368–380,441–471`
- `internal/core/draw.go:96–125,297–326`

For example, pasting a list organized by dojo can produce adjacent same-dojo opening pairs. Single elimination can give the first registered entrants preferential seed positions or byes.

This may be acceptable during training where the coach deliberately orders competitors. It is a poor implicit default for a regional competition.

**Recommendation:** Make the ordering visible. Offer an explicit draw preview with “Use roster order” and “Shuffle” choices, while retaining the existing stable IDs and saved draw.

### 1.3.5 The single-court TV has moved ahead of the roadmap

The roadmap still refers to `/tv`, while the implementation ships `/display`.

- `docs/ROADMAP.md:119–127`
- `docs/DECISIONS.md:162–164`
- `docs/STATUS.md:27,71`
- `cmd/shinpanda/session_http.go:274–282,306–315`

The December 16 review identified serious issues around TV privacy, misleading calls and fabricated scores.

`docs/plans/2026-12-16-codex-astra-da-review.md:810–986`

Several have genuinely been addressed:

- A dedicated public bout projection now exists.
- Unknown scores receive dedicated treatment.
- The queue distinguishes ready and awaiting competitors.
- The external display has calibration, privacy, delayed-update and outage states.
- Formal-event countdown presentation is disabled.

`cmd/shinpanda/display_api.go:61–174`, `web/src/display.jsx:64–80,413–430,584–611,997–1084`

The remaining problems are described in Part 3.

**Recommendation:** Record the local HDMI implementation as shipped experimental functionality. Keep the eight-hour acceptance gate and remote TV architecture open.

### 1.3.6 Phase 3 has inconsistent synchronization terminology

`docs/DESIGN.md:155` describes version vectors using the highest observed sequence and permits some mesh operation.

The actual core uses the highest **contiguous** accepted sequence.

`internal/core/version.go:5–32`

The newer decisions and radio blueprint prescribe hub-and-spoke operation.

- `docs/DECISIONS.md:80–87`
- `docs/plans/2026-12-16-lora-multicourt-design.md:27–45`

Contiguous tracking is the correct starting point. Otherwise, receiving events 1 and 3 can conceal a missing event 2.

The remaining concern is that contiguous synchronization tracking and permissible tournament projection are separate issues. The current fold can process events beyond a gap.

`internal/core/tournament.go:37–49`

This becomes important when a confirmed result relies on live marks that have not yet arrived.

### 1.3.7 Radio is receiving too much architectural priority

The revised LoRa design is thoughtful about device handoff, interference, serial framing, durable acknowledgments and the difference between receipt and acceptance.

`docs/plans/2026-12-16-lora-multicourt-design.md:27–45,68–101`

However, its validation sequence puts the hardware gate and radio bench ahead of the core authority and LAN/USB work.

`docs/plans/2026-12-16-lora-multicourt-design.md:105–112`

That conflicts with the practical priority established in D19–D21.

**Recommendation:** Move the shared authority/import/reconciliation implementation ahead of radio development. Retain radio as an independent experiment with its own validation criteria.

The investment becomes justified if an actual tournament demonstrates a recurring connectivity problem that USB and a dedicated travel router cannot address economically.

---

## 1.4 Real-world requirements by operating environment

### UVic Friday practice

The most important workflow is:

1. Launch.
2. Enter or select two names.
3. Score.
4. Correct a mark.
5. Rematch or keep the winner.
6. Close and leave.

The current UI is close to this ideal. The identity handling in Rematch and Winner stays is the largest functional concern.

`web/src/Court.jsx:96–140`

### UVic Sunday competition

The November plan defines an excellent practical acceptance scenario.

- Five juniors in round robin.
- Ten adults in opening split.
- Twenty-three initial bouts.
- A 114-minute initial estimate.
- A sixth junior adding five bouts and fifteen minutes.
- A second volunteer taking over.

`docs/plans/2026-11-23-phase-2-uvic-club-flow.md:14–19,42–48`

The automated HTTP walkthrough checks many useful steps, including the initial numbers, Sunday reopen, late placement, live actions, paper entry and exports.

`cmd/shinpanda/uvic_walkthrough_test.go:58–159,162–305`

It does not demonstrate completion of all 28 bouts, agreement with an independently prepared paper record, first-time usability or recovery from an actual interrupted process.

Those are essential remaining tests.

### Canadian and BC regional taikai

The project needs to accommodate:

- More divisions than the junior/adult starter setup.
- Division-specific overtime and draw rules.
- Dojo affiliations and duplicate names.
- Formal team competition.
- Competitors locating the correct court.
- Accurate shared third and consolation awards.
- Corrections while another court continues.
- Paper movement between courts and the head table.

The [Vancouver Kendo Club tournament results](https://www.vancouverkendoclub.com/events/tournament/) illustrate the real mixture of age divisions, individual competition, team results and shared third-place awards.

The repository correctly leaves formal teams, seeding, court transfers and additional paperwork for later development.

`docs/ROADMAP.md:129–152`

The current full-taikai preset should communicate those limits clearly. Its name can otherwise imply regional-tournament readiness beyond the shipped feature set.

---

# Part 2 — Feature and Usability Recommendations

## 2.1 Prioritization

**Effort** is relative. S indicates a focused change, M involves a workflow or several components, and L involves significant model, UI or verification work.

The recommendations below include both improvements to existing functionality and proposed additions.

## 2.2 First-time club volunteer

| ID | Recommendation | Impact | Effort | When |
|---|---|---|---|---|
| V1 | **Make the active bout persistent.** Keep a compact strip with names, score, timer and Return to court visible during registration, paper entry and results review. `web/src/app.jsx:1220–1271` | High | M | Before club trial |
| V2 | **Preserve entrant identity in Rematch and Winner stays.** Use immutable IDs throughout. `web/src/Court.jsx:101–134` | High | S | Before club trial |
| V3 | **Give every confirmation a plain-language preview.** Show winner, decision, score or unknown score, and the next affected pairing. `web/src/Court.jsx:307–340,406–456` | High | M | Before club trial |
| V4 | **Make save state visible.** Show Saved locally, Saving, and Save uncertain — check this bout. Prevent an unexplained failure from encouraging a duplicate mark. `web/src/app.jsx:854–880` | High | M | Before club trial |
| V5 | **Use consistent paper-entry language.** Standardize on Record from paper, with Winner only, Final score and Full marks. `web/src/app.jsx:422,438,1303–1305`, `web/src/Court.jsx:536–589` | Med | S | Before club trial |
| V6 | **Provide an explicit volunteer handoff.** Show the incoming operator the current bout, next pair, outstanding issues and latest correction. `web/src/app.jsx:797–802,895–912` | High | M | Phase 2 |
| V7 | **Add duplicate-name hints at entry.** Offer existing competitors before creating a new registration. `internal/session/board.go:139–176` | Med | S | Phase 2 |
| V8 | **Add a reusable local club roster.** Permit autocomplete from previous club sessions with explicit day-of attendance. `internal/core/club.go:54–68`, `docs/ROADMAP.md:61` | Med | L | Phase 2 |
| V9 | **Offer a simple remaining-time estimate.** Recalculate from unfought bouts and the current time. `web/src/preparation-model.mjs:57–95` | High | M | Phase 2 |

### The most valuable Court layout change

The following is an illustrative information hierarchy, not an existing implementation.

```text
COURT A       Adults · Opening pair 4       Saved locally

 RED · KIM · UVIC                  WHITE · CHEN · RNB
       1                                   0
       M                                   △

    MEN    KOTE                        MEN    KOTE
    DO     TSUKI                       DO     TSUKI
      △ Hansoku                          △ Hansoku

           01:42     STOP     Encho

 Undo last mark                Confirm result

 NEXT     SATO · UVIC   /   PARK · RNB
 THEN     WONG · UBC    /   LEE · SFU

 Previous bouts ▸       More court options ▸
```

The existing two-column layout, high contrast, English target hints and large marking controls are good.

`web/assets/court.css:484–639`, `web/src/Court.jsx:1037–1075`

I would simplify the surrounding UI:

- Keep the most frequent five scoring actions immediately visible.
- Keep Undo visible whenever there is an undoable action.
- Place rarely used match administration under a single secondary control.
- Preserve the exact location of scoring buttons while the clock and confirmation panel change.
- Prefer the athlete's name over abstract Red/White wording wherever space permits.

### Practice Mode should teach recovery

The guided checklist currently introduces basic actions.

`web/src/app.jsx:278–340`

Add three exercises:

1. Correct a mistaken point.
2. Enter a winner from a paper sheet with no score.
3. Hand the desk to a second operator and find the next pairing.

These exercises teach the tasks most likely to cause uncertainty in a real gym.

**Impact High · Effort S · Before club trial**

---

## 2.3 Head-table organizer

| ID | Recommendation | Impact | Effort | When |
|---|---|---|---|---|
| H1 | **Immutable short match codes.** Assign codes when the draw is saved. Keep them stable across rotation, withdrawal, movement and correction. `docs/DESIGN.md:352–354`, `internal/session/board.go:440–448` | High | M | Before club trial |
| H2 | **Minimal paper reconciliation list.** Filter for unchecked, mismatched, missing score and pairing under review. `internal/session/board.go:570–596`, `web/src/app.jsx:549–575` | High | M | Phase 2 |
| H3 | **Printable blank court and pool sheets.** Include codes, pairing, division, dojo, score spaces and initials. `internal/export/export.go:793–831` | High | M | Phase 2 |
| H4 | **Draw preview with ordering choice.** Show roster order, shuffle, same-dojo conflicts and byes before committing. `internal/core/draw.go:139–160,297–326` | High | M | Phase 2 |
| H5 | **Consolidated late-arrival decision.** Show added bouts, time, affected positions and whether an existing bye is genuinely available. `internal/session/board.go:314–344` | High | M | Before club trial |
| H6 | **Compact rule presets.** Expose duration, ippon target, permitted draw, encho count/length and decision after encho. `internal/core/rules.go:6–69` | High | M | Phase 2 |
| H7 | **Explain standings.** Show the points calculation and the decisive tiebreak criterion, with an explanation for unresolved places. `internal/core/standings.go:100–106,166–210` | High | M | Phase 2 |
| H8 | **Manual backup and verified recovery.** Provide a visible Save recovery copy action and a safe open/recover workflow. `internal/store/backup.go:11–33`, `docs/ROADMAP.md:93,107` | High | M | Phase 2 |
| H9 | **Registration import after roster correctness.** Support spreadsheet paste and CSV first, with field previews and duplicate review. `docs/ROADMAP.md:87–90` | Med | M | Phase 2 |
| H10 | **Multi-court status in tournament language.** Show last saved here, last accepted at main, waiting to send and paper check required. `docs/plans/2026-12-16-lora-multicourt-design.md:96–101` | High | L | Phase 3+ |

### The highest-leverage new feature — a paper reconciliation view

This should initially be a simple table.

| Code | Division | Red | White | Result | Paper |
|---|---|---|---|---|---|
| A-12 | Junior | Sato | Kim | Red 2–1 | Checked |
| A-13 | Junior | Wong | Chen | White wins | Score missing |
| A-14 | Adult | Park | Lee | Red 1–0 | Unchecked |
| A-15 | Adult | Lam | Adams | White wins | Review |

Selecting a row opens the existing scorecard and correction controls.

A paper check should record:

- Match ID.
- Confirmed result revision.
- Reviewing operator.
- Check time.
- Optional reference or note.

A subsequent correction invalidates the previous check for the current revision while retaining its history.

This naturally extends the existing event model and D41.

`docs/DECISIONS.md:152–156`, `internal/core/scorecard.go:138–155`

### A better late-arrival workflow

After registration, show one concise choice at a time:

> **Maya is joining Juniors**  
> Five additional bouts · approximately 15 minutes  
> Existing bout codes stay unchanged.  
> Estimated finish moves from 8:24 to 8:39.

Then offer:

- Add to pool.
- Friendly only.
- Decide later.

A more complex bracket decision should show exactly which future pairing changes, including any resulting consolation implications.

The current implementation already calculates an incremental estimate. `internal/session/board.go:322–343` provides most of the necessary data.

---

## 2.4 Competitor wearing bogu and watching the court TV

| ID | Recommendation | Impact | Effort | When |
|---|---|---|---|---|
| T1 | **Prioritize competitors who can actually report.** Ensure the first ready pairing remains visible even when several earlier rows are awaiting entrants. `web/src/display.jsx:584–589,769–787` | High | S | Before club trial |
| T2 | **Display nafuda name and dojo code consistently.** Provide an explicit public display-name field and a junior privacy choice. `docs/DESIGN.md:81`, `internal/session/board.go:139–176` | High | M | Phase 2 |
| T3 | **Begin TV setup with the calibration card.** Require an explicit transition to live presentation. `web/src/display.jsx:286,997–1011` | High | S | Before club trial |
| T4 | **Keep privacy mode active until explicitly released.** Show the desk whether the TV acknowledged the command. `web/src/app.jsx:944–955`, `web/src/display.jsx:481–503` | High | M | Before club trial |
| T5 | **Show a large court identifier and actionable reporting language.** Prefer “Report to Court A” and “On deck” over generic queue state labels. `cmd/shinpanda/display_api.go:129–160` | Med | S | Phase 2 |
| T6 | **Add bounded numeric fallback for long scorecards.** Ensure unusually long histories cannot consume the competitor name panels. `web/src/display.jsx:82–98`, `web/src/display.css:638–646,684–702` | Med | S | Phase 2 |
| T7 | **Add a confirmed court-move notice.** Keep the original match code and show the destination on both affected TVs. `docs/plans/2026-12-16-external-tv-display-design.md:73–77` | High | M | Phase 3+ |

### Recommended TV defaults

**For club training**

- Large numeric score.
- Visible targets and outstanding hansoku.
- Court name and one prominent upcoming pairing.
- Optional countdown, explicitly enabled by the desk.

**For formal tournaments**

- Public countdown off.
- Organizer-selected notation.
- Court name, nafuda name and dojo code.
- Clearly distinguished on-court, report-now and on-deck states.
- Calm completed-bout hold during bow-out.
- No medical details or volunteer identity.

The existing D38 position is sensible.

`docs/DECISIONS.md:138–140`

I would also test readability with someone actually wearing a men, viewing the display from the waiting area, under gym lighting. CSS viewport measurements cannot establish that result.

---

## 2.5 Shinpan and Shinpan-cho

| ID | Recommendation | Impact | Effort | When |
|---|---|---|---|---|
| S1 | **Explain every proposed exceptional decision before saving.** Show the affected competitor, winner, consequence and applicable rule exception. `internal/core/outcome.go:137–195` | High | M | Before club trial |
| S2 | **Separate a mistaken entry from torikeshi and withdrawn hansoku.** Retain the existing distinctions throughout card history and printing. `internal/session/court.go:446–500` | High | S | Before club trial |
| S3 | **Show before/after correction history side by side.** Include the actual pairing at each revision and who changed it. `cmd/shinpanda/court_api.go:141–155,192–210` | High | M | Phase 2 |
| S4 | **Provide a private injury hold and authorized clearance workflow.** Record that the appropriate clearance was reported, with the relevant injury revision and recorder. `internal/core/eligibility.go:19–57` | High | M | Before club trial |
| S5 | **Distinguish recorded, checked and under-review results.** Avoid presenting an unchecked placement as officially certified. `web/src/app.jsx:549–575` | High | M | Phase 2 |
| S6 | **Offer a public results export and a private desk record.** Keep operator and sensitive administrative detail in the appropriate version. `internal/export/export.go:126–140,202–223,793–831` | High | M | Phase 2 |
| S7 | **Optional shinpan assignment and training records.** Provide lightweight assignment fields after the core workflows stabilize. `docs/ROADMAP.md:78,145` | Low | L | Phase 3+ |

### A particularly important scoring distinction

The application should show three potentially different facts:

1. What was recorded on the live scoring card.
2. What the shinpan declared.
3. What the configured rules contribute to standings.

A fusen, for example, can have no live ippon marks while contributing two ippon to the standings.

The present core already represents this distinction. The frontend and exports need to explain it consistently.

`internal/core/outcome.go:122–130,182–195`

---

## 2.6 What to cut, simplify or defer

| Item | Recommendation | Impact | Effort | When |
|---|---|---|---|---|
| Native monitor placement and window-title manipulation | Cut. Keep calibration, drag and fullscreen. `docs/plans/2026-12-16-external-tv-display-design.md:59–69` | High | S | Before club trial |
| Right-click as a primary roster interaction | Remove from the priority list. Keep visible controls accessible to touch and keyboard users. `docs/ROADMAP.md:59` | Med | S | Phase 2 |
| Multiple suspended live bouts on one court | Defer until clock recovery and resumption semantics are defined. `docs/DESIGN.md:315` | Med | L | Phase 3+ |
| General-purpose feed editor | Defer. Complete the existing single, round-robin and opening-split paths first. `docs/ROADMAP.md:143` | High | L | Phase 3+ |
| More TV themes and layouts | Defer until the existing layouts pass the physical eight-hour test. `docs/ROADMAP.md:119–127` | Med | M | Phase 3+ |
| Radio-specific codecs and transport optimization | Defer until LAN/USB convergence and measured venue demand. `docs/DECISIONS.md:83–87` | High | L | Phase 3+ |
| MCP, announcer synthesis and smart-device clients | Keep exploratory. `docs/ROADMAP.md:145–161`, `docs/STATUS.md:76–82` | Med | L | Phase 3+ |
| Mandatory authentication infrastructure | Preserve the lightweight local volunteer model. Keep formal approval extensions optional. `docs/DESIGN.md:92`, `docs/DECISIONS.md:47–48` | High | L | Phase 3+ |
| Additional activity formats and statistics | Defer until the current formats can consistently finish, reconcile and export. `docs/ROADMAP.md:63–71,150` | Med | L | Phase 3+ |

I would actively resist adding functionality that requires volunteers to understand synchronization mechanics, cryptographic identities, network topology or database terminology.

---

# Part 3 — Deep Code Review and Recommended Fixes

## Severity definitions

- **P0** — A credible path to an incorrect result, incorrect advancement or unusable competition bracket. Resolve before an unsupervised trial.
- **P1** — Material operational error, recovery issue, privacy concern or Phase 3 correctness dependency.
- **P2** — Important hardening, maintainability, accessibility or presentation issue with a practical workaround.

Future synchronization findings are explicitly identified. They do not imply that the current loopback-only application exposes a remote synchronization service.

## 3.1 P0 — Release-blocking correctness findings

### P0-01 — Correcting a kiken can silently save the original decision

**Reproduced in memory.**

**Files**

- `web/src/Court.jsx:82–88`
- `web/src/Court.jsx:267–283`
- `web/src/Court.jsx:307–329`
- `web/src/Court.jsx:465–475,505–530`
- `internal/session/court.go:597–611`
- `internal/core/outcome.go:166–180`

The initial form outcome is encoded as a compound value such as `kiken:white:self`.

The correction controls maintain separate `kikenSide` and `kikenCause` state. Submission only reconstructs the encoded value when `outcome === 'kiken'`.

When an existing kiken correction is opened, that equality is false.

My reproduction produced the following:

| State | Value |
|---|---|
| Original decision | `kiken:white:self` |
| Visible edited cause | `opponent_foul` |
| Actual submitted winner field | `kiken:white:self` |

Changing the cause can reverse the winner. Changing the injured competitor can also affect future availability.

**Fix:** Normalize the form state to a single decision kind and separate structured fields. Serialize the current values at submission.

A focused correction would handle both representations:

```js
const isKiken =
  outcome === 'kiken' || outcome.startsWith('kiken:')

const finalWinner = isKiken
  ? `kiken:${kikenSide}:${kikenCause}`
  : outcome
```

The more maintainable fix removes the compound string from internal form state entirely.

**Required regression test:** Confirm kiken, reopen the correction, change only its cause, submit, reload and verify the winner, injury hold, downstream feed and export. Repeat while changing only the affected competitor.

The existing kiken test covers initial confirmation.

`internal/session/ux_features_test.go:176–188`

---

### P0-02 — A stale scoring window can award a point to the wrong competitor

**Files**

- `web/src/app.jsx:794–813,854–880`
- `web/src/Court.jsx:861–868,1037–1045,1063–1071`
- `cmd/shinpanda/court_api.go:235–253`
- `internal/session/court.go:280–300,330–368`
- `internal/core/match_fold.go:256–259`

**Failure scenario**

1. Two browser windows show Alice as Red and Bob as White.
2. The first volunteer swaps the actual tasuki.
3. The second window still displays Alice as Red.
4. The second volunteer records Red Men.
5. The service resolves Red against the latest pairing, awarding the point to Bob.

The browser's save lock is local to a component instance. It cannot serialize human intent across windows.

Although the backend serializes writes, mark, swap and encho commands return from the HTTP dispatcher before the general revision handling.

**Fix**

- Include the displayed scorecard revision on every live mutation.
- Include the intended competitor ID on point and hansoku actions.
- Resolve the request under the existing service lock.
- Reject mismatches with a stale-revision response and fresh card.
- Preserve previously accepted intent during a genuine retry.
- Refresh other desk windows when the active session changes.

Putting a single active scoring tab in charge by default would reduce accidental concurrent editing. The server must retain the authoritative checks.

**Required regression test:** Extend `internal/session/session_test.go:129–185` with stale marks after swap, simultaneous swaps, delayed encho and duplicate retries.

---

### P0-03 — A withdrawal followed by a late bye placement can strand an elimination bracket

**Files**

- `internal/core/withdrawal.go:41–73`
- `internal/core/late.go:48–64,121–152,251–265`
- `internal/core/match_fold.go:19–21`
- `internal/core/schedule.go:204–226`
- `internal/session/board.go:418–422,435–439`

**Failure scenario**

Consider a four-person elimination draw.

1. A competitor withdraws before their semifinal.
2. The organizer accepts the schedule revision.
3. The affected slot becomes a bye and the match ID is recorded in `OmittedMatches`.
4. A late competitor is offered that bye.
5. The placement replaces the bye slot but leaves the match omitted.
6. The semifinal is hidden and cannot accept scoring events.
7. The final can no longer resolve the required winner.

The original withdrawal can also have removed loser feeds into the consolation ladder.

**Fix:** Immediately exclude omitted matches and affected closed branches from late-bye eligibility. If deliberate reopening is later supported, introduce an explicit schedule revision that restores all affected feeds and removes the omission atomically.

**Required regression test:** Withdrawal → accept revision → register late entrant → place → complete every reachable bout → restart → verify champion and consolation eligibility.

---

## 3.2 P1 — Scoring, draw and results correctness

### P1-01 — Injury clearance exists in core but is inaccessible from the desk

**Files**

- `internal/core/eligibility.go:19–57,72–77`
- `internal/session/board.go:129–151,414–417`
- `internal/session/court.go:85–89,168–181,664–670`
- `cmd/shinpanda/session_http.go:294–303`
- `cmd/shinpanda/court_api.go:235–314`

A kiken can place an entrant on hold while the roster continues to display Ready. The corresponding bout becomes unavailable, and there is no ordinary desk action to record clearance.

The problem also applies to an injured competitor who won because of an opponent's foul.

**Fix:** Project a private eligibility status with a plain-language explanation. Add a clearance command bound to the specific injury event and authorized recorder. Keep medical information out of the public projection.

Support recording an already-fought paper result through an explicit organizer-reviewed exception when appropriate.

**Test:** Kiken win and loss, multiple outstanding injury events, correction to a different affected person, clearance, restart and consolation eligibility.

---

### P1-02 — Late pool matches are reordered ahead of the original draw

**Files**

- `internal/core/draw.go:282–289`
- `internal/core/late.go:244–249,300–350`
- `internal/core/reporting.go:49–51,63–73,98–103`
- `internal/session/board.go:440–448`
- `internal/session/board_test.go:41–82`

The original round-robin bouts have rounds starting at one. Late matches are created with the default round value of zero.

`StageQueue` explicitly puts added pool bouts after the original queue. `DivisionReportingOrder` converts this ordered list to readiness booleans, then sorts the rows again by phase and round.

Consequently, late entrants can be scheduled first and existing paper labels can change.

The existing board test verifies increased counts but does not assert preservation of the original queue.

**Fix:** Preserve late-placement order in the reporting projection. Separate immutable sheet number, draw position and current call order.

**Test:** Capture all ten original UVic junior rows and labels, insert the sixth junior, and assert all ten remain stable with the five additional pairings appended.

---

### P1-03 — Late pool placement can recreate pairings against an excluded competitor

**Files**

- `internal/core/withdrawal.go:75–85`
- `internal/core/late.go:217–219,240–249`
- `internal/session/preparation.go:683–689`
- `internal/session/board.go:325–342`
- `internal/core/standings.go:107–121`

The withdrawal process retains the original competitor in the pool member list while separately excluding them from standings.

Late placement iterates the complete member list and creates additional matches, including against excluded competitors.

The resulting UI can have an unfightable pairing and inflated estimates.

**Fix:** Derive the active pool roster once. Use the same roster for placement previews, deterministic ID allocation, generated matches and standings.

**Test:** Five entrants → accepted withdrawal → late entrant. Assert the additional match count and opponents exclude the withdrawn person.

---

### P1-04 — Draw decisions outside the rules can silently stop advancement

**Files**

- `web/src/Court.jsx:360–456,465–499`
- `internal/session/court.go:526–564`
- `internal/core/outcome.go:147–180`
- `internal/core/schedule.go:204–209`
- `web/src/Court.jsx:1287–1315`

Hikiwake is selectable in the general outcome menu even when a winner is required.

The core records an advisory flag. A draw has no winner, so a winner-dependent feed cannot progress.

Similarly, a volunteer can choose a winner inconsistent with the entered totals. The backend honors the recorded winner and flags the discrepancy.

That aligns with D8's goal of recording reality, but the volunteer receives insufficient guidance before committing the result.

**Fix:** Create a reusable decision-preview function returning:

- Proposed outcome and winner.
- Rule exceptions.
- Standings contribution.
- Advancement consequence.
- Whether an additional acknowledgement or recorder is needed.

Require deliberate acknowledgement for exceptional outcomes. Offer a visible resolution path for a draw in a winner-required match.

**Test:** Unequal totals with a contrary winner, elimination draw, unpermitted hantei and a legitimate exceptional referee decision.

---

### P1-05 — Pool rankings are insufficiently transparent and the documented criterion is ambiguous

**Files**

- `docs/DECISIONS.md:35–42`
- `docs/DESIGN.md:222`
- `internal/core/standings.go:100–106,139–160,166–201`
- `internal/core/standings_test.go:108–127`
- `internal/session/board.go:585–597`
- `internal/export/export.go:287–299`

The criterion named `TiebreakWins` compares `Points`.

With the defaults, a win contributes two points and a permitted draw contributes one. One win plus two losses can therefore tie two draws plus one loss.

This is an intentional weighted-points implementation as demonstrated by the tests, but the organizer sees standings without the actual points column.

**Fix:** Clearly distinguish ranking by match points from ranking by wins. Expose the chosen rule, its weights and the calculated points in the UI and exports.

Do not change established tournament scoring silently. Introduce explicit configuration and preserve previous event semantics.

**Test:** Draw-heavy pools where wins and weighted-points rankings diverge.

---

### P1-06 — Small elimination fields can produce incomplete or impossible awards

**Files**

- `internal/core/draw.go:68–95,110–128,311–331`
- `internal/session/board.go:604–669`
- `internal/core/settings_test.go:194–207`
- `web/src/DivisionSettings.jsx:267–269,292–305`

Two edge cases stand out.

**Three-person single elimination:** One semifinal is an automatic bye. The award projection can still emit a shared-third entry for that semifinal despite having no loser.

**Three-person opening split:** The opening pool produces one championship qualifier. The ladder function returns without creating a championship match when its field contains fewer than two people. The placement calculation obtains champions from scheduled final matches.

This leaves the championship representation incomplete.

The existing small-field test primarily checks that planning does not panic.

**Fix:** Define automatic placements explicitly. Suppress impossible shared-third and runner-up awards. Recommend round robin or simple elimination when an opening split cannot produce meaningful separate ladders.

**Test:** Complete every supported format with two through eight entrants, then repeat after withdrawals and byes.

---

### P1-07 — Review propagation can miss an automatic final

**Files**

- `internal/session/board.go:418–422,435–439,484–511`
- `internal/session/board.go:604–642`
- `internal/core/schedule.go:243–260`

The queue's recursive review handling is good. The awards projection builds its review map from queue rows.

Automatic byes and omitted matches are absent from those rows. An automatic final dependent on a contested upstream result can consequently lack the review status of its feeder.

**Fix:** Calculate review dependency across the complete schedule graph, including hidden byes and automatic advancements. Share that result between queue, standings, awards and exports.

**Test:** Force an automatic final after withdrawal, correct an earlier result that conflicts with an already-fought feeder, and verify the championship remains under review.

---

### P1-08 — Rematch and Winner stays can create duplicate competitors

**Files**

- `web/src/Court.jsx:101–134`
- `cmd/shinpanda/court_api.go:160–168`
- `internal/session/court.go:49–79`
- `internal/session/board.go:139–176`

The frontend attempts to recover identity through exact name matching.

A displayed name may contain reordered family and given names, division, dojo or a numbered suffix. It may no longer equal the stored raw name.

If the lookup fails, the service can register another person under Adults.

**Fix:** Include `redID` and `whiteID` on every bout DTO. Submit existing IDs for shortcuts. If unavailable, require an explicit replacement choice.

**Test:** Same-name competitors, reordered name display, Japanese names, withdrawn winners and rematches after a correction.

---

### P1-09 — Torikeshi can restore a superseded target

**Files**

- `internal/session/court.go:427–436,478–497`
- `internal/core/scorecard.go:109–135`

A live kote is corrected to men. A later torikeshi reads the original point event and reconstructs a cancelled kote.

The correction history preserves that a target changed, but the effective cancelled mark can display the wrong target.

**Fix:** Resolve the original event for provenance and verify its type. Obtain the target and competitor from the currently effective mark on the displayed scorecard revision.

**Test:** Kote → Men → Torikeshi → reopen → export. The cancelled mark should remain Men.

---

### P1-10 — Swap history can reinterpret earlier marks against the wrong side

**Files**

- `internal/core/match_fold.go:112–140,256–262`
- `internal/core/scorecard.go:138–155`
- `cmd/shinpanda/court_api.go:89–105,141–155,192–205`

`ScoreRevision` captures marks, score and decision without saving the pairing at that revision.

History projection converts competitor IDs to Red and White using the current match pairing.

A live edit followed by a swap can therefore show old numerical totals alongside marks interpreted against the new sides. Participant corrections also do not enter the same visible correction list as ordinary score edits.

**Fix:** Store or reconstruct the actual pairing for each history revision and display explicit swap entries.

**Test:** Score, edit, swap, add another mark, confirm and inspect every historical row.

---

### P1-11 — Roster updates can overwrite newer changes and leave stale draw membership

**Files**

- `web/src/Preparation.jsx:145–159`
- `internal/session/preparation.go:205–225,253–286`
- `internal/core/roster.go:82–110`
- `internal/session/board.go:235–246,314–322`

The edit form submits the complete registration state, including attendance.

A stale window correcting a spelling can inadvertently restore an entrant another window marked withdrawn. Moving an entrant to another division can leave their existing stage membership intact while making them eligible for placement in a different division.

The system needs to distinguish a historical registration correction from an actual competition reassignment.

**Fix:** Submit changed fields only, attach expected revisions, and require a separate reviewed operation when an edit affects future draw membership.

**Test:** Concurrent name and attendance edits, division movement after draw, and movement after a completed bout.

---

## 3.3 P1 — Clock, frontend state and TV reliability

### P1-12 — The clock gains time on repeated pauses

**Files**

- `web/src/Timer.jsx:74–76`
- `web/src/Timer.jsx:157–166`
- `web/src/Timer.jsx:173–182`
- `web/src/Timer.jsx:213–221`

The timer rounds remaining time upward to whole seconds when it stops. The next restart uses that rounded value.

Ten intervals of 0.4 seconds can consume four real seconds while leaving the stored remaining seconds unchanged.

This is directly relevant to repeated yame and hajime calls.

**Fix:** Store remaining milliseconds and round only when rendering the display. Use a monotonic elapsed-time source during a running browser session and explicitly handle sleep, clock changes and recovery.

**Test:** Hundreds of short randomized start/stop intervals against a controlled reference clock. Assert bounded millisecond error.

---

### P1-13 — Navigating away from Court removes the active timekeeper

**Files**

- `web/src/app.jsx:1220–1271`
- `web/src/Court.jsx:946–959`
- `web/src/Timer.jsx:101–118,186–211`

Navigating to Competitors or recording another bout from paper unmounts the timer component.

The saved deadline can still exist, but the interval, expiry notification and keyboard listener disappear while the component is absent.

The underlying service supports paper entry during a different live bout.

`internal/session/session_test.go:77–128`

**Fix:** Move the active timer state and expiry handling above the tab-specific views. Keep a compact control surface accessible on every screen during live play.

**Test:** Run a clock, enter another paper result, register someone, allow expiry, then return to Court. Verify exactly one expiry notification and consistent remaining time.

---

### P1-14 — Restart recovery can invent an incorrect remaining period

**Files**

- `cmd/shinpanda/main.go:373`
- `web/src/Timer.jsx:53–69,78–87,120–138`
- `web/src/display.jsx:31–45,462–465,596–603`
- `docs/plans/2026-12-16-external-tv-display-design.md:55`

The application chooses an ephemeral loopback port. Browser storage is origin-scoped, as described in [MDN's localStorage documentation](https://developer.mozilla.org/en-US/docs/Web/API/Window/localStorage).

After a restart, the browser may have no access to the previous timer storage.

The initialization path can then use a full regulation duration while labeling the period as encho. A previously persisted clock can also disagree with the signed period.

**Fix:** Persist minimal clock checkpoints locally on start, stop, reset and period change. Never infer remaining official time after an uncertain recovery.

Display:

> Time remaining unknown. Confirm with the timekeeper.

This matches the sensible recovery principle already described in `docs/plans/2026-12-16-lora-multicourt-design.md:83`.

**Test:** Restart during running regulation, stopped regulation, first encho and multiple extensions, including blocked browser storage.

---

### P1-15 — Encho controls enforce some rules inconsistently

**Files**

- `web/src/Timer.jsx:226–254,322–334`
- `web/src/Court.jsx:813–821,1214–1222`
- `internal/session/court.go:304–325`
- `internal/core/outcome.go:143–165`

The clock permits preparing encho while stopped even when the bout is not tied or regulation has not expired. When the configured cap is reached, the timer removes the control entirely.

The general live undo logic excludes encho marks.

**Fix:** Use one encho action throughout the UI. Show normal preparation when appropriate, offer an explicit out-of-policy confirmation when ordered, and provide a correction path for an accidental period transition.

Use the accepted server period as the canonical number.

**Test:** Hidden timer, normal expiry, early extension, extra extension, rejected request and retry.

---

### P1-16 — TV privacy mode does not reliably remain private

**Files**

- `web/src/display.jsx:286,397–410,437–439`
- `web/src/display.jsx:481–503,563–573`
- `web/src/display.jsx:844–875,997–1011`
- `cmd/shinpanda/session_http.go:34–47`
- `internal/session/session.go:405–410`

The public bout projection removes sensitive fields, which is a substantial improvement.

However:

- `/display` fetches the general session summary list even when launched for a known session.
- Its toolbar contains a link back to the desk and a selector for other sessions.
- Privacy mode initializes as live after reload.
- Escape or a layout command can leave privacy mode.
- Session summaries can include raw internal availability errors.

This is primarily a local presentation risk today. It becomes an authorization boundary once remote viewers are introduced.

**Fix:** Launch directly into a bound public court presentation. Avoid fetching the private session list for an explicitly selected display. Persist privacy mode and require a deliberate Resume live action. Return sanitized public errors.

**Test:** Activate privacy, reload, press Escape, change layout, reconnect HDMI and simulate a lost remote command.

---

### P1-17 — Slow display responses can be repeatedly cancelled

**Files**

- `web/src/display.jsx:413–456,472–477`
- `cmd/shinpanda/display_api.go:47–59,163–174`

Each refresh aborts its predecessor. The 1.5-second polling interval and frequent broadcast messages can continually cancel a slow request.

If every response takes longer than the interval, the display can appear unavailable despite a functioning backend.

The client has request-sequence protection, but the public payload lacks the monotonic state revision promised by the design.

**Fix:** Allow one in-flight refresh. Coalesce additional notifications into a pending refresh. Use a reasonable timeout, retry backoff and server-provided revision.

**Test:** Simulate two-second responses, rapid score entries, reordered responses, session changes and recovery from a 25-second outage.

---

### P1-18 — A correction or paper backfill can become the TV's latest completed bout

**Files**

- `internal/core/match_fold.go:229–234`
- `internal/session/session.go:745–751`
- `cmd/shinpanda/display_api.go:119–127`
- `web/src/display.jsx:584–589,1079–1083`
- `web/src/app.jsx:895–899,1186–1195`

History is sorted using the latest result event.

Correcting yesterday's opening bout after today's final can make that opening bout the latest item in history. The TV can then hold the wrong completed result during bow-out, and Rematch can use the wrong pairing.

**Fix:** Preserve original completion order separately from latest administrative revision. Track the last on-floor completion per court. Apply corrections to a held result without replacing it with an unrelated older bout.

**Test:** Complete A, complete B, correct A, enter an old paper result, reload the display. B should remain the last physical completion unless explicitly replaced.

---

### P1-19 — TV calls can disagree with the desk

**Files**

- `internal/session/board.go:414–417,457–468`
- `cmd/shinpanda/display_api.go:129–160`
- `web/src/app.jsx:910–912`
- `web/src/display.jsx:584–589,769–787`

The desk filters ready pairings before taking three.

The display slices the full reporting order before rendering it. Three waiting rows can push the actual ready pairing outside the visible deck, particularly while a bout is live.

The availability test also does not explicitly exclude competitors already fighting.

**Fix:** Produce a shared court-call projection that distinguishes:

- On court.
- Report now.
- On deck.
- Waiting for a feeder or participant.

Apply limits after selecting the visible competitors. Retain awaiting rows in a secondary area.

**Test:** Several waiting pairings followed by a ready bout, an athlete currently fighting, a recent withdrawal and a corrected feeder.

---

### P1-20 — Requested display court is only partially honored

**Phase 3 dependency.**

**Files**

- `cmd/shinpanda/session_http.go:274–282`
- `cmd/shinpanda/display_api.go:89–117,163–174`
- `internal/session/session.go:694–705,732–742`
- `web/src/display.jsx:413–426`

The public API accepts a court query, but the general session view selects the local court's name and active bout before the public projection is constructed.

A request for Court B can consequently obtain B's filtered history with Court A's name and no active B bout.

The frontend also does not propagate a court selection through its polling URL.

**Fix:** Construct public state directly from the requested authorized court and tournament snapshot. Validate that the court exists. Resolve its own name, active pairing, history and queue.

**Test:** Simultaneously active Courts A and B with independent names, different marks, distinct held results and overlapping session updates.

---

## 3.4 P1 — Storage, concurrency, replay and synchronization

### P1-21 — A committed score can be reported to the browser as a failed save

**Files**

- `internal/session/session.go:517–536`
- `internal/session/session.go:547–554,667–683`
- `internal/store/writer.go:65–85`
- `web/src/app.jsx:854–880`

The tournament database commits its event independently of the catalog transaction.

The service subsequently obtains the projection, saves the catalog summary and commits the catalog transaction.

If a later operation fails, the original score may already be durable while the HTTP request reports failure.

The frontend preserves only one in-memory request identity and replaces it when another action is attempted.

**Fix:** Treat the tournament log as authoritative. Rebuild summary caches independently where possible. Provide reliable request-status reconciliation for uncertain saves and retain pending request IDs until their outcome is known.

**Test:** Inject failure after the tournament commit but before summary save, during catalog commit and after the server constructs the response. Reload and retry. Verify exactly one point.

---

### P1-22 — Batch idempotency is defined per generated event, leaving command-level gaps

**Files**

- `internal/session/preparation.go:130–202`
- `internal/store/writer.go:73–80,95–99,115–135`

A registration request generates independent request IDs for each competitor index and optional setup events.

Reusing the same outer request ID with an extended competitor list can reuse previous entries while adding new ones. A shortened list can also succeed despite representing a different command.

This is possible because the original command membership is not independently bound to its request identity.

**Fix:** Store a command-level manifest or digest covering normalized input, operation kind and ordered membership. Keep event-level receipts for replay and recovery.

**Test:** Retry a batch with appended, removed, reordered and changed entries. Only the exact original command should be acknowledged.

---

### P1-23 — Local receipt fast paths can acknowledge events that replay no longer applies

**Phase 3 dependency.**

**Files**

- `internal/store/writer.go:115–161`
- `internal/session/session.go:583–592`
- `internal/core/tournament.go:37–49`

When the local request cache exists and no other envelope uses the same request ID, the writer can return the cached event before checking its current canonical application.

A later import can change the relevant authority or ordering without introducing another receipt with that same request ID.

The old action can remain stored but cease contributing to canonical tournament state.

**Fix:** Validate cached signed receipts against the accepted reducer whenever imported history or authority has changed. Distinguish recorded, applied, superseded and rejected actions. Preserve the legacy receipt migration path deliberately.

**Test:** Accept a local result, import a canonically earlier ownership change, replay, retry the original action and verify that the response accurately describes its disposition.

---

### P1-24 — Quarantine and accepted event identity require stronger separation

**Phase 3 dependency.**

**Files**

- `internal/core/log.go:49–75,117–126`
- `internal/store/restore.go:41–50`
- `internal/store/projection.go:25–32`
- `internal/store/store.go:120–158`
- `internal/store/writer.go:167–172`

Unverified envelopes can occupy identities in quarantine. Restoration reserves IDs before rechecking enrollment. Writer sequence selection also considers the persisted events table.

The normal reducer reconstruction path discards the diagnostics returned by `rebuildLog`.

These behaviors create potential problems during damaged-log recovery or untrusted pack import, including conflicting identities, misleading sequence progression and invisible verification failures.

**Fix:**

- Keep bounded incoming staging separate from trusted event identity.
- Validate the pack's tournament association and sender authorization.
- Derive local sequence progression from trusted local writer history.
- Surface verification and replay diagnostics to the organizer.
- Preserve disputed evidence for review.

**Test:** Conflicting quarantine entries, later enrollment, invalid records, damaged local history, genuine replacement events and restart.

The radio blueprint already recognizes the quarantine concern.

`docs/plans/2026-12-16-lora-multicourt-design.md:101`

---

### P1-25 — Confirmed results depend on marks that the proposed radio rescue mode suspends

**Phase 3 architecture blocker.**

**Files**

- `docs/plans/2026-12-16-lora-multicourt-design.md:35–45`
- `cmd/shinpanda/court_api.go:283–284`
- `internal/core/scorecard.go:293–304`
- `internal/core/match_fold.go:184–218`
- `internal/core/tournament.go:37–49`
- `internal/core/version.go:5–32`

A normal live confirmation supplies a decision. Scorecard preparation adds captured rules and participants. The fold derives its score from the accumulated live marks.

The radio design gives confirmed results high priority while suspending lower-priority live marks in Rescue Mode.

**Failure scenario**

1. Court B awards two ippon.
2. The final confirmation arrives at Main before those marks.
3. The local projection lacks the live tally.
4. Main can derive an incorrect score alongside the declared winner.
5. Pool standings or another court's pairing can temporarily reflect incomplete evidence.

Eventual convergence does not prevent an incorrect temporary decision from being acted upon.

**Fix:** Treat a live result and its required scorecard evidence as one application unit. Either deliver the complete required dependency set or hold the result pending until the necessary history is present.

A self-contained confirmed-result snapshot is another option if its relationship to preceding marks is explicitly validated.

Maintain distinct statuses for:

- Received.
- Durably stored.
- Verified.
- Applied.
- Awaiting missing evidence.

**Test:** Deliver confirmations before marks, after partial marks, after missing corrections and across recovery. No incomplete score should become an authoritative published result.

---

### P1-26 — Court ownership lacks assignment generations

**Phase 3 architecture blocker.**

**Files**

- `internal/core/authority.go:51–94`
- `internal/core/tournament.go:72–86,173–183`
- `internal/core/match_fold.go:29–34`
- `docs/plans/2026-12-16-lora-multicourt-design.md:68–83`

Main-table authority already uses a revision reference.

Court reassignment currently compares the previous device identity. A sequence of Laptop 1 → Laptop 2 → Laptop 1 cannot distinguish the first assignment of Laptop 1 from the later assignment using identity alone.

The revised blueprint correctly recognizes this.

**Fix:** Bind court changes to the previous assignment event, assign a monotonically increasing generation, and capture the assignment reference in every court-authored action.

Implement the complete enrollment and role model before distributing writers. `DeviceEnrolled` and ownership transfer event types currently have no tournament projection.

**Test:** Delayed former-owner events, repeated ownership, concurrent emergency replacement, stale standby and return of the original main.

---

### P1-27 — The general session service will become a performance bottleneck

**Files**

- `internal/session/session.go:336–338,405–458`
- `internal/session/session.go:649–664,686–750`
- `internal/session/board.go:414–417`
- `internal/core/eligibility.go:49–57`
- `internal/core/late.go:303–328`
- `internal/session/preparation.go:443–448,486–498`

The service uses one broad mutex. Court saves and general view generation share access.

Availability checks repeatedly call `InjuryHolds`, which scans all matches. Repeating this while generating a queue can cause quadratic work.

The public TV endpoint also obtains a general detailed session view before projecting its smaller payload.

For context, a single 300-person round robin would contain 44,850 matches. That is a mathematical stress case, not an observed benchmark or a typical tournament format.

**Fix:**

1. Build a competitor-to-active-holds index once per snapshot.
2. Cache derived public and desk views by tournament revision.
3. Recalculate only when state changes.
4. Show a size and time warning before generating exceptionally large draws.
5. Benchmark the complete HTTP and projection path before changing the locking architecture.

**Test:** Realistic club, several hundred-person regional event and accidental large-round-robin fixtures with simultaneous display polling and scoring.

---

### P1-28 — Single-instance startup fails open under slow initialization

**Files**

- `cmd/shinpanda/instance.go:95–102,182–204`
- `cmd/shinpanda/main.go:363–406`

The startup lock returns a no-op release function after approximately two seconds. A sufficiently slow first launch can permit a second process to proceed before instance publication.

SQLite locking protects many database operations, but separate processes create different ports, browser storage and live display channels.

**Fix:** Distinguish acquired, stale, busy and failed lock states. Wait for valid instance publication or provide a clear retry action. Avoid treating timeout as implicit ownership.

**Test:** Two simultaneous launches with artificial delays before server startup and instance publication.

---

## 3.5 P1 — Export, identity and privacy

### P1-29 — Court, standings and exports describe different score concepts

**Files**

- `cmd/shinpanda/court_api.go:160–191`
- `internal/core/outcome.go:182–195`
- `internal/export/export.go:189–195`
- `internal/core/standings.go:132–139`
- `internal/session/board.go:581–597`

The desk projects the scorecard totals. The export substitutes configured awarded ippon for fusen and kiken.

A live 0–0 fusen can therefore appear as 2–0 in the exported score column. Both values may be meaningful, but the distinction is undocumented in the output.

For winner-only paper results, pool totals can also display partial numerical accumulations alongside a missing-score status.

**Fix:** Expose separate recorded score and standings award fields. Mark incomplete totals clearly and retain unknown values through every view.

**Test:** Ordinary points, hantei, fusen, kiken, winner-only and partially reported pools across JSON, CSV, XLSX and print.

---

### P1-30 — Default exports contain more personal information than a public results sheet needs

**Files**

- `internal/export/export.go:126–140`
- `internal/export/export.go:202–223`
- `internal/export/export.go:312–341`
- `internal/export/export.go:793–831`

The exported data can include:

- Full operator identity.
- Injury cause.
- Correction information.
- Full roster and attendance.
- Internal flags.

Those fields are valuable in an organizer's private record. Publishing the same output to participants, parents or a public website can disclose unnecessary information.

**Fix:** Introduce two clearly labeled export audiences.

| Public results | Organizer record |
|---|---|
| Public competitor name | Full registered name |
| Dojo code | Full roster and status |
| Placement and decision | Scorecard and correction history |
| Authorized public scores | Recorder and reviewer identity |
| Generic kiken label | Restricted administrative detail |

Default the sharing workflow to public results. Provide an explicit private-record download.

**Test:** Assert prohibited private fields are absent from every public output, following the existing TV test pattern in `cmd/shinpanda/session_http_test.go:158–217`.

---

## 3.6 P2 — Hardening, accessibility and maintainability

| ID | Finding and evidence | Failure scenario | Concrete fix |
|---|---|---|---|
| P2-01 | **Read-only GET claims are overstated.** `docs/STATUS.md:31`, `internal/session/session.go:405–422`, `internal/store/store.go:40–53` | Listing sessions can update cached summaries and open databases in read/write mode. | Separate cache maintenance from ordinary reads or accurately document the bounded cache mutation. Test file and database changes during GET. |
| P2-02 | **A failed standings calculation can disappear silently.** `internal/session/board.go:562–565`, `internal/core/standings.go:132–138` | An invalid or overflowing total causes a pool table to be skipped. | Return an explicit unavailable-standing diagnostic and prevent a misleading final export. |
| P2-03 | **Repeated pool encounters have ambiguous completion semantics.** `internal/core/standings.go:117–160,171–174`, `internal/core/standings_test.go:145–165` | Every result contributes to standings, while completion counts unique participant pairs. A deliberately repeated encounter can change a previously complete pool. | Define single or repeated encounter policy and derive completion from the expected schedule where applicable. |
| P2-04 | **CSV sanitization has locale-dependent gaps.** `internal/export/export.go:45–63,236–241` | The sanitizer handles common ASCII formula prefixes, but some spreadsheet locales recognize additional characters. | Add locale-aware defensive handling and test in supported spreadsheet applications. Avoid describing CSV as universally safe. |
| P2-05 | **XLSX changes literal text unnecessarily.** `internal/export/export.go:461–473` | Inline string cells receive the CSV apostrophe prefix, which can alter displayed text. | Keep correct XML escaping and explicit string typing, with separate CSV-specific formula protection. |
| P2-06 | **Printed bout identification is incomplete.** `internal/export/export.go:146–175,796–809` | A volunteer cannot reliably distinguish identically labeled bouts from separate stages after a correction. | Print immutable code, division, stage and actual scorecard revision. |
| P2-07 | **AJKF presentation can lose totals-only information.** `web/src/display.jsx:48–56,64–86,122–133,678–708` | A paper score without marks has empty ledger slots. A draw's outcome summary omits the numerical totals. | Show explicit totals-only presentation without fabricating targets. |
| P2-08 | **Dynamic AJKF columns can exceed display width.** `web/src/display.jsx:82–98`, `web/src/display.css:638–646,684–702` | Many recorded points expand both score grids until the parent clips content. | Set a bounded width calculation and switch to a numerical overflow presentation when necessary. |
| P2-09 | **An optional countdown can continue during a stale display feed.** `web/src/display.jsx:592–603,1022–1076` | A clock based on cached browser state can continue moving beneath an outage warning. | Suppress the optional countdown on prolonged outage and reset clock confidence on bout/session change. |
| P2-10 | **TV staleness depends on wall time.** `web/src/display.jsx:427,592–594` | A system clock adjustment backward can delay stale detection. | Measure elapsed freshness using a monotonic reference and keep wall time for human-readable timestamps. |
| P2-11 | **Opening a TV after awaited permission can encounter popup restrictions.** `web/src/app.jsx:957–981` | Browser permission or display enumeration delays window opening beyond user activation. | Open a safe blank presentation immediately on click, then apply optional placement and navigate it. Provide a visible manual fallback link. |
| P2-12 | **Session navigation has asynchronous response races.** `web/src/app.jsx:804–817,845–852,854–874` | An older slow open response can replace a more recent session selection. | Use navigation generation checks or cancellation and bind returned saves to the session currently being displayed. |
| P2-13 | **The full status page bypasses Quit confirmation.** `web/src/LaptopStatusModal.jsx:175–177`, `cmd/shinpanda/status.html:9`, `cmd/shinpanda/main.go:272–276` | A volunteer can shut down the application from the full status page during a live bout. | Route both interfaces through the same guarded shutdown workflow and check active sessions. |
| P2-14 | **Modal focus management is incomplete.** `web/src/Glossary.jsx:109–153`, `web/src/LaptopStatusModal.jsx:62–76`, `web/src/Timer.jsx:186–211` | Keyboard focus can escape a modal, or return unpredictably to scoring controls. | Implement a shared accessible dialog with focus containment, Escape handling and focus restoration. |
| P2-15 | **Dead form state and duplicated CSS.** `web/src/Court.jsx:269–271,417,475`, `web/assets/court.css:1513–1522` | Unused `showOther` state and competing alert definitions obscure intended behavior. | Remove the unused state and consolidate the duplicate selector. |
| P2-16 | **Frontend behavioral coverage is thin.** `web/package.json:4–7`, `cmd/shinpanda/session_http_test.go:158–237` | Pure model tests and HTTP tests can pass while a React form sends a stale decision. | Add component tests for submission, timer persistence, navigation, reporting order and the display. |
| P2-17 | **Unsigned preview artifacts can be published under stable-looking release tags.** `.github/workflows/release.yml:3–7,79–96,105–117` | A plain `v` release tag publishes unsigned binaries without prerelease classification. | Restrict unsigned release publication to preview tags. Require the signed distribution process for stable tags. |

For CSV, the issue is supported by [OWASP's CSV Injection guidance](https://community.owasp.org/attacks/CSV_Injection), which identifies full-width formula-initiating characters in some environments and risks during spreadsheet re-saving. I did not reproduce those behaviors in an installed spreadsheet application.

For modal handling, the [W3C modal dialog pattern](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/) provides a suitable acceptance standard.

---

## 3.7 Security and CSP assessment

The existing local security posture has several good properties.

`cmd/shinpanda/main.go:279–290,373–381` establishes:

- Loopback-only binding.
- Exact Host checking.
- Go cross-origin request protection.
- No-store caching.
- MIME sniffing protection.
- Same-origin script loading.
- Frame ancestor restrictions.
- Restricted connection and form destinations.

The print workflow uses an external JavaScript asset.

`internal/export/export.go:838–840`, `web/assets/print.js:1–3`

The current CSP permits inline styles. That is consistent with existing status and print styling and dynamic grid layout.

`cmd/shinpanda/status.html:5–8`, `internal/export/export.go:702–731`, `web/src/display.jsx:94–98`

I did not identify a reason to introduce a heavy CSP nonce framework before the club trial.

The important future boundary is Phase 3. Keep the current private desk server restricted to loopback. Provide authenticated, role-scoped synchronization and public-display services separately when networking is implemented.

The public display must never acquire access to the private desk simply because both use a browser.

---

## 3.8 Tests that deserve particular attention

The repository has valuable backend tests. In particular:

| Existing coverage | Evidence |
|---|---|
| Concurrent durable retries and recovery | `internal/store/writer_test.go:22,181,239,282` |
| Rejected write rollback | `internal/store/write_batch_test.go:8` |
| Restart and quarantined events | `internal/store/restart_test.go:41,82,155` |
| Two-desk correction concurrency | `internal/session/session_test.go:129–185` |
| Sunday draw and correction handoff | `internal/session/sunday_test.go:10,202,276` |
| Injury clearance | `internal/core/eligibility_test.go:9` |
| Pool playoff revision binding | `internal/core/playoff_test.go:8` |
| Team forfeits and representative bouts | `internal/core/team_encounter_test.go:140,173,212,319` |
| Export structure and escaping | `internal/export/export_test.go:63,90,146,164` |
| Public display privacy | `cmd/shinpanda/session_http_test.go:158–217` |
| UVic cross-session workflow | `cmd/shinpanda/uvic_walkthrough_test.go:22–305` |

Existing tests should be retained. The highest-value additions concern interactions between features that already have individual coverage.

### Proposed regression matrix

| Test scenario | Expected outcome |
|---|---|
| Correct existing kiken cause | New winner and correct injury hold survive restart |
| Swap in one tab, mark in another | Stale mark rejected |
| Edit point target, then torikeshi | Cancelled mark retains corrected target |
| Withdraw, accept changes, place late entrant | Every required bracket result remains reachable |
| Late pool addition | Original paper codes and call order remain stable |
| Withdrawal followed by pool addition | No new pairing against an excluded entrant |
| Three-person formats | Correct championship and no fictional outstanding award |
| Paper score without marks | Numerical score remains visible where appropriate |
| Repeated short timer stops | No accumulated rounding gain |
| Navigate during active timer | Timekeeping and expiry continue |
| Process restart in encho | Recovery requests timekeeper confirmation when necessary |
| Delayed TV response | Eventually refreshes without cancellation starvation |
| Privacy mode followed by reload | Presentation remains private |
| Correct an earlier completed bout | TV continues holding the latest physical completion |
| Tournament commit followed by catalog failure | Retry produces exactly one recorded action |
| Confirmed result arrives before marks | No incomplete authoritative score is published |
| Court ownership returns to an earlier laptop | Old-generation actions cannot become current actions |
| Public export | No operator identity, injury cause or private roster data |

---

# Part 4 — Prioritized Roadmap / Action Plan

## Stage 1 — Correctness stabilization before the club trial

**Objective:** A volunteer can score, correct and finish the planned tournament without software-induced result discrepancies.

Work in this order:

1. Fix kiken correction serialization.
2. Protect every live mutation against stale pairing and scorecard revisions.
3. Prevent late-entry reuse of closed withdrawal slots.
4. Preserve pool ordering and exclude withdrawn opponents from late placement.
5. Fix the torikeshi target and rematch identity defects.
6. Implement decision previews and exceptional-result confirmation.
7. Expose authorized injury clearance.
8. Fix clock precision and navigation behavior.
9. Make uncertain saves and timer recovery explicit.
10. Add focused browser-level regression coverage.

**Gate:** All three P0 scenarios and the ordinary club-facing P1 scenarios have automated regression tests. Every eligible bout in the UVic fixture can be completed and reconciled with the expected result.

## Stage 2 — Conduct the human UVic rehearsal

Use the exact fixture specified in `docs/plans/2026-11-23-phase-2-uvic-club-flow.md:14–19,42–48`.

### Suggested rehearsal script

| Step | Exercise | Pass criterion |
|---|---|---|
| 1 | Start from a closed application without internet | Volunteer reaches Practice Mode independently |
| 2 | Record two points and correct one | Volunteer can explain the resulting score |
| 3 | Prepare five juniors and ten adults | 23 bouts and 114-minute estimate |
| 4 | Quit Friday's session and reopen Sunday | Same participants and draw |
| 5 | Register a sixth junior | 28 bouts and 129-minute estimate |
| 6 | Skip an unavailable competitor | Appropriate next competitor is called |
| 7 | Record a paper result during live scoring | Active bout and clock remain accessible |
| 8 | Correct a result that changes a feeder | Current and downstream state remain explainable |
| 9 | Simulate withdrawal and schedule revision | No unintended fusen |
| 10 | Hand the laptop to another volunteer | Incoming volunteer identifies current, next and disputed results |
| 11 | Finish all bouts and resolve ties | Placements match the independent paper calculation |
| 12 | Export results | CSV, workbook and printed results agree |

### Measurements to collect

- Time from launch to first live bout.
- Number of unsolicited prompts or interventions.
- Mistaken actions and recovery time.
- Number of uncertain saves.
- Number of paper discrepancies.
- Time required to complete the volunteer handoff.
- Whether waiting competitors correctly identify where and when to report.

My proposed acceptance thresholds are zero unexplained result discrepancies, zero unresolved lost or duplicated actions, and an independent handoff without developer assistance.

These are proposed evaluation criteria, not measurements already achieved.

## Stage 3 — Complete the most useful Phase 2 functionality

**Objective:** Turn a successful rehearsal into a repeatable club application.

Prioritize:

1. Immutable short match identifiers.
2. Printable court sheets.
3. Paper verification and correction status.
4. Separate public and private exports.
5. Manual recovery copy and tested restoration.
6. Rule presets and standings explanations.
7. Name and dojo display preferences.
8. Draw ordering preview.
9. Reusable club roster.
10. CSV import and duplicate review.

Run Windows and secondary-laptop verification before distributing the venue build, as already specified in `docs/STATUS.md:65–67`.

A small preview release becomes reasonable after the human gate, recovery testing and highest-risk fixes.

## Stage 4 — Make the existing external TV dependable

**Objective:** One volunteer laptop and one HDMI display operate throughout a real event.

Required verification:

- 1280×720 projector.
- 1920×1080 TV.
- High-DPI Windows laptop.
- Mixed Latin and Japanese names.
- Overscan margins.
- Duplicate names.
- Winner-only and totals-only paper entry.
- Several unavailable competitors.
- Rapid marks and corrections.
- HDMI disconnect and reconnect.
- Browser reload in privacy mode.
- Laptop sleep and resume.
- Backend unavailability and recovery.
- Eight hours without reconnect intervention.

The final criterion already exists at `docs/ROADMAP.md:127`.

## Stage 5 — Phase 3 core synchronization

**Objective:** Six courts can continue independently and converge without silently changing their official record.

Implement in this order:

1. Explicit device enrollment and authorization projection.
2. Court assignment generations and main-table authority transitions.
3. Bounded, verified import with visible diagnostics.
4. Command-level request identity and reconciliation.
5. Dependency-aware result application.
6. Signed USB packs and idempotent import.
7. LAN synchronization using the same import semantics.
8. Standby main promotion and stale-main recovery.
9. Isolated Whiteboard capture and supervised attachment.
10. Six-court failure simulation and paper reconciliation.

The existing gate in `docs/ROADMAP.md:101–117` is a suitable starting point.

I would strengthen it to require agreement on accepted tournament state, unresolved conflicts, paper-check status and published results throughout recovery.

Convergence after every packet eventually arrives is necessary. Tournament usability also requires safe behavior while packets are still missing.

## Stage 6 — Regional tournament features and radio experiments

Proceed after the earlier gates:

- Formal team registration and competition.
- Manual seeding and dojo separation.
- Head-table oversight.
- Court movement and assignment.
- Advanced awards.
- Additional print templates.
- Remote public display subscriptions.
- Venue-tested radio backup if justified.

The proposed radio experiments can proceed independently as research, provided that hardware suitability and applicable certification are verified first.

`docs/plans/2026-12-16-lora-multicourt-design.md:12–20,105–112`

---

# Final assessment

Shinpanda's strongest idea is that an offline tournament application can preserve the speed and flexibility of paper while making corrections, handoffs and results easier to follow.

The existing implementation already has many of the difficult foundations:

- A durable local event history.
- Explicit participant identities.
- Recorded rule snapshots.
- Correct distinction between unknown scores and zero scores.
- A practical single-binary deployment.
- A real practice environment.
- An increasingly useful external display.

The next development cycle should concentrate on the ordinary disruptions of a kendo tournament — someone arrives late, the tasuki are reversed, the timekeeper stops repeatedly, the official paper disagrees, the laptop is handed over, or the TV reconnects.

**My recommendation is to freeze major feature expansion, resolve the three P0 findings, complete the essential scoring and recovery fixes, and run the UVic human trial.** Use the observed volunteer difficulties to determine the next development priorities.

That path offers the clearest improvement in reliability and usability while preserving the project's simplicity.