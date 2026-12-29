# Glossary

Kendo terms used in the design and code, plus project-specific terms. Code and UI keep kendo terms as-is (romanized Japanese); the UI pairs them with a plain-language explanation for newcomers.

## Kendo: people and places

| Term | Meaning |
| --- | --- |
| Kendo | Japanese fencing with bamboo swords and armour |
| Dojo | A club or training hall; competitors are grouped by dojo (draws separate same-dojo competitors) |
| Taikai | A tournament |
| Shiai | A match or competition |
| Shiaijo | A court (competition area). A large event runs several in parallel |
| Shinpan | Referee. Three per match: the shushin (chief) and two fukushin, each with a red and a white flag |
| Shinpan-cho | Head referee of the tournament |
| Court shunin | The chief referee or supervisor responsible for one court; in this design, the person who approves court-level decisions |
| Bogu | Armour. Beginners often practise and compete without bogu |
| Tare | Waist protector; the nafuda hangs on it |
| Nafuda (zekken) | Name cloth worn on the tare. Outside Japan it shows the romanized family name (and usually dojo); in Japan, kanji |
| Tasuki | Red or white ribbon tied to a competitor's back to mark their side |
| Shinai | Bamboo sword; inspected before competition |
| Dan / kyu | Ranks: kyu are below black belt (counting down), dan are black-belt grades (counting up). Divisions are often banded by rank |

## Kendo: scoring and match rules

| Term | Meaning |
| --- | --- |
| Aka / shiro | Red / white: the two sides of a match. Red and white are also team names in club kohaku-sen |
| Ippon | A valid point, awarded when at least two of three shinpan raise their flag |
| M / K / D / T | Scoresheet marks for the ippon target: Men (head), Kote (wrist/forearm), Do (torso), Tsuki (throat thrust) |
| Hansoku | A foul. Recorded as a triangle (▲). Two hansoku give the opponent one ippon |
| Sanbon shobu | Standard match: first to two ippon wins; if time ends with one ippon scored, that competitor wins |
| Ippon shobu | One-point match: first ippon wins. Used when time is short |
| Encho | Extension (overtime) after a tie: first ippon wins. May be unlimited or capped |
| Hantei | Decision by the shinpan's flags when a tied match is not resolved by points |
| Hikiwake | Draw. Allowed in some pools and team bouts |
| Fusen (fusen-gachi) | Win by default because the opponent did not appear |
| Kiken | Withdrawal, typically injury. Who wins depends on the cause (see DESIGN.md, Special outcomes) |
| Daihyosen | Representative bout: one member from each team fights to decide a tied team match |
| Kantosho | Fighting-spirit award |

## Kendo: formats

| Term | Meaning |
| --- | --- |
| Pool / round robin | Everyone in a group fights everyone else; ranked by wins, then tiebreaks |
| Elimination ladder / bracket | Single elimination with byes |
| Consolation ladder | A second bracket for competitors who lost their first match actually fought |
| Team positions | Senpo, jiho, chuken, fukusho, taisho (first to fifth). Teams of 3 use senpo, chuken, taisho |
| Point match | Team format where each position fights its counterpart once; team result by bouts won, then ippon, then daihyosen. The default |
| Kachinuki | Winner-stays-on team format: the winner of a bout fights the other team's next member. Rare but required (UBC Taikai, Gyokuryūki) |
| Kohaku-sen | Red/white team match, common at club practices: the group is split into a red and a white team |
| Shinpan training | Practice refereeing; competitors may be paired at the last second |

## Organizations and events

| Term | Meaning |
| --- | --- |
| FIK | International Kendo Federation; publishes the shiai and shinpan regulations |
| AJKF | All Japan Kendo Federation |
| CKF / BCKF | Canadian Kendo Federation / BC Kendo Federation |
| Steveston | A large BC tournament (~300 competitors, multiple courts); the target for the full system |
| UBC Taikai | A BC tournament that uses kachinuki for some events |
| UVic Kendo | University of Victoria club; its in-house practice tournaments are the first real users (Phase 2) |
| Gyokuryūki | A large Japanese tournament known for kachinuki |

## Project terms

| Term | Meaning |
| --- | --- |
| Event log | Append-only, per-tournament list of signed events; the only source of truth. All views are derived from it |
| HLC | Hybrid logical clock; orders events across devices without trusting wall clocks |
| Version vector | Highest event sequence seen per device; exchanged to sync only missing events |
| Update pack (`.ktpack`) | Signed file of events carried on a USB stick when there is no network |
| Enrollment file (`.shinpanda-enroll`) | Single-trip USB invite created by Head Table so a court, standby, or helper laptop can join offline with its own fresh local signing key |
| SAS code | 6-digit Short Authentication String verified aloud between Head Table and a joining laptop during LAN pairing |
| Main table | The device (and people) that own tournament structure: divisions, draws, court assignments, flags |
| Floor Board | Head Table's oversight view across all courts: live status, estimated finish times, Move Bouts, Fast Paper Check, Awards, and Paired TVs |
| Court station | One laptop per shiaijo; scores the matches it owns |
| Display | A read-only view (`/display`: Court Score, Court Call List, Hall Overview, Brackets & Pools, Results & Awards) |
| Ownership | Exactly one court may write a match's result; transfers increment the match's `OwnerGeneration` and auto-ack when unstarted |
| Review Inbox | Queue on Head Table holding stranded or superseded offline results (e.g. after a forced court takeover) for human review and optional 1-click adoption |
| Radio Rescue Mode | Automatic LoRa congestion fallback that prioritizes confirmed results and court moves over lower-priority background traffic |
| Feed rule | Where a competitor goes next ("winner of match M → slot S"); brackets are derived from these |
| Tie policy | Per division/stage/round rule for a level match: hikiwake allowed?, number of encho, then hantei or hikiwake |
| Flag | An item for a human to review (conflict, out-of-rules result, quarantined event). Informational flags never block play |
| Court authority | Court-level approvals by the court shunin, recorded with their initials |
| Paper check | The main table marks a match as checked against the official paper sheet via short match codes (`A-12`), or records a correction |
| Whiteboard mode | Quick club workflow on one laptop. Start with two names or prepare divisions and draws in advance (D40) |
| Club session | A club day: one roster, activities (round robin, kohaku-sen, bracket, free matches) added as the day goes |
| Club record | Long-lived log of club members, levels, and links to past sessions |
| Quick entry | Whiteboard-fast name entry: type, Enter, next |
| Registration inbox | Imported entries awaiting organizer review before becoming competitors |
| Nafuda name | The short name shown large on displays, matching the competitor's nafuda; stored explicitly |
| Practice mode | Resettable sample tournament for teaching and volunteer rehearsal, visibly labelled as practice |
