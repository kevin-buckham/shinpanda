# Shinpanda audit

**How this was checked:** static reading only. I had no shell, so I ran no tests, linters, builds or browsers. Nothing in the repo was changed. Gaps in coverage are listed at the end.

## 1. Executive summary

1. **The core is strong, but the desk blocks people in ways the core doesn't.** The event log, bracket math and correction audit are solid. The session layer and UI refuse things that really happen, such as a mis-started bout, a paper result for someone marked away, or round 2 while round 1 is open. This breaks "record reality, never block".
2. **Three problems should be fixed before any real club night:**
   - Swapping tasuki can credit points to the wrong person.
   - A bout started by mistake can't be cancelled.
   - Valid paper results are rejected.
3. **Draws are one-click, permanent and unshuffled.** Pairings follow registration order, so a list pasted dojo by dojo pairs clubmates. There is no preview, shuffle or redo, although core already has seeded draws with dojo separation.
4. **The court TV can call the wrong people.** Its order runs division by division and can't be changed. Late pool entrants jump to the front, and correcting an old result can put that bout back on screen as "BOUT COMPLETE".
5. **The next step is a volunteer with paper, not a radio.** The human rehearsal and the Windows laptop check are both still open. There is also no backup button. Do these before LoRa, more TV styles or an announcer desk.

---

## 2. Part 1: Design vs requirements

### Promises the desk doesn't keep

| Promise | What the code does |
|---|---|
| Rules never prevent recording reality (`DESIGN.md:19`) | `readyPair` rejects paper unless the row is "ready" or the outcome is fusen (`internal/session/court.go:157-184`, `:664-667`). A test pins this for absent people (`session_test.go:260-263`). |
| Undo everywhere; undo a confirmed result (`DESIGN.md:15`, `:333`) | Core supports `ResultVoided` (`match_fold.go:239-252`), but no desk action reaches it (`court_api.go:235-314`). |
| Backups every few minutes and on every result (`DESIGN.md:538`) | `Store.Backup` exists (`store/backup.go:12`), but there is no route, button or restore flow. `STATUS.md:67` calls scheduling "optional polish". |
| Seeded draws and dojo separation | Built in core, unused by `prepareDraw` (`preparation.go:366-380`, `:442-471`). |
| Organizer decides tie policy, tiebreaks, encho and so on | The desk sets only format and whole-minute bout length (`DivisionSettings.jsx:121-131`). |
| Late pool bouts go to the end of the queue (`DESIGN.md:275`) | They sort first (see P1-3). |
| Injury clearance | Exists in core (`eligibility.go:27-45`), with no desk action. |

### Documentation drift
- Docs still say `/tv`; the shipped route is `/display`. The Phase 4 display boxes are unticked although much of it shipped.
- `DESIGN.md:56` requires initials for corrections. The `none` policy writes "Desk" instead (`court.go:273-275`).
- Not found in the desk:
  - short match codes (`A-12`)
  - pre-filled court sheets
  - paper-check marking
  - per-event dojo abbreviations
  - pools feeding a knockout
- TV labels use the formatted full name plus "· Group · Dojo · #2" (`board.go:157-178`), not the nafuda name spectators see on the tare.

### Hidden assumptions that will hurt

**Phase 2 trials**
- One running order fits everyone. Divisions are simply joined end to end (`board.go:282-309`).
- One desk tab is open. A second launch opens another tab, and tabs don't refresh each other.
- Browser storage lasts. The random port (`main.go:373`) discards the clock, theme, flip and TV preferences on every restart.

**Phase 3 sync**
- One active bout per court. Two after a merge make the whole session refuse to open (`session.go:738-740`).
- Competitor edits resend every field (`preparation.go:255-281`), so a rename on one laptop can undo attendance set on another.
- `?court=` returns the desk's own court name and only its active bout (`display_api.go:94-117`).

### Strengths to protect
- Pure, deterministic core with property tests, signed append-only history and visible corrections.
- `ScoreUnreported`: the app admits when it doesn't know a score.
- Retry receipts, atomic batches, and refusal to replace a missing log silently.
- The minimized public TV feed and the hidden public countdown (D38).
- Loopback-only server with host, cross-origin and CSP checks.
- One file, no install, paper as the authority.

---

## 3. Part 2: Features and usability

### Four journeys

**First-time volunteer.** Good: the two-door Welcome, Practice Mode, large strike buttons, visible Undo and the glossary. They get stuck when they tap the wrong bout, when "Paper entry" is offered and then refused, or when the server stops and they see only a raw browser error.

**Head-table organizer.** Good: list paste, late-arrival prompts, absence triage and exports. Missing: draw preview and redo, division running order, a sheet to print *before* play, and backup.

**Competitor in bogu.** Good: large names, colour plus text labels, and stale-feed warnings. The weak point is trust. "REPORT NOW" can name the wrong division, a late entrant, or someone who has just stepped off court.

**Shinpan / shinpan-cho.** Good: marks, history and named corrections. Hard: bout numbers shift after late entries, export numbers shift after corrections, and nothing shows which results were checked against paper.

### Improve what exists

| Change | Impact | Effort | When |
|---|---|---|---|
| "Cancel start" and "Void result", both logged | High | S–M | Before club trial |
| Swap asks "Do the points stay with the colour or the person?" | High | S | Before club trial |
| Accept any paper result with known names; warn and flag | High | S | Before club trial |
| Draw preview: shuffle, separate dojos, reorder, accept | High | M | Before club trial |
| Discard a draw while no bout has started | High | M | Before club trial |
| "Not saved. Write it on paper" message, plus automatic refresh | High | S | Before club trial |
| Choose which division runs now; TV follows | High | M | Before club trial |
| "Cleared to continue" action after kiken | Med | S | Before club trial |
| Fixed bout numbers that never change | High | M | Phase 2 |
| Plain-language tie presets: draw / one encho then hantei / encho until decided | High | M | Phase 2 |
| Warn when someone would fight back to back | Med | M | Phase 2 |
| Quick-bout guests stay out of the Adults roster | Med | S | Phase 2 |
| "Keep as fought" for a pairing under review | Med | M | Phase 2 |
| Bout length in mm:ss | Med | S | Phase 2 |

### High-leverage additions

| Feature | Why | Impact | Effort | When |
|---|---|---|---|---|
| **Back up now**, plus automatic copies | One dead laptop shouldn't lose the day | High | M | Before club trial |
| **Printable court sheets** with match codes | Makes paper and app one system | High | M | Phase 2 |
| **"Checked against paper" tick** and an unchecked list | Gives shinpan-cho a clear finish line | High | M | Phase 2 |
| **Restore from backup** screen | A backup isn't proven until restored | High | M | Phase 2 |
| **Public vs archive export** | Posted sheets shouldn't show volunteer names or injury causes | Med | S | Phase 2 |
| CSV/Excel roster import | Paste already covers club size | Med | M | Phase 3+ |
| LAN and USB sync | The real multi-court need | High | L | Phase 3+ |

### Cut or defer
- **Defer:** LoRa until LAN and USB sync have worked at an event; also the announcer desk, native display detection and general team builder.
- **Freeze:** new TV styles and themes. Two layouts and two styles are enough.
- **Cut from Welcome:** the "Phase 3 preview" panel (`app.jsx:267-273`).
- **Hide by default:** the five-a-side form and the detailed time-budget fields.

---

## 4. Part 3: Code review

P0 means fix before a real club night, P1 before relying on it for an event, and P2 as time allows.

### P0

**P0-1. Swap tasuki can give points to the wrong person**
`internal/core/match_fold.go:112-140`, `internal/session/court.go:344-349`, `web/src/Court.jsx:891-893`
- **Failure:** Mara is listed Red, but Emi is wearing red. Emi scores, the red flags go up, and the volunteer taps Red Men. After the swap, the point sits with Mara on White.
- **Cause:** marks follow the competitor ID, while volunteers score by colour. Tests pin this (`participant_corrected_test.go:68-71`, `ux_features_test.go:152`). The prompt "Swap sides and marks?" doesn't explain it.
- **Fix:** when marks exist, ask which is right and default to keeping points with the colour. Record the choice in the event and remap mark IDs in the fold. Events without the new field must replay as they do today.

**P0-2. A mistaken start traps the court**
`court.go:93-100`, `court_api.go:235-314`
- **Failure:** the volunteer calls the wrong pair. Every other start is refused until this bout has a result, so they must invent one. It then can't be voided and may advance a bracket.
- **Fix:** add a `BoutStartCancelled` event that returns the bout to the queue, and expose `ResultVoided`. If a later bout has been fought, warn and flag it.

**P0-3. Valid paper results are refused**
`court.go:168-178`, `:664-667`, `board.go:457-460`, `web/src/app.jsx:437-439`
- **Failure A:** round 2 was fought while one round 1 bout waits. The UI offers "Paper entry", then the server answers "this bout is no longer ready to call".
- **Failure B:** someone marked away did fight. Only a forfeit is accepted.
- **Failure C:** one unfinished late play-in is round 0, so it blocks all of round 1, live and paper.
- **Fix:** paper should check only that the bout exists, the pairing matches and it has no result. Save and flag everything else. For live calls, make round order a warning.

### P1

**P1-1. Kiken locks a competitor out with no way back**
`court.go:87`, `board.go:416`, `eligibility.go:47-58`
- **Failure:** someone hurt by an opponent's foul wins by kiken, but can't be called again. The roster still says "Ready" (`board.go:129-134`), and changing availability doesn't help.
- **Fix:** show "Injury hold" and add a clearance action that writes `MedicalClearanceRecorded`.

**P1-2. Draws are permanent and unshuffled**
`preparation.go:329-331`, `:366-380`, `DivisionSettings.jsx:293-307`
- **Failure:** one click before the last person registers fixes the bracket. Grouped lists pair clubmates in round 1.
- **Fix:** use core's seeded draw, show a preview, and add a discard event allowed only while nothing has started.

**P1-3. Late pool bouts jump to the front**
`late.go:244-247`, `reporting.go:98-103`, `board.go:440-446`
- **Failure:** a sixth junior joins. Their five bouts have round 0, so they come first, back to back. Every "Bout N" shifts against the paper, and the TV calls them now.
- **Fix:** in the reporting order, sort late additions after existing bouts and spread them out. Store a permanent number per bout. Current tests check only the total.

**P1-4. Correcting an old result rewrites "latest"**
`match_fold.go:229-230`, `session.go:747-750`, `display_api.go:119-127`, `app.jsx:897-899`
- **Failure:** correcting bout 3 while the court is idle shows bout 3 as BOUT COMPLETE. "Rematch" targets it, and export numbers change (`export.go:210-211`).
- **Fix:** keep a first-confirmed timestamp for ordering and a separate revision timestamp.

**P1-5. "REPORT NOW" ignores the division being run**
`board.go:282-309`, `display_api.go:129-143`, `app.jsx:910-912`
- **Failure:** the organizer runs the second division first. The TV and "Up next" keep calling the first.
- **Fix:** save a running order or current division, and use it for the desk, TV and print.

**P1-6. Rematch and Winner stays can create duplicate people**
`Court.jsx:101-135`, `session.go:725`, `court.go:69-78`
- **Failure:** they match the *display label* against the roster's full name. With duplicate names or a custom name order there is no match, so a new competitor called "Sam · Adults · #2" is registered. Retyping a guest's name also creates a duplicate.
- **Fix:** send competitor IDs with each bout and use them. Suggest existing names while typing.

**P1-7. Stale tabs and failed saves don't recover**
`app.jsx:854-882`, `:1061`
- **Failure:** a second tab keeps showing old state, and each tap returns an error without refreshing. If the app stops, the volunteer sees a raw fetch error.
- **Fix:** refetch after any failed save, listen for the `session` broadcast already being sent, and show a persistent "Not saved" banner.

**P1-8. No backup or restore for users**
`store/backup.go:12-34`, routes in `session_http.go:153-325`
- **Failure:** disk or laptop loss takes the day's digital record. Signing seeds live in the separate catalog, so a log backup alone needs a recovery flow.
- **Fix:** add the button, automatic copies after results, and a tested restore. Until then, quit the app and copy the **whole** data folder.

**P1-9. Winner-only forfeits stall pool ranking**
`Court.jsx:257-259`, `:330`, `match_fold.go:190-196`, `standings.go:132-134`, `:186-191`
- **Failure:** a paper fusen defaults to "Winner only". If a tie reaches ippon count, the pool says "Awaiting paper score", although the rules define the award as 2–0.
- **Fix:** treat fusen as a known award in standings. For kiken, count the award but keep any missing earlier marks flagged.

**P1-10. Normal decisions are flagged as rule breaks**
`rules.go:60`, `outcome.go:157-165`, `Court.jsx:372-391`
- **Failure:** single elimination defaults to unlimited encho. The clock still stops at 3:00 and offers Hantei, which is then flagged. Quick-bout draws are flagged too. Volunteers learn to ignore flags.
- **Fix:** give each format an explicit tie preset and use a permissive one for quick bouts.

### P2

**Scoring and state**
- `court.go:497`: Men changed to Kote, then marked torikeshi, shows as Men again. Read the current card, not the original event.
- `Timer.jsx:163`, `:181`: every stop rounds up to a whole second, adding up to a second per yame. Store milliseconds.
- `app.jsx:1062`: the whole form, including the clock's Stop button, is disabled during a save. Keep the timer outside it.
- `draw.go:276-295`: the first-listed person is Red in every pool bout. Balance sides.
- `withdrawal.go:48-74`: marking a withdrawn person Ready doesn't restore their removed bouts. Add an undo.
- `Court.jsx:128`: "Winner stays" always moves the winner to Red. Keep their side.

**Phase 3 readiness**
- `session.go:738-740`: flag two active bouts instead of failing to open.
- `preparation.go:255-281`: send only the fields that changed.
- `display_api.go:94-117`: resolve the requested court's own name and active bout.

**Display**
- `display.jsx:593`: if the first load never succeeds, the outage warning never appears and the TV shows "Standby".
- `Court.jsx:757-775`: the circle rule can be set only from the TV toolbar and lives in browser storage. Save it with the event.
- `scoreline.mjs:21`: the code calls "first per side" the AJKF standard. My recollection is that only the match's first ippon is circled. One web search didn't settle it, so ask a senior shinpan.
- `display.html:7`: `/favicon.png` doesn't exist in the assets.

**Export and privacy**
- `export.go:136-140`, `:796-808`: the printable sheet includes volunteer names and injury causes, including raw codes such as `opponent_foul`.
- `export.go:472-473`: numbers are written as text, and names starting with `=`, `+`, `-` or `@` show a visible apostrophe in Excel. Use numeric cells and skip the prefix for inline strings.
- `export.go:194`: "2 - 1" is one text cell. Use separate Red and White ippon columns.

**Security and operations**
- `session.go:407-409`: raw internal errors, possibly with file paths, reach the Welcome screen.
- `session_http.go:220-225`, `:275-280`: internal errors on export and display reads aren't logged.
- `instance.go:105-131`: launching a new version silently reopens the old running one. Compare versions.
- `instance.go:216-225`: no removable-drive warning on Windows.
- `release.yml:3-7`: checks run only on tags or manually, on Linux, without `golangci-lint`. Add push/PR checks and a Windows test job.

I found no remotely reachable security hole. The local-server protections look sound.

**Accessibility**
- The dialogs have no focus trap or focus return (`app.jsx:637-690`, `Glossary.jsx`, `LaptopStatusModal.jsx`).

**Maintainability**
- `session.go:568-576` classifies errors by matching English text. Use typed errors.
- `court.go:103-105` rotates by default while the HTTP API doesn't. Remove the older wrapper.
- What looks like a real person's name appears as placeholder text (`app.jsx:669`, `Court.jsx:713`, `Tiebreak.jsx:47`, `CloseFeed.jsx:30`). Use a fictional one.
- `Court.jsx` and `app.jsx` are each about 1,400 lines, with no component tests.

**Tests to add first**
- swap with existing marks
- cancel start
- paper out of round order
- paper for an away person
- late-pool order and numbering
- correction order on the TV
- return after kiken
- two desk tabs

---

## 5. Prioritized action plan

**A. Before the club trial**
1. Accept paper results regardless of readiness (P0-3).
2. Add Cancel start and Void result (P0-2).
3. Fix Swap with marks (P0-1).
4. Add injury clearance (P1-1).
5. Refresh after failed saves and show "Not saved" (P1-7).
6. Fix result ordering, late-pool ordering and Rematch IDs (P1-3, P1-4, P1-6).
7. Add draw preview, shuffle and discard (P1-2).
8. Let the organizer choose the running division (P1-5).
9. Add Back up now and automatic copies (P1-8).

**B. The trial itself**

10. Run the Windows laptop checklist.
11. Have a second volunteer run a club night with paper as the record. Log every hesitation, and test a mis-start, a late arrival, a paper-only result and an app restart.

**C. Finish Phase 2**

12. Permanent match codes, printable court sheets and the paper-check tick.
13. Tie presets and the forfeit scoring fix (P1-9, P1-10).
14. Tested restore, public/archive exports and a stable port.
15. CI on every push, then the documentation cleanup.

**D. Phase 3**

16. Fix the three sync blockers listed under P2.
17. Ship LAN and USB sync, then rehearse on two courts.
18. Revisit LoRa only if a real venue shows LAN and USB aren't enough.

---

## Not inspected or verified
- **Not run:** all tests, builds, linters, exports in Excel, and every browser or TV layout.
- **Not read:**
  - team-encounter code, `internal/sim`, and the `startupcheck` and `storagecheck` packages
  - `status.html` and `pages.yml`
  - phase 1 plans and design drafts
  - most test files
- **Only searched:** `court.css`. I didn't compare the built bundles with their source.
- **Kendo rules:** these points come from the repo docs and general knowledge, not a check against current FIK or Canadian rules.
- **Project memory:** MuninnDB access was denied, so I used no earlier context from it and saved nothing to it.
