# Decision log

Settled decisions with their reasons and rejected alternatives. Read this before proposing a change to any of them; reopen one only with new information, and record the outcome here. `docs/DESIGN.md` holds the full design; this file explains why.

Dates are when the decision was made (all 2026).

## Product and scope

**D1. Offline-first, append-only event log** (Nov 16)
Every device holds the full log; merge is set union on event ID; all views are derived. Reason: venues have unreliable networks, volunteers are non-technical, and nothing may be lost or silently overwritten. Rejected: a central server or cloud database (single point of failure; no internet at many venues).

**D2. First release is a single-laptop club session, not the multi-court system** (Nov 21)
Phase 2 targets a UVic Kendo in-house practice on one laptop with no TV. Reason: real users quickly, smallest useful scope, and the club day is where the maintainer can test. Multi-court sync, TVs, and main-table operations follow (Phases 3–5). Everything is still built on the event log so later phases extend rather than replace it.

**D3. Club days are a sequence of activities, not a pre-planned tournament** (Nov 21)
One roster for the day; activities (round robin on any subset, red/white team match, bracket, free matches) are added as the day goes, each a stage in the same model. Reason: that is how club days actually run (a round robin, then kohaku-sen, then reshuffled teams; rules shortened when time runs out; last-second pairings for shinpan training).

**D4. Quick entry must be whiteboard-fast** (Nov 21)
Type a name, Enter, next; first names only is normal; typed entries skip review. Reason: the current tool is a whiteboard, and nobody has time to enter details. The club desk exposes optional details by selecting a roster entry. A right-click shortcut remains planned.

**D5. Newcomer-friendly UX** (Nov 21)
Users may be new to kendo as well as the software: guided flow, kendo terms with plain-language explanations, defaults pre-chosen, undo everywhere, practice mode with a sample tournament and guided tour in the first release.

**D6. Paper is usually the official record** (Nov 21)
Court volunteers score live on a laptop while paper sheets remain official; runners carry sheets to the main table, which marks matches "checked against paper". Software becoming the official record is the organizer's choice (Phase 7), not an assumption.

## Rules and behaviour

**D7. Organizer decides; the software provides defaults and guidance** (Nov 21)
Tournament rules vary by event, so tiebreak order, tie policy, consolation eligibility, team order mode, team format, and similar are per-division settings with a sensible default and built-in explanation. Never hard-code a rule.

**D8. Record reality, never block** (Nov 21)
Rules guide what the UI offers but never prevent recording what happened (e.g. shinpan give hantei in a semi-final meant to have unlimited encho; a rule changed on the day without telling the software). Out-of-rules outcomes are recorded with a confirmation and an informational flag. Rule changes apply to unstarted matches; recorded results stand.

**D9. Defaults for special outcomes** (Nov 21)
- Consolation: a bye does not count as a first match; a fusen win counts like a bye; kiken and fusen losses don't qualify (kiken losers can be reinstated if a doctor clears them).
- Kiken: cause recorded; self-caused or unclear → injured competitor loses, opponent gets two ippon; opponent's foul → opponent loses.
- Hantei: a win, but adds no ippon to pool tiebreak totals.
- Pool tiebreak default: wins, head-to-head (two tied), ippon scored, ippon conceded, play-off.
- Team order: fixed at registration by default; per stage or per match available.
- Club red/white: point match by default, kachinuki available; uneven teams → someone on the smaller team fights twice.
These follow FIK rules as understood; verify against the current FIK edition.

**D10. Tie policy is per division, overridable per stage and round** (Nov 21)
Pools may go to hantei after regulation or one encho while semi-finals and finals use unlimited encho, within one division. Set the number of periods independently from their duration. For unlimited encho the usual timer preset is 3:00 per period. The timekeeper signals each expiry and starts the next period on the shushin’s resumption.

**D11. Court authority uses initials, not PINs** (Nov 21)
The court shunin or shinpan-cho approves court-level decisions (late undo, out-of-rules outcome, clearing flags) by entering initials. Reason: large events' main tables are too busy; PINs get forgotten. PINs or phone-based approval are later options for formal events. Cross-court corrections always go to the main table.

**D12. Late arrivals are always included** (Nov 21)
The app proposes the fairest placement (expected-late competitors scheduled last; pools append matches; brackets use a bye slot, then a play-in, then consolation/friendly) and the organizer accepts with one click.

**D13. Team builder suggests, the organizer decides** (Nov 21)
Suggestions balance bout-by-bout using rank, today's results, and club history; a live balance indicator; deliberate mismatches allowed without warnings.

## Data model

**D14. International name model** (Nov 21)
Full name as written (required), an explicitly stored nafuda name (shown large on displays), optional family/given parts, reading, romanized form, sort key. Never assume a Western given/family split. Display defaults: kanji in Japan, romanized elsewhere (nafuda convention observed across Canada, US, GB, Switzerland, Netherlands, France). Show the registered dojo abbreviation in parentheses beside full competitor names on scoresheets, ladders and court calls. The event chooses the abbreviation. The dojo ID links competitors to their club across records even when two events print different codes. When nafuda names coincide, a given-name initial and the dojo help distinguish the competitors.

**D15. Kachinuki is required** (Nov 21)
Used locally (UBC Taikai) and in Japan, rarely at club level. Needs its own match flow.

**D16. Club record separate from tournament logs** (Nov 21)
A club keeps a long-lived log of members and levels; each club day is its own tournament log referencing member IDs. Reason: team suggestions and autocomplete improve over time without merging tournaments together.

**D29. Enroll a separate author identity in each log** (Nov 21)
A device receives a distinct device UUID and keypair for each club or tournament log. One laptop can therefore keep its club record and run several tournaments while each database independently restores the author's sequence. This preserves globally unique event IDs and gives each log contiguous version vectors. Club and session history join through domain UUIDs. Enrollment tooling must persist the log's identities and keys alongside its configuration.

**D17. Results reporting formats deferred** (Nov 21)
No known BCKF/CKF requirement. Configurable export templates (column mapping) cover regional formats later.

## Registration

**D18. All sources feed one registration inbox with one review step** (Nov 21; amended Dec 15)
Typed (quick entry, no review), Excel/CSV, Google Forms via download, and a registration website later. An optional MCP server so the organizer's own AI assistant can propose entries from messy emails (AI proposes, never confirms) is deferred to Later/exploratory so Phase 3 stays focused on multi-court sync and Phase 2 focuses on bulletproof Excel/CSV + Google Forms import and results export. No AI or API key is built into the app.

## Networking and security

**D19. Hub-and-spoke sync through the main table** (Nov 21; amended Dec 15)
Court stations connect outbound to the main table. Reason: Windows Firewall blocks inbound connections on Public networks (venue Wi-Fi), and a non-admin answering the firewall prompt creates permanent block rules. Only the hub needs an admin to allow inbound once—or, strongly recommended as the standard multi-court kit, a dedicated travel router configured as a Private network so volunteer laptops never wrestle with Public-network firewall rules. Fallbacks: mDNS discovery → connect by 6-character code → USB packs. Complete the Windows verification checklist early before volunteer laptops enter the picture.

**D20. Wire format and frame authentication** (Nov 21; amended Dec 15)
Phase 3 LAN and USB sync carry plain gzipped JSON of existing Ed25519-signed event envelopes (a full 300-competitor event compresses to ~100–300 KB). Compact binary wire encodings (CBOR/varint, 16-bit UUID tables, delta HLCs) and per-device truncated MACs are deferred to Later/exploratory until a real slow-radio deployment demands them. Stored and LAN/USB-relayed events always keep full Ed25519 signatures.

**D21. Radio is exploratory** (Nov 21)
No known tournament uses radio links. Goal: a backup link outside the 2.4/5 GHz Wi-Fi bands. Candidates: powerline adapters (likely the cheapest to try first), Wi-Fi HaLow, SX1262 FSK/LoRa. Sub-GHz bands differ by region.

## Technology

**D22. Single portable executable + the existing browser** (Nov 21; amended Dec 15)
One signed executable per OS embeds the web UI, runs a local web server, and opens the laptop's existing browser, with a small status page and Quit button. Reason: laptops are volunteers' own (mostly Windows) and must not need anything installed. Rejected: Tauri and Wails (installers; depend on WebView2 or WebKitGTK; Wails v3 fallback dropped in favor of one HDMI TV per court laptop via a single dragged `/tv` browser tab + in-page Fullscreen button, plus inexpensive browser-at-URL devices like Raspberry Pi / mini PC for hall and extra TVs). Electron rejected (size, no portability gain); hosted PWA rejected (cannot run a LAN server, mDNS, or USB import).

**D23. Go, not Rust or Zig** (Nov 21)
History: Rust was chosen first (Tauri windows, Android reuse, `no_std` radio codec, exhaustive enums), then reconsidered once D22 removed Tauri. Go chosen because AI agents produce working Go fastest (simple language, fast build-test loop), the maintainer reads and debugs Go fluently at venues, and `CGO_ENABLED=0` with `modernc.org/sqlite` cross-compiles to all OSes from one machine. Accepted costs: exhaustiveness via the `exhaustive` linter instead of the compiler; more antivirus false positives (mitigated by signing); radio firmware cannot share the codec. Zig rejected: pre-1.0 churn, thin ecosystem, manual memory management.

**D24. Windows first for volunteer events; macOS and Linux for the first tests** (Nov 21)
Volunteers mostly bring Windows laptops. Phase 2 targets the maintainer's macOS laptop and Framework laptop running Pop!_OS for its first tests. The status handoff tracks which hardware runs have taken place.

**D25. Signing locally** (Nov 21; amended Dec 15)
Windows releases signed with AppLocation's code-signing certificate on a hardware token (publisher shows as AppLocation; approved by its owners), using jsign from macOS or signtool on Windows. macOS signed and notarized locally. CI produces unsigned artifacts. Signing is required even for USB copies (Smart App Control blocks unsigned files without reputation). Complete the Windows verification checklist (SmartScreen, Smart App Control, Defender, Public vs Private travel-router firewall behavior) early before volunteer laptops enter the picture.

**D26. Apache-2.0, open source** (Nov 21)
Reason: widest adoption by clubs and federations (no AGPL policy friction), explicit patent grant, project name not licensed. Copied code must be Apache-compatible; reusing ideas is unrestricted.

**D27. Phase 2 results export: Excel, CSV, and PDF via the browser** (Nov 21; amended Dec 15)
UVic tests need results files. Excel (`.xlsx`) via a zero-dependency pure-Go OOXML writer in `internal/export` (`archive/zip` + `encoding/xml`, keeping `CGO_ENABLED=0` with no external spreadsheet library bloat): one sheet per activity plus Day Summary, All Bouts, and Roster, with formula-injection neutralization. UTF-8 BOM CSV alongside for anything that only reads CSV. PDF via a CSP-safe print stylesheet (`/api/sessions/{id}/print`) and the browser's "Print / Save as PDF". A native Go PDF library can be added later if PDFs are needed without a browser (e.g. automatic exports).

**D28. Project name: Shinpanda** (Nov 21)
*Shinpan* (referee) + panda, with a mascot: a panda shinpan holding red and white flags. Reason: memorable, spelled correctly when heard aloud, friendly for youth and newcomers, and calm in tone. Rejected: Taikai (generic word for tournament, unsearchable), Shinpanic ("panic" is the wrong message), Tie-K-Eye (heard aloud it gets typed as "taikai"; awkward as a repo or binary name), Seme-phore (*seme* is misread in English, collides with the Semaphore CI product, and has a fandom slang meaning), Ippon/Zanshin (crowded with existing martial-arts brands). Conflict check: no kendo or software product named Shinpanda found; shinpanda.com, .org, and .ca were unregistered on Nov 21; the GitHub username `shinpanda` is taken by an unrelated personal account, so the repository is `github.com/kevin-buckham/shinpanda`. A formal trademark search has not been done. Tagline candidates: "Keep an eye on every court", "Once ippon a time" (practice mode).

**D30. Keep human attribution separate from device authority** (Nov 21; amended Dec 15)
Volunteer attribution is organizer-configurable per session (`none`, `corrections`, or `all` in `TournamentSettings.AttributionPolicy`), defaulting to `none` for Quick bouts / simplified club practice and `all` for formal taikai. When signed in via the persistent top-bar switcher, logs store the volunteer's full name (e.g., `"Kevin Buckham"`) in both `Event.Operator` and `Attribution.Actor.DisplayName`, while compact initials (`KB`) appear in tight court UI pills. An organizer can use paper as the official record and reconcile the display after a bout, preserving the observed and corrected marks. This supports supervised junior scorekeepers and future account-based approvals while keeping today's club operation offline and low-friction.

**D31. Bind history to the court's recorded context** (Nov 21)
New bout entries capture the pairing and effective rules that the court saw. A scheduled bracket slot or team lineup position may change after a correction. A recorded bout retains its participants and the organizer sees a flag if the feed now differs.

**D32. Recover with public trust and a fresh writer** (Nov 21; amended Dec 15)
Commit each local command and its signed retry reference atomically. Backups preserve public verification data and drop permission to resume a writer sequence. Signed changes of main-table or court authority allow a fresh writer to continue. This avoids divergent histories when the backup predates a surviving peer's copy. For venue emergencies, pre-enroll one designated standby main laptop at setup so promoting it to main is a one-click action with its already-enrolled key; detached private recovery-key authorization remains an optional offline fallback rather than the primary volunteer path.

**D33. Record the organizer’s decisions at bracket and team boundaries** (Nov 21)
A late placement names the proposed slot or pool so replay can verify it is still available. A first-loss feed stays open for a possible correction or clearance until the organizer explicitly closes it as a bye against a specific result. A projected team forfeit can change with medical clearance. The court can confirm terminal forfeits, preserving the awarded result and allowing a later paper correction. A final kachinuki draw that exhausts both lineups requests a representative decision.

**D34. Keep a court’s queue and a bout’s scorecard separately identifiable** (Nov 21)
A court tracks what is on the floor and what it can call next. A bout keeps its identity, feeder relationships, scorecard and result as its assignment changes. This lets a spare court take pending quarterfinals while the semifinal and final keep their own destinations. Save the current scorecard and confirmed result locally with each signed update so volunteers can resume scoring or reconcile an earlier bout from paper.

**D35. Trust volunteers to initiate routine court moves** (Nov 21; amended Dec 15)
A volunteer at any table can act on a verbal instruction from the court shunin, head table, a senior sensei or the head organizer. The volunteer records their own attribution and may note who directed the move. A separate formal sign-off is a possible future tournament setting. For unstarted matches while the source court is online, the source court automatically acknowledges (`OwnershipTransferAcked`) and shows a calm non-blocking notice so the scorer is not interrupted mid-bout; manual takeover or confirmation (`OwnershipForced`) is reserved for offline source courts or already-started bouts.

**D36. Rehearse a local score at startup** (Nov 21)

The first check runs automatically on a volunteer's laptop. Measuring small durable saves and reopening a fictional corrected bout in the tournament data folder tests the same storage path the court will use. A background run with a two-second budget keeps the status page available on slow machines. Volunteers can turn the check off for future launches from the page or through a per-user config file. Its readings describe this launch and guide a practice score or a check of available space.

**D37. Put first-loss consolation into the division’s reporting order** (Nov 21)

For divisions using this format, schedule consolation after opening-round bouts and before the second main round. The draw determines each feeder slot. Confirming or correcting an opening result fills that slot in place, so two courts reporting at different times produce the same pairings. Where eligibility depends on a later first bout after a bye, run the necessary feeder before calling that consolation pairing.

**D38. Keep bout timing at the court desk** (Nov 22)

A court may use a separate physical timer. Displaying the remaining time to spectators can also prompt sideline coaching as the clock runs down. The public TV shows the time of day. The timekeeper sees the bout countdown and its pause and expiry signals at the desk.

**D39. Give each bout one row on the court scoresheet** (Nov 22)

Volunteers often reconcile several bouts against the official paper sheet. Keep the names, dojo codes and marks for adjacent bouts visible together. Give the selected bout one set of entry and correction controls. Preserve the order of awarded points and reserve the centre × for a confirmed draw so a live 1–1 reads correctly. Court TVs use the same marks and ordering. The presenter can reverse both sides to match the hall, and the event chooses its first-point circling convention.

**D40. Plan club practice in Whiteboard mode** (Nov 23)

“Whiteboard” describes how quickly a volunteer can start. A practice can begin with two names or with groups prepared the night before. Compare one-court time estimates before choosing a format. Keep first-loss consolation as a separate award. For a title path after an opening loss, offer double elimination or a pool stage with sufficient qualifying places. The practice draft keeps signed-off scorecards accessible when the roster changes. The embedded club desk implements the prepared-session and immediate-scoring paths with stable entrant and bout IDs in the signed SQLite log. The HTML draft remains a separate browser-local example.

The embedded club desk opens on Divisions before play. Organizers can choose the group they are preparing and open its competitor entry form directly. Juniors and Adults are available from the start. The Add one and Add a list tabs distinguish the two ways to enter names. Input order applies to the current list. Session-wide name order and scorecard notation are independent display choices. Confirmed parts allow the same competitor to appear in either order while preserving the entered full name. Competitors, Divisions and Session settings each have a direct entry point. Immediate scoring stays one click away from registration. Saving a late arrival and placing them into an existing draw are separate decisions.

**D41. Use one embedded club desk for live scoring and official sheets** (Nov 23)

The single-laptop app uses React with locally bundled assets, a loopback Go server and per-session SQLite logs. One entrant and bout identity follows a pairing from Competitors and Divisions through Court, Reporting order, Draw and Results. An unreported score stays unknown. A confirmed winner can advance immediately while an ippon-dependent tiebreak waits for the paper sheet. Correcting the official sheet preserves the original decision, marks and attribution. In fixed-order team training the table records the individual bouts.

Marking someone unavailable affects court calls immediately. Revising a withdrawn competitor’s future assignments is a separate organizer decision. For the club preset, an accepted withdrawal closes unfought elimination slots as byes and removes outstanding pool pairings. The revised pool standings exclude that entrant while the individual scorecards remain in the record.

**D42. One canonical event model across club sessions and full tournaments** (Dec 15)

Retire the parallel `Practice*` event types (`PracticeSettingsChanged`, `PracticeDivisionChanged`, `PracticeRosterChanged`, `PracticeActivityPrepared`, `PracticeAbsenceApplied`, `PracticePoolRanked`, `PracticeTimingChanged`) and emit canonical tournament events (`TournamentCreated`, `TournamentSettingsChanged`, `CourtDefined`, `CourtRenamed`, `DojoDefined`, `DivisionDefined`, `DivisionRulesChanged`, `StageDefined`, `PoolDefined`, `MatchDefined`, `ScheduledMatchDefined`, `CompetitorRegistered`, `CompetitorEdited`, `WithdrawalRevised`, `PoolPlayoffRecorded`) everywhere. Competitor edits participate in standard LWW `fieldHistory` tracking; UI optimistic-lock checks, error copy, and club division presets live outside `internal/core`. Local writer `DeviceID`s are distinct from tournament IDs, and ordering uses canonical HLC order rather than raw per-device sequence numbers so backup recovery and multi-court sync work without a separate migration.

**D43. Practical venue ergonomics for enrollment, USB sync, paper checks, and displays** (Dec 15)

Avoid fragile gym-floor choreography in Phases 3–5: enroll devices via a 6-character LAN pairing code or a single `.shinpanda-enroll` USB file (not laptop-lid webcam QR scanning); scan removable drives on demand via a "Sync with USB" button with a file-picker fallback (not continuous OS mount watching); verify paper scoresheets via short human-readable match codes (`A-12`) or division grid click (not per-match webcam QR scanning); and drive one HDMI TV per court laptop via a dragged `/display` browser tab + in-page Fullscreen button (with inexpensive browser-at-URL boxes for extra/hall TVs) rather than multi-TV `--app` browser-window positioning or Wails v3. Keep the scorer desk UI distinct from external displays, and support selectable TV display formats (FIK/AJKF standard vs improved spectator-friendly layout).

**D44. Default-deny station enrollment, replay-derived authority cutoffs, and persistent fork isolation** (Dec 25)

Every station (`main`, `standby`, `helper`, `court`, `spare`, `display`) joins under explicit enrollment—either via commit-then-reveal 6-digit SAS verification over mutual-TLS 1.3 LAN or a single-trip `.shinpanda-enroll` USB file carrying zero portable private keys (the joining laptop generates a fresh local Ed25519 keypair and signs a claim). Replay derives exact temporal authority cutoffs (`discoverAuthorityCutoffs`) and binds match and clearance actions to the court's `AssignmentEvent` to prevent `A→B→A` ABA replay issues. Unenrolled or post-revocation events quarantine cleanly without polluting `events` or `MaxHLC`; conflicting same-sequence histories from a device are isolated persistently in `forked_devices` (`Schema V5/V6`).

**D45. Per-match ownership generations, generation-scoped force cutoffs, and canonical Review Inbox adoption** (Dec 25–27)

Protocol v3 (`ReducerVersion = 3`, backward-compatible with v1/v2 logs) adds a per-match `OwnerGeneration` incremented on acknowledged transfers (`OwnershipTransferAcked`) and forced moves (`OwnershipForced`), independent of court-device reassignments. Unstarted moves auto-ack transactionally inside the source court's write lock with a calm non-blocking notice; forced moves preserve in-progress live scorecards (`InterruptedTakeover`) and install monotonic generation-scoped cutoffs so late offline results from superseded generations route to `ReviewInbox` instead of corrupting canonical state. One-click adoption uses pure canonical reconstruction (`core.ReconstructStrandedResult`) checked atomically inside `Store.WriteBatchChecked`.

**D46. Multi-layout `/display` TVs with opt-in ECDSA TLS 1.3 pairing, hidden clock, and 720p auto-pagination** (Dec 25–27)

Serve all external displays (Court Score-first/Call-first, Hall Overview, Brackets & Pools, Results & Awards, Announcement banner) from `/display` backed by minimized court/layout-scoped public projections stripping volunteer attribution, `kikenCause`, flags, and off-court data. Remote/lobby TVs connect to an opt-in TLS 1.3 Display LAN Server using ECDSA P-256 certificates (compatible with Chrome, Safari, Edge, and Smart TV browsers), 4-digit single-use rendezvous codes exchanged for 256-bit Bearer tokens, and server-side Privacy stripping. Extend D38 so the bout countdown is off on TVs by default and locked off in formal taikai mode; auto-paginate large pools and brackets cleanly at `1280×720` with zero overflow.

**D47. Real 915 MHz Waveshare SX1262 (`Ver1.2`) LoRa sync as an optional encrypted star transport** (Dec 28–29)

Support off-the-shelf Waveshare `USB-TO-LoRa-HF` (WCH CH343 `VID 0x1A86 / PID 0x55D3`, firmware `Ver1.2`) USB dongles using pure-Go (`CGO_ENABLED=0`) raw `115200 8N1` serial drivers and fail-closed CH343-only port discovery across macOS, Linux, and Windows (`SERIALCOMM` ∩ `Enum\USB\VID_1A86&PID_55D3*`). Program the dongle explicitly into the Canadian 902–928 MHz ISM band (Ch 53–77, default Ch 65 = 915 MHz, `BW=500 kHz`, `LBT=1`, `10 dBm` indoor default, `1500 ms` post-`AT+EXIT` settle) to override its factory EU 868 MHz default. Run a hub-and-spoke star topology with ephemeral X25519 + Ed25519 + HKDF-SHA256 + AES-256-GCM encryption, COBS + CRC16 + SHA-256 durable ACKs, priority-ordered gzipped delta batches, 64-bit prefix-digest fork detection, and Radio Rescue Mode—seeding new courts via `.shinpanda-enroll` USB first rather than transferring full initial rosters over low-bandwidth RF.
