# Stabilization review: fix six P0s before committing

I read the code but ran nothing: no tests, builds or browser. The findings below are traced through the source, not reproduced. I changed no files. I didn't review `playoff.go`'s callers, `docs/branding`, or all of `court.css`.

**If you're short on time:** hide Restore, fix P0 3–6, then P1 7–15.

## Part 1: Code review

### P0: data loss, wrong score or a stuck desk

**1. A restored session can't be scored.** `internal/session/backup.go:204-255`, `internal/store/backup.go:28`, `internal/store/trust.go:90`
- **Failure:** every backup is saved with `active_writer=NULL`, and restore never sets a writer. The session opens normally, then the first tap fails. The `pre-restore-*` copy has the same problem, so restoring that doesn't help.
- **On a new laptop:** lines 220-236 also create a random key that the log doesn't trust.
- **Fix:**
  - Hide Restore for this commit.
  - Then add a store method that resumes the catalog's original writer, only if its public key matches the one in `trust`.
  - With no matching key, open the session as clearly view-only.
- **Test:** restore, mark, confirm, reopen. The current test never writes after restoring.

**2. Restore can replace the live session without a safety copy.** `backup.go:193-202`
- **Failure:** the copy is made only if the session is already open in memory, so not after an app restart. Its error is also ignored.
- **Fix:** if the destination file exists, always open it and back it up. Stop the restore if that fails.

**3. Automatic backup works once per session.** `backup.go:115-116`, `store/backup.go:44-48`
- **Failure:** `auto-<id>.sqlite` already exists after the first result, so every later backup fails silently. The UI promises a copy after every result.
- **Fix:** back up to a unique temporary name in the same folder, then `os.Rename` it over the auto file. Show "Last automatic copy: {time}" or the failure.
- **Test:** confirm two results and check that the copy contains both.

**4. Voiding a result during another bout locks the session.** `internal/session/court.go:443-467`, `internal/core/match_fold.go:331-349`, `internal/session/session.go:769-771`
- **Failure:** void leaves the old bout `Started`. With another bout running, the court now has two active bouts. The void is saved, then every page load and the TV fail with "multiple bouts underway".
- **Fix:** on void, clear `Started`, `Called`, `StartEvent` and `StartHLC`, and return the bout to the waiting list. Also make `view()` show a warning instead of failing.

**5. Changing a strike after a swap can move the point to the other person.** `court.go:574-577`
- **Failure:** swap with "keep on colour", then change Men to Kote. The code uses the original event's competitor, so Red's point goes to White.
- **Fix:** save `mk.CompetitorID` in the loop at line 561 and use it in the amendment. `UndoMark` already does this at line 651.
- **Test:** assert the competitor and score, not just the target.

**6. The TV page crashes when updates are delayed.** `web/src/display.jsx:1097,1100`
- **Failure:** `lastOkAt` is never declared; only `lastOkMono` is. The first network hiccup throws an error and blanks the TV. The built `web/assets/display.js` has the same bug.
- **Fix:** add a `lastOkAt` state set to `Date.now()` beside `setLastOkMono`, then rebuild.

### P1: likely to hurt on the day

| # | Where | Failure | Minimal fix |
|---|---|---|---|
| 7 | `internal/session/preparation.go:429,892`; `internal/core/draw.go:420-478` | Opening pairs (the Adults default) uses bracket-seed separation but pairs neighbours. Same-dojo people placed "furthest apart" can meet first. | Separate into `len/2` groups, then lay each group out as an adjacent pair. Put the group of three last. |
| 8 | `preparation.go:775-819` | Match codes can repeat. "Adults Kyu" and "Adults Dan" both give `AD`; non-Latin names all give `M`. Byes can cause a number to be reused. | Keep a division's first prefix, choose an unused one for new divisions, and use highest number + 1. Also code late byes and friendlies. |
| 9 | `preparation.go:1024-1031` | A late entry is saved but the reply is lost. The retry generates new codes and gets a 409. | If the request was already applied, reuse its saved payload. |
| 10 | `court.go:186-200` | Retrying a successful cancel or void says "start this bout first". | Check `hasAppliedRequest` before checking bout state. |
| 11 | `match_fold.go:331-349`; `internal/core/late.go:351,356` | A voided paper result never returns to Up next. | Clear `Rules`, `RulesRecorded` and `Called`. Let the queue include unstarted bouts with no result. |
| 12 | `web/src/Timer.jsx:22-53` | Restarting a cancelled bout keeps its old clock, possibly at TIME or in encho. | Key the stored clock by bout ID plus start event. |
| 13 | `web/src/Preparation.jsx:248-254`; `court.go:502` | Medical clearance sends no name, so it always fails when names are required. | Use the sign-in prompt and send `initials`. |
| 14 | `web/src/app.jsx:858-881,955-973` | A tab reacts to its own broadcast. A slow reload can replace newer state, and the next tap is rejected. | Ignore the tab's own messages and any older revision. |
| 15 | `display.jsx:304-313,1020-1033` | Privacy set from the TV toolbar isn't remembered. Reloading shows the scores again. | Save the computed value; the code currently receives a function. Also save when leaving the test card (line 544). |
| 16 | `web/src/DivisionSettings.jsx:290-309,464-472` | Preview one format, change Format, then confirm: the matches differ from the preview. | Clear the preview on change. Submit the preview's own format, seed and entrants. |
| 17 | `preparation.go:476-481` | Round robin saves "draw allowed" on the division. Redoing it as a knockout keeps that, so a bout can end with nobody advancing. | Put the default on the round-robin stage. Reset it when the format changes. |
| 18 | `internal/core/reporting.go:118-123`; `preparation.go:536-544` | Bouts in a round sort by hashed ID, so J-3 may run before J-1. | Sort by code number before ID, and number bouts in running order. |
| 19 | `app.jsx:1180,1420` | Opening paper entry for another bout hides the running bout and its clock. | Show the mini-bar when `view !== 'Court' \|\| paper`. |

### P2: smaller problems

- **Private export by default**, `cmd/shinpanda/session_http.go:241-246`: leaving out `audience` returns the full private record. Default to public and require `audience=archive`.
- **Stray apostrophes in Excel**, `internal/export/export.go:566`: names starting with `=`, `+`, `-` or `@` get a visible `'`. Inline strings don't run as formulas, so write the raw value. Update `export_test.go:141`, which currently requires the apostrophe.
- **Old summary after restore**, `session.go:548`: an older revision isn't saved over a newer one. Delete the summary row during restore.
- **Backup double-click**, `backup.go:81`: two backups in one second collide and give a 500. Add milliseconds or a suffix.
- **Slow backup list**, `backup.go:149-155`: it opens and replays every file while holding the lock that scoring needs. Read the files outside the lock.
- **Circle rule on the TV**, `display.jsx:473,561-562`: the next poll overwrites the toolbar choice. Remove that control and use the session setting.
- **Missing stale checks**:
  - Cancel start sends no revision.
  - Encho and Extra mark in the confirm bar omit `previous` (`web/src/Court.jsx:1347-1352,1379-1384`).
- **Contradictory correction**, `Court.jsx`: changing the paper score doesn't change the selected winner. Warn: "The score says {name} won, but you selected {other}. Save anyway?"
- **Void history**, `cmd/shinpanda/court_api.go:222-245`: a void appears as "Corrected result" with no outcome. Label it "Result erased" and list the later re-entry.
- **Fusen marked "Missing score"**, `Court.jsx:1426,1433`: fusen is a set 2–0, so exclude it.
- **Unknown court on the TV**, `cmd/shinpanda/display_api.go:99-110`: a bad `?court=` shows the default court's name with no bouts. Show "Court not found. Check the TV link."
- **Quit guard**, `session_http.go:162-176`: an unfinished bout in an old or practice session blocks quitting. Ignore practice and name the session.
- **Space bar**: it toggles the clock from any tab, including while scrolling Results. Limit it to Court.
- **Running now**: when fewer than two activities remain, the bar hides but its filter stays on. Reset the filter.

## Part 2: Wording and ease of use

### Replacement text

| Where | Replace with |
|---|---|
| Swap button, `Court.jsx:997-1028` | "Swap Red/White" |
| Swap heading | "Swap sides? {white} becomes Red. {red} becomes White." |
| Swap question | "Who should get the points already recorded?" |
| Swap option 1 | "Keep points on the same colour. Choose this if only the names were the wrong way round." |
| Swap option 2 | "Keep points with the same person. {red} keeps their points and is now White." |
| Cancel start button, `Court.jsx:990,1047` | "Started wrong bout" |
| Cancel start confirmation | "Put this bout back in the waiting list? The {n} points recorded so far will be cleared." |
| Cancel start, unscheduled bout | "Remove this bout? It won't be counted." |
| Void button, `Court.jsx:734-762` | "Erase this result…", then "Erase result" |
| Void confirmation (after P0 4 and P1 11) | "Erase the result of {code}, {red} vs {white}? The bout goes back to the waiting list. Check any later bout that used this winner." |
| Same-dojo count, `DivisionSettings.jsx` | "{n} first-round bouts are between people from the same dojo. Try Re-shuffle." |
| Same-dojo count of zero | "No first-round bouts between people from the same dojo." |
| Same-dojo note, round robin | "Everyone fights everyone, so dojos can't be separated." |
| Confirm & generate matches | "Use these matches" |
| Redo matches | "Start over with {group} matches? The competitor list stays. Throw away any court sheets you already printed." |
| Tie rule label | "If the score is tied when time runs out" |
| Tie rule choices | "Draw (hikiwake)" / "One overtime (encho), then referees decide (hantei)" / "Overtime (encho) until someone scores" |
| Circle setting | "Which points get a circle (◯)?" |
| Circle choices | "Only the first point of the bout (AJKF standard)" / "Each competitor's first point" |
| Injury status | "{name} is injured and can't fight until a medic clears them." |
| Injury button | "Medic has cleared {name}" |
| "an entrant is unavailable", `court.go:88` | "{name} is on injury hold. Record medical clearance in Competitors first." Name the actual reason in other cases. |
| Paper header, `app.jsx:1422-1425` | "Paper result for {code}" |
| Up next fallback, `app.jsx:1498-1501` | "No {division} bouts ready. Showing all divisions." Say it on the TV too. |
| Mini-bar at 0:00 | "TIME!" instead of "Stopped" |
| Winner stays tooltip, `Court.jsx:188` | "Keep {name} on and choose the next opponent" (it always says "on Red" now) |
| "✓ Check against paper", `Court.jsx:1508-1526` | "Mark as matching paper", then "✓ Matches paper" |
| Results filters | "Not checked yet" / "Winner only, no score" / "Needs a look" |
| Export choice | "Who is this for?" "Anyone (safe to share)" / "Organizers only (private)" |
| Restore, `LaptopStatusModal.jsx:200-241` | "Replace "{session}" with the copy from {local time}? Results saved after that time will be removed from this session." |
| Restore buttons | "Replace with this copy" / "Keep current" |
| Backup help | "Copy this file to a USB stick. If this laptop is lost, copies on it are lost too." |
| Consolation feed, `CloseFeed.jsx` | "{loser} can't enter consolation from {source}. Give the opponent a bye?" Button: "Give bye" |
| TV layout | "Big score" / "Big call list" |
| TV themes | "Modern" / "Scoresheet" |
| TV Privacy / Test card / REG | "Hide scores" / "Test screen" / "TIME" |
| TV tooltip with "(D38)", `display.jsx:990` | "Off by default. Turns off again when this window closes." |

### Workflow problems

1. **Promised warnings are missing**, `app.jsx:432-447`. The plan calls for warnings on out-of-order and away bouts, but nothing appears. Add:
   - "An earlier round isn't finished. Start anyway?"
   - "{name} is marked away. Record this result anyway?"
2. **The match preview can fail silently**, `DivisionSettings.jsx:199`. Show "Couldn't build the preview. Try again."
3. **The preview list stops at 10 bouts**, `preparation.go:932`. Add "and {n} more".
4. **Medical clearance is buried** in Competitors → person → editor. Put the button on the competitor's row and in the blocked-bout message.
5. **Paper checking is slow.** It takes two clicks per bout, has no undo, and shows a server error when nobody is signed in. Put one button on each row, add "Undo check", and open the sign-in prompt.
6. **Restore hides important details.** Show the local date and time, label safety copies "Before last restore", and add "Show all" beyond the first eight.
7. **Blank sheets are ambiguous**, `internal/export/sheets.go`:
   - Main and consolation finals both say "Final", so print the stage.
   - Leave out finished bouts, or don't call the sheets blank. Check the `J-1` test at `export_test.go:219` if you do.
   - `#n` fallback codes change with queue order, so give every bout a saved code.
8. **TV on-deck rows have no match code**, `display.jsx:873-879`, though the sheets say codes match the TV.
9. **The desk's TV controls give no feedback.** Show the current mode and confirm each change, for example "TV scores hidden".
10. **Encho can't be undone**, `Court.jsx:855-857`. Add "Undo overtime" for a mistaken tap.

## Tests to add with the fixes

- Swap, change the strike, then check who has the point.
- Void with another bout running, then reload the desk and TV.
- Void a paper result and find it in Up next.
- Cancel, restart, and check for a fresh clock.
- Lose the reply, then retry cancel, void and late entry.
- Opening pairs with same-dojo competitors, including odd numbers.
- Codes for similarly named and non-Latin divisions, including after withdrawals.
- Load the TV, cut the connection, and check that the last scores stay visible.
