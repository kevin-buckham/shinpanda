# Shinpanda: Kendo Tournament System — Design Doc

Nov 16, 2026 · @Kevin Buckham

## Overview and principles

An offline-first kendo tournament system: every court runs its own copy, results merge over the local network when it exists and by USB when it doesn't, and TVs show live court status. Target: a 300-competitor, multi-court event like Steveston, run by non-technical volunteers.

This document describes the intended tournament system. The current executable runs a one-court club session. For shipped features and remaining release gates, see the [roadmap](ROADMAP.md) and [status handoff](STATUS.md).

Design principles:

- **Fails like paper.** No single machine or network failure stops a court. Any court can drop to Whiteboard mode, a fully independent "almost paper" sheet: type names, record results, keep going. The same mode runs a small event on one laptop with no setup at all.
- **Just works.** One signed executable per OS with nothing to install, no IP addresses, no accounts, no config files. Devices find each other automatically.
- **Easy for newcomers.** Users may be new to kendo as well as to the software: a guided step-by-step flow, plain-language explanations alongside kendo terms ("Men (head strike)"), sensible defaults pre-chosen, undo everywhere, and no internal jargon in the simple flow.
- **Nothing is overwritten.** All changes are appended events. Corrections supersede; history is always recoverable and auditable.
- **Courts own their matches.** Only the owning court writes a match result, which removes most conflicts by construction.
- **Spreadsheet in, spreadsheet out.** Import registrations from the organizers' existing spreadsheet; export results back to one. Organizers keep their familiar artifact.
- **Record reality, never block.** Rules guide what the UI offers; they never prevent recording what actually happened on the court. An outcome outside the configured rules is recorded with a confirmation and surfaced to the main table, and play continues.
- **Humans resolve ambiguity.** When something can't be merged safely (a wrong-competitor correction after the bracket advanced, a conflicting edit), the main table sees a flag and decides. The system never silently guesses.

## Roles and deployment

Every machine runs the same app in one of three roles: main table, court station, or display. The network is optional; USB packs (dashed) carry the same events when it is down.

&#91;embedded content: deployment · main table, 3 courts, displays, LAN and USB paths\]

- **Main table:** creates the tournament, imports registrations, runs draws, assigns divisions to courts, resolves flags. Usually the registration desk laptop.
- **Court station:** one laptop per shiaijo. Holds the full log, scores the matches it owns, drives its court TVs over HDMI.
- **Court shunin / shinpan-cho:** a person, not a device. Approves court-level decisions at their court station (see Court authority), so the main table isn't a bottleneck at large events.
- **Display:** read-only. A kiosk window on a court laptop's extra output, a streaming stick, a Raspberry Pi, or any browser.
- **Standby main:** one designated standby laptop pre-enrolled ahead of time (`BackupMainDesignated`) so it can be promoted to main with one click if the primary main table dies (D32). Every station holds the full log.

### Hardware reality

- **Laptops:** mostly volunteers' own, mostly Windows (organizers request it). Windows is the primary target for volunteer-run events, then macOS, then Linux. The first club-session tests (Phase 2) run on the developer's own laptop (macOS or Pop!_OS Linux), so Phase 2 must work on both; Windows packaging and signing are required before volunteer laptops are used (Phase 3).
- **Install:** nothing. One signed portable executable per OS, run from a download or USB stick, opening the browser already on the laptop. Signing is required even for USB copies: unsigned builds trigger SmartScreen warnings, and Windows 11 Smart App Control blocks unsigned files without reputation.
- **Signing:** Windows releases are signed locally with AppLocation's code-signing certificate (hardware token; publisher shows as AppLocation, approved by its owners). macOS releases are signed and notarized locally. CI produces unsigned artifacts that are signed before release.
- **Cleanup:** a "remove this tournament from this laptop" button at end of day, since personal laptops leave with youth names on them.
- **TVs:** rented from the venue, usually one per court, sometimes two. HDMI from the court laptop is the baseline; a second TV on the same court uses a cheap HDMI splitter (same view). The kit includes long HDMI cables.
- **Network:** venue Wi-Fi is common but unreliable and often isolates clients; a travel router in the kit is the recommended setup.
- **Power:** mains at each court table.

## Data model

The signed, append-only event log is the source of truth for each tournament. Devices exchange entries and build local views from them. The durable writer saves each bout’s current scorecard and confirmed result in SQLite alongside its signed history. An ordinary scoring write applies the entry once and commits the entry, retry receipt and updated bout together. The same scoring rules can rebuild the local view during recovery or verification. SQLite stores a revision for events and public trust. Imports, enrollment changes and older database versions can require one verified rebuild. A reader with current rows reads its bout directly. A scoring-logic or saved-format migration must invalidate affected rows even when the log has no new events.

### Event envelope

| Field | Purpose |
| --- | --- |
| `event_id` | (device\_id, seq) — globally unique, monotonic per device |
| `hlc` | Hybrid logical clock: ordering across devices despite clock drift |
| `wall_time` | Device wall clock, for display and audit only |
| `device_id` | Enrolled device that authored the event |
| `operator` | Operator initials. A newly authored score or result correction requires initials. |
| `attribution` | Optional actor and approval references, signed by the device. |
| `request` | Durable action ID and digest, used to recognize retries across recovery and import. |
| `type` | Event type (see below) |
| `payload` | Type-specific body |
| `supersedes` | Optional event\_id this event corrects |
| `sig` | Ed25519 signature by the authoring device |

Merge = set union on `event_id`. Re-receiving an event is a no-op, so network sync and USB import share one code path.

Event signing retains the v1 bytes for legacy entries. Entries with a retry receipt or additional attribution use the v2 signature prefix. All devices exchanging these entries need a reader that supports v2 verification.

### Club record

A club keeps a long-lived record (its own append-only log) of members, quick levels, and links to past sessions. Each club day or tournament is a separate tournament log that references club member IDs, so history and team-balancing data carry across days without merging tournaments together. A tournament without a club (e.g. a large open event) works exactly as before.

Each tournament or club log has its own enrolled device identities and signing keys, including its main table. A laptop opening another log gets a fresh identity there. Its sequence therefore starts at one, stays contiguous for sync, and its event IDs remain unique across logs. Session links use the tournament UUID and competitor records refer back to a member UUID in the named club. The caller supplies the trusted main-table identity when replaying either log.

### Identity

- All entities have stable UUIDs: competitor, dojo, division, pool, bracket, match, team, court, device.
- Matches reference competitor IDs, never names. A name fix is one event and propagates everywhere.
- Optional external IDs for import matching and reporting, each tagged with its scheme (e.g. national federation, regional federation, registration row); a competitor may have several.
- Names do not assume a Western given/family structure. A competitor has:
  - **Full name** as written, in any script (required).
  - **Nafuda name:** the short name shown large on displays, matching what is on their nafuda. Stored explicitly, never derived at display time.
  - Optional parts: family name(s), given name(s), romanized form, reading (e.g. furigana), sort key.
- This covers names without a family name (mononyms, Icelandic patronymics), family-first order (Japanese, Chinese, Korean, Hungarian), two surnames (Spanish and Portuguese naming, where the nafuda may show one or both), and particles (Dutch "van der", sorted under the main surname in the Netherlands).
- Import maps whatever name columns the spreadsheet has and proposes a nafuda name (family name column if present, otherwise the last word), shown in a bulk-review list the organizer can correct before the draw.
- Text is preserved exactly (diacritics, any script); upper-casing for display is locale-aware (e.g. Turkish dotted İ). Displays bundle fonts covering Latin, CJK, and Hangul, since the venue may have no internet.
- Which form displays show is a per-tournament setting with regional defaults: Japan shows names as written (kanji); elsewhere shows romanized names, even for competitors whose nafuda carries kanji. Outside Japan the nafuda shows the romanized family name, a convention seen across Canada, the US, GB, Switzerland, the Netherlands, and France.
- Court TVs show the nafuda name prominently and the full competitor name with the registered dojo abbreviation in parentheses. Use the same name-and-dojo format for court calls, scoresheets, reporting order and bracket slots, including when a winner advances. Use the club abbreviation supplied for this tournament. Organizers can enter additional codes and preserve the spelling on the printed draw. Renbu appears as RNB or RBU, and the University of Victoria as UVIC or VIC. Vancouver’s 2019 booklet uses RBU and UVIC. Competitors reference the dojo ID; each tournament keeps its own display code so its ladder, TVs and exports match its printed sheet. During import, an unfamiliar or ambiguous abbreviation is a mapping for the organizer to confirm. If no abbreviation is registered, show the name alone. Team events display the team separately from the competitor’s dojo. [54th Vancouver tournament booklet, participating clubs and dojos](https://www.vancouverkendoclub.com/tournament)
- **Disambiguation:** when two competitors with the same nafuda name appear on the same screen (siblings, common surnames in one pool), the display adds a given-name initial ("TANAKA K." / "TANAKA H."), or the dojo if that still doesn't separate them. Only when needed, so normal displays stay clean.

### People and approvals

The enrolled device signs each entry. An operator can enter initials offline. Optional attribution records the person who entered the change with a local user ID, a display name, or an external account issuer and subject. An entry can also carry approvals from other people, each with an approval method and a reference to its evidence. These fields describe the claims in the signed event. Account verification and approval policies belong to a future authentication layer. That layer must bind its approval receipt to the particular edit before displaying it as verified. Keep biometric samples, passwords and reusable login tokens outside tournament records.

### Ordering and conflicts

- Total order = (hlc, device\_id). Wall time is never used for ordering.
- Competitor and team fields: last-writer-wins per field by hlc. If two devices edit the same field within a short window with different values, raise a conflict flag at the main table.
- Match results: only the owning court may write. Results from a non-owner are kept but flagged, never applied silently.
- Structural changes (draws, brackets, court assignments): main table only.

### Match ownership

Every match has exactly one owning court at a time. Ownership defaults from the division's court assignment and can be overridden per pool, bracket half, or single match. Transfers are a two-step handoff (see Main table operations), so an offline court can't run a match that has moved away.

### Core event types

- Setup: `TournamentCreated`, `TournamentSettingsChanged`, `CourtDefined`, `CourtRenamed`, `DivisionDefined`, `CompetitorRegistered`, `TeamDefined`, `DeviceEnrolled`
- Draws: `PoolsDrawn`, `BracketGenerated`, `SeedingOverride`, `FeedRuleDefined`, `PoolPlayoffRecorded`
- Assignment: `OwnershipTransferRequested`, `OwnershipTransferAcked`, `OwnershipForced`
- Match: `MatchCalled`, `MatchStarted`, `PointAwarded`, `HansokuGiven`, `EnchoStarted`, `HanteiDecided`, `MatchEnded`, `Fusen`, `Kiken`
- Changes: `CompetitorEdited`, `CompetitorWithdrawn`, `WithdrawalRevised`, `Substitution`, `ParticipantCorrected`, `ResultVoided`
- Ops: `CheckIn`, `NoShowCalled`, `Note`

### Phase 1b replay and payloads

`FoldClub` and `FoldTournament` each read the accepted events in one log, in hybrid clock, device and sequence order. A projection returns its state plus diagnostics that identify the originating event. Unknown types survive import and replay. A court's authority comes from the main table's assignment of a device to a court. A match inherits its court from the pool, then the division, unless it has an explicit court.

| Event | Payload in `internal/core` |
| --- | --- |
| ClubCreated, ClubMemberDefined, ClubSessionLinked | Club, ClubMember, ClubSession |
| TournamentCreated, DojoDefined, CourtDefined | Tournament, Dojo, Court |
| CompetitorRegistered, CompetitorEdited | Competitor, CompetitorPatch |
| CompetitorWithdrawn, CheckIn | CompetitorRef |
| TeamDefined, TeamEdited | Team, TeamPatch |
| DivisionDefined, StageDefined, PoolDefined, MatchDefined | Division, Stage, Pool, MatchDefinition |
| DivisionRulesChanged, StageRulesChanged | DivisionRuleChange, StageRuleChange |
| MatchCalled, MatchStarted, EnchoStarted, ResultVoided | MatchRef |
| PointAwarded, HansokuGiven | ScoreAction |
| MatchEnded, HanteiDecided, Fusen, Kiken | ResultPayload |

The Go payload types specify their JSON field names. Domain references use lowercase hyphenated UUIDs. Club members have a stable member ID across sessions, while each session has its own competitor roster. A stage may contain several independently identified pools. Each pool has its own roster and standings.

The durable writer includes the effective bout rules and the court's actual pairing in new start, scoring and final-entry payloads. A late-arriving rule change leaves those signed values intact during replay. Older events lacking a snapshot use the legacy inference rules. The confirmation carries the court's decision and can include the complete score from paper. A correction refers to the active result through the envelope's `Supersedes` field. Voiding it restores the live tally and removes the result from standings. The original event remains available for audit.

Scheduled elimination or team matches can contain direct entrants, byes, winner/loser feeds or one-based team lineup positions. Lineups can repeat a roster member or leave a position vacant. Pending slots follow corrected upstream results. Once the court records the actual bout, a mismatch becomes a diagnostic for the organizer.

The default individual bout lasts three minutes, with a two-ippon target and unlimited encho. Organizers can set division rules and override them per stage or round. Pool ranking uses two points for a win and one for an eligible draw by default. It applies the configured criteria to each group still tied. A completed pool can return joint ranks requiring a play-off. A competitor ID supplies a repeatable display order within a joint rank.

## Sync and update packs

Two transports, one merge: devices exchange events over the LAN when it works and via signed USB update packs when it doesn't. Both feed the same idempotent import.

### Device enrollment

- The main machine creates the tournament and a tournament keypair.
- Each court laptop or display device is enrolled once, before the event: enter a **6-character LAN pairing code** (unambiguous Crockford Base32 alphabet, short TTL, attempt rate limit, with main-table address shown alongside when mDNS is blocked and one-click main-table approval with fingerprint confirmation) or plug in a USB stick containing a single `.shinpanda-enroll` file from the main machine (avoiding awkward laptop-lid webcam QR scanning in a gym). The main machine signs the device's public key and assigns its role (court N, display, standby main).
- Enrollment can also be done at the venue in under a minute. No passwords to remember.
- Events and packs from unenrolled devices are quarantined for main-table approval, not rejected outright.

### Network sync

- Discovery via mDNS/DNS-SD (Bonjour), service type e.g. `_kendo-tm._tcp`, advertising tournament ID and device role.
- Connection fallbacks, in order: automatic mDNS discovery; connect by a short code shown on the main table (venue Wi-Fi often blocks mDNS even when TCP works); USB packs.
- Windows Firewall blocks inbound connections on "Public" networks, which venue Wi-Fi usually is. Court stations therefore connect outbound to the main table (and standby main); only hub laptops accept inbound connections, and the pre-event self-test checks the firewall prompt was accepted. If a non-admin user answers the firewall prompt on a Public network, Windows creates permanent block rules whichever button they click—so a hub laptop on Windows requires an admin to click Allow once, **or** the multi-court kit uses a dedicated travel router configured as a Private network (strongly recommended as the standard multi-court kit). Single-laptop mode binds 127.0.0.1 only and never triggers the prompt.
- Peers exchange version vectors (highest seq seen per device) and send only missing events. Courts sync through the main table (hub and spoke), with court-to-court mesh where the network allows it; under 20 devices either works.
- Transport & wire format: plain **gzipped JSON** of existing signed event envelopes over WebSocket + TLS (with the tournament keypair as trust root; no internet or certificate authority needed). A full 300-competitor event compresses to ~100–300 KB.
- Works on any LAN: a dedicated travel router (recommended standard kit), venue Wi-Fi, a phone hotspot, or a cheap switch with cables.
- Display devices subscribe to derived views over the same connection; they never write events.

### USB update packs

- One file, e.g. `court-3_2026-11-21_1432.ktpack`: a manifest (tournament ID, device ID, seq range, HLC range, wall time, event count) plus gzipped JSON signed events, signed.
- Export: one button on any device. By default it exports everything that device knows, not just its own events, so a stick carried around the hall becomes a full gossip carrier. Flush file + directory metadata before showing an explicit **"Saved — safe to unplug"** confirmation so FAT32/exFAT sticks aren't pulled early.
- Import: plug in the stick and click **Sync with USB** (which scans removable drives on demand, with a standard file-picker fallback—avoiding continuous OS mount watching, macOS Removable Volumes permission popups, and Windows safe-eject locks). Shows a one-line summary ("Court 3: 14 new results"). Import is idempotent, so importing twice or out of order is harmless.
- Main-table-originated packs (draws, player lists, court moves) flow the other way the same way.
- Signature check fails or tournament ID mismatch: refuse with a plain-language reason.

### Durable entry and recovery

Use `Store.Write` for local operator actions. Supply the same request ID when retrying the same command. The immediate SQLite transaction signs the event with the next sequence and records the event and receipt together. Only acknowledge or display a successful save after commit. Imports retain signed events including their request receipts. Retrying an imported, applied action returns the first applied event. A stale correction still needs an operator decision, including when it refers to a duplicate event from another writer.

The initial main-table device stays the bootstrap identity for replay. `BackupMainDesignated` records a pre-enrolled standby main laptop at setup, `MainChanged` advances authority, and `CourtDeviceChanged` rebinds a court. Earlier events retain their earlier authority. A published recovery snapshot includes public verification keys, bootstrap identity and retry history, with local writing disabled. Activate a fresh log-scoped writer on the spare. For venue emergencies, pre-enroll one designated **standby main laptop** at setup so promoting it to main is a one-click action using its already-enrolled key (showing last-sync age per court before confirming, prompting a quick USB sweep if stale, and displaying a clear "Main moved to Standby" lock banner if the original main later reconnects); detached recovery-key authorization remains supported as an optional offline emergency mechanism rather than the primary volunteer workflow. Use the backup API for portable copies. A raw filesystem clone of a live writer also clones its local writer configuration.

### Device replacement

If a court laptop dies, any spare laptop can take over: enroll it as a replacement for court N, import the latest pack (or sync), and continue. The new device keeps its own device ID; ownership of court N's matches transfers to it.

### Low-bandwidth links and 915 MHz LoRa (implemented in Phase 3)

Phase 3 LAN and USB sync use plain gzipped JSON of existing signed envelopes (see Network sync and USB update packs above). In addition, **real 915 MHz Waveshare `USB-TO-LoRa-HF` (SX1262, WCH CH343, firmware `Ver1.2`) radio sync** is implemented in `internal/lora` and `internal/session/lora_sync.go` (D47):

- **Pure-Go serial (`CGO_ENABLED=0`):** Raw `115200 8N1` serial drivers on macOS, Linux, and Windows with fail-closed CH343 (`VID 0x1A86 / PID 0x55D3`) port discovery so unrelated serial devices are never auto-probed.
- **Regional compliance & safe startup:** Explicitly configures the dongle out of its EU 868 MHz factory default into the Canadian 902–928 MHz ISM band (`Ch 53–77`, default `Ch 65 = 915 MHz`, `BW=500 kHz`, `LBT=1`, `10 dBm` indoor default, verified via `AT+ALLP?` readback and a `1500 ms` post-`AT+EXIT` settle).
- **Encrypted star topology:** Hub-and-spoke link between Head Table and enrolled courts using ephemeral X25519 + Ed25519 + HKDF-SHA256 + AES-256-GCM frames, COBS + CRC16 + SHA-256 durable ACKs, priority-ordered gzipped delta batches, 64-bit prefix-digest fork detection, and Radio Rescue Mode when RF traffic is congested. New court laptops are seeded via `.shinpanda-enroll` USB first so bulk draws do not saturate the radio link.
- **Compact binary wire codecs** (CBOR/varint frames, 16-bit tournament-local UUID tables, delta HLCs, and per-device truncated MACs) remain **deferred to Later / exploratory**, since gzipped signed JSON envelopes already deliver confirmed match results in ~1.8 s RTT over 915 MHz RF (`cmd/lora-bench`). Stored and relayed events always keep their full Ed25519 signatures.

### Radio options and hardware cost

This is exploratory: no one is known to use radio links at kendo tournaments yet. The goal is a backup link outside the crowded 2.4/5 GHz Wi-Fi bands for courts far from the main machine (e.g. 2 courts in another hall), not the primary transport. Candidates: an SX1262 board with custom firmware covering both FSK and LoRa, or Wi-Fi HaLow (sub-GHz, but plain IP so normal sync works unchanged). Prices are approximate CAD from memory and need checking before purchase.

| Tech | Rough rate | Range | Approx. cost per node | Notes |
| --- | --- | --- | --- | --- |
| LoRa (SX1262) | 0.3–22 kbps | km | $20–40 | Best range per dollar; licence-exempt at 915 MHz |
| Sub-GHz FSK (SX1262 or CC1101) | 50–250 kbps | hundreds of m to \~1 km | $10–40 | Same board as LoRa in FSK mode: faster, shorter range |
| ESP-NOW (ESP32, incl. long-range mode) | \~250 kbps–1 Mbps | \~100 m–1 km line of sight | $8–15 | Cheapest, but inside the 2.4 GHz Wi-Fi band, crowded in a full gym |
| Wi-Fi HaLow (802.11ah) | Mbps | \~1 km | $70–140 | Plain IP, so normal sync works unchanged; least custom work |
| XBee / DigiMesh 900 | \~10–200 kbps | km | $70+ | Polished mesh, but costly |

Avoid 433 MHz serial modules (HC-12 and similar): North American licence-exempt rules there only suit short periodic transmissions. Amateur packet radio has licensing and encryption restrictions.

Sub-GHz licence-exempt bands differ by region: roughly 902–928 MHz in North America, 863–870 MHz in Europe, and 920–928 MHz in Japan. Radio hardware and firmware settings must match the event's region.

**Non-wireless alternative: powerline networking.** HomePlug AV2 or G.hn adapters carry Ethernet over the building's mains wiring, and every court table already has a power cord. No new cables, no radio regulation, no custom firmware, plain IP so normal sync works; roughly $50–100 CAD per pair (from memory, check before purchase). Works only when courts share electrical circuits with the main table, so test at the venue. Likely the cheapest backup link to try first.

Estimated kit cost for a SX1262 node (board, 915 MHz antenna, USB cable, small enclosure): roughly $40–60 each.

| Configuration | Nodes | Approx. SX1262 kit | Approx. HaLow kit |
| --- | --- | --- | --- |
| Main + 2 remote courts | 3 + 1 spare | $160–240 | $280–560 |
| Main + 6 courts (every station) | 7 + 1 spare | $320–480 | $560–1,120 |

For comparison, the baseline network kit (travel router plus a 30 m Ethernet run to a remote court) is roughly $80–150. A cable is often the cheaper primary link, with radio as the backup when cabling is impractical or fails.

## Tournament structure

A division is a graph of stages connected by feed rules, which covers pools, elimination, consolation ladders, third place, and split ladders with one model.

### Divisions

- Defined by rank band, gender, age band, and individual or team (e.g. "Women 1–3 dan", "Youth 13–15 mixed", "Men's teams").
- Match rules: match time, ippon count (sanbon or ippon shobu), and a tie policy. Each division sets defaults that individual stages and rounds can override, because tie handling usually differs within one division (e.g. pools go to hantei after regulation time or after one encho, while semi-finals and finals use unlimited encho).
- Tie policy (when time ends level): whether hikiwake is allowed; number of encho periods (0, 1, N, or unlimited) and their length; then hantei or hikiwake once the limit is reached.
- Rule presets per event type, editable, saved as templates for next year.

### Stages

- **Pools (round robin):** standings use a tiebreak order the organizer chooses per division, with built-in guidance. Default: wins (draws scored if the tie policy allows hikiwake), then head-to-head when exactly two are tied, then ippon scored, then ippon conceded, then a play-off match. A hantei win counts as a win but adds no ippon to the tiebreak totals by default (organizer setting).
- **Elimination ladder:** single elimination with byes placed to standard seeding.
- **Consolation ladder:** a separate bracket fed by first-match losers. It awards its own winner. A division that allows a competitor to win the championship after an elimination-bracket loss uses double elimination. In that format an undefeated finalist who loses the grand final plays a deciding bout.
- **Pools then knockout:** choose the pool count and how many advance before play. With two qualifiers per pool, put the winner and runner-up in opposite halves so they can meet again in the final. For example, the 19th World Championships advanced the winner from each individual pool. Its ranking used three points for a win, one for a draw and total ippon to break a tie on points. Organizers settle remaining qualifying ties before the next pairing is called. [FIK event regulations, section 9](https://www.kendo-fik.org/wp-content/uploads/2024/06/e-Revised-19WKC-Program-Regulations-20240524.pdf)
- **Third-place match** or shared third, per division.

### Feed rules

A feed rule says where a competitor goes: "winner of match M → slot S of bracket B" or "loser of match M → slot S" or "pool P rank 2 → slot S". Brackets are generated from rules and derived from results, so corrections propagate correctly.

- **Consolation:** losers of each competitor's first match actually fought feed the consolation bracket. Eligibility is the organizer's decision per division, made at setup with built-in guidance explaining the trade-offs (fairness to bye recipients vs. predictable bracket size and an earlier consolation draw). Default: a bye does not count as a first match, so a competitor who had a bye and then lost their first fought match qualifies. A fusen win is treated like a bye (same setting). A loss by kiken or fusen does not qualify by default; court authority or the main table can reinstate a kiken loser cleared by a doctor.
- When a completed result supplies no eligible first-match loser, the organizer may close its open consolation slot as a bye. The signed decision references the reviewed result. A correction to a fought downstream pairing keeps the actual participants visible for reconciliation.
- The organizer can draw consolation once all first bouts are complete or define the pairings progressively. When the division runs consolation between rounds, its reporting order is **main round 1 → consolation → main round 2**. Reserve the consolation rows in that position. Each confirmed result supplies the eligible loser to their assigned red or white slot, even when courts finish out of order. A partial pairing shows the known competitor and the outstanding source. Court calls use the scheduled court and wait for both competitors and the round transition.
- A skipped opening bout still belongs to round 1. A bye recipient whose first actual bout is in round 2 can qualify under the division’s first-loss policy. If that result is needed, the court can run the main feeder and return to the outstanding consolation bout once the pairing is known. A paper correction updates a pending pairing. For a bout already underway, retain its actual competitors and flag a discrepancy for the table.

### Special outcomes

Defaults follow FIK rules as understood here (check against the current edition); each is an organizer setting.

- **Kiken (unable to continue, e.g. injury):** the `Kiken` event records the cause. Self-caused or unclear: the injured competitor loses and the opponent is awarded two ippon, any point already scored counting as one. Caused by the opponent's foul: the opponent loses. The court asks one question ("Was the injury caused by the opponent?") before confirming. The competitor takes no further part unless a doctor clears them; in team matches their remaining bouts are forfeited.
- **Fusen (no-show):** the present competitor wins. For consolation eligibility a fusen win counts like a bye; a fusen loss does not qualify.
- **Hantei:** always a win; adds no ippon to pool tiebreak totals by default.

### Club sessions

A club day can be prepared in advance or built as people arrive. The current desk opens on Divisions with Juniors and Adults available. Start a bout takes two names immediately. An organizer can also prepare a division draw or a fixed-order five-a-side training encounter.

The broader club design includes the following activities and organizer tools. The roadmap tracks the subset implemented in the club desk.

- **One roster for the day:** entered once via quick entry (with late arrivals), used by every activity.
- **Add activity** at any time:
  - **Round robin:** tap to pick who's in (everyone or a subset). Shows cost before starting: "6 people, 15 matches, ~45 min".
  - **Red/white team match (kohaku-sen):** two teams, any size (default 5). Point match by default; kachinuki available as an option.
  - **Bracket:** when there isn't time for a round robin.
  - **Free matches:** pick any two people and record the result (the whiteboard with no structure; same as Whiteboard mode).
- **Team builder:** suggests evenly matched teams; the organizer always has the final say.
  - Strength estimate from whatever is known: rank if entered, today's results, and history from previous club days. Unknown competitors start as beginners; right-click sets a quick level.
  - Balances bout by bout (position against position), not just team totals.
  - A live balance indicator ("Even", "Red slightly stronger") updates as people are dragged; deliberate mismatches are allowed without warnings or confirmations.
  - "Shuffle" suggests new teams for the next round, preferring new teammates.
- **Uneven teams:** someone on the smaller team fights twice. The app suggests who (the person whose second bout gives the fairest matchup); the organizer can pick anyone and choose the position. Both bouts count in that competitor's own results.
- **Quick rule presets** per activity: Normal (sanbon shobu, 3 min), Short (ippon shobu, 2 min), Lightning (ippon shobu, 1 min), or custom points, time, and encho. Changeable mid-activity when time runs short: applies to unstarted matches, finished results stand. Time estimates update with the rules ("Switching to Lightning: 15 matches, ~20 min"). The optional on-screen timer uses the current match length.
- **Last-second pairings** (e.g. shinpan training): a "Next match" box where typing two names and pressing Enter creates the match ready to score, and a "Random pair" button choosing two present competitors, preferring pairs who haven't fought today.
- **Shinpan record (optional):** note which shinpan judged a match, so training sessions are logged. Recording individual flags against the decision is a possible later addition.
- **Club member list:** persists across club days. Quick entry autocompletes known members, bringing back their level and history, so team suggestions improve over time without anyone entering ranks.
- **Day results:** each activity's results plus a simple overall summary.
- Each activity is a stage in the same model, so a club session is a tournament built incrementally; nothing here is a separate code path.

### Late arrivals

Events often start before everyone has arrived. Late arrivals are always included; the app proposes the fairest placement in plain language ("Sam takes Alex's bye: Alex now fights Sam first") and the organizer accepts with one click or picks another option.

- **Expected late:** mark a competitor "not here yet" at entry. They are in the draw, but their matches are scheduled last until they check in; if they never arrive, their matches become fusen.
- **Pools / round robin:** the newcomer joins the smallest pool still in progress and their matches are appended to the queue. Several latecomers together can form a new pool instead.
- **Bracket already started**, in order of preference:
  1. Take an unfought bye slot (the bye holder now fights the newcomer).
  2. No bye left: a play-in match against a competitor whose first match hasn't started; the winner takes the slot.
  3. Too late for either: join the consolation bracket, or take part in friendly matches outside the bracket.
- The guided flow mentions this when choosing a format: "Expecting late arrivals? Pools handle them best."
- Recorded as events like any other structural change, so placements are auditable and replay deterministically.

### Draw rules

- Separate competitors from the same dojo for as long as possible, in pools and in early bracket rounds.
- Seeding: manual seeds plus automatic dojo separation. Draws are reproducible from a recorded random seed, so a draw can be shown to be fair.
- Draws can be done the night before and locked; late changes edit the locked draw with events.

### Team matches

- Teams of any size: 5 (senpo, jiho, chuken, fukusho, taisho) and 3 are standard; club red/white matches may use 4, 6, 7 or more, with positions simply numbered beyond the named five.
- Team order mode is the organizer's choice per division: fixed at registration (default), per stage, or per match. In per-match mode the court is pre-filled with the team's previous order and records changes before the bout.
- If a team lines up differently from the submitted order, the court records what actually happened, with a confirmation and an informational flag.
- Team format is chosen per division:
  - **Point match (default):** each position fights its counterpart once; team result by individual wins, then total ippon; still tied → daihyosen (representative bout).
  - **Kachinuki (winner stays on):** the winner of each bout stays on to face the opponent's next member; a draw eliminates both; the team that runs out of members loses. Required: used in Japan (e.g. Gyokuryūki) and locally (e.g. UBC Taikai). Needs its own court match flow.
- After a kachinuki draw exhausts both lineups, the court can use a representative bout. A terminal forfeit stays provisional until the owning court confirms it. Later medical clearance can return the competitor to future bouts while preserving confirmed forfeits.
- Empty positions forfeit that bout; substitutions from the team roster are allowed per division rules.

## Court stations

The court screen shows one thing: the current match, with large buttons that mirror the paper scoresheet. A volunteer who has kept a paper sheet should need no training.

### Match flow

1. **Call:** show the next match with both names and dojos. One tap calls it (shown on the TV as "now calling"). A volunteer can choose a later ready pairing assigned to this court when an earlier competitor is resting or unavailable.
2. **Check-in at the line:** confirm both competitors present. A no-show starts a configurable grace period, then offers Fusen with one confirmation.
3. **Score:** each side has direct Men, Kote, Do, Tsuki and Hansoku buttons. Record each penalty against the side that incurred it. A pair awards one ippon to the opponent. Keep both entries available for paper reconciliation. The Canadian sheet used by the club shows M/K/D/T and a triangle for hansoku, with a circle around each side’s first effective point. Events that circle only the bout’s opening ippon can select that convention across desks and TVs. A point awarded for paired hansoku can be the opening ippon. The desk can switch the same recorded strikes to メ/コ/ド/ツ for an event with Team Japan. A wave-off or paper correction recomputes the tally and first-point circles. When either side reaches the bout’s winning target (normally two ippon), the live desk offers result confirmation. A second hansoku that awards the decisive ippon has the same effect. If the shushin waves that point off, ordinary scoring becomes available again. A separate, confirmed action lets the table record an exceptional call.
4. **Encho / hantei:** offered when time ends tied, per the round's tie policy. Any outcome remains available behind an "outside this round's rules" confirmation (e.g. shinpan give hantei in a semi-final that should have unlimited encho); the result counts immediately and the main table receives an informational flag.
5. **Confirm:** show the score and preselect the competitor leading on the displayed tally, including penalty points and wave-offs. For a level score, suggest Draw if the bout permits a draw. If the round needs a winner, ask for the referee’s decision. The volunteer can change the selection before confirming. Confirmation records the chosen outcome and the volunteer’s initials, and advances that outcome through the bracket.
6. **Next:** after a confirmed result, offer the first bout in the court’s current on-deck order.

The volunteer can start at any ready bout in the same court and round. If the remaining order is Q1, Q2, Q3, Q4 and the volunteer chooses Q3, the desk previews **Q3 now, Q4 on deck, then Q1 and Q2**. Confirmation rotates the eligible bouts into that order. Completed bouts and pairings still waiting for a feeder are excluded. Cancelling keeps the current bout and order. Each court can call a ready bout even while earlier rounds continue elsewhere.

If Q1 has started, switching stops its clock and keeps its actual pairing, marks, corrections, period and remaining time with its bout ID. When Q1 returns to the floor, the scorer resumes from that scorecard and the timekeeper can restart its clock. The desk, court TV and announcer use the same current bout and on-deck order. Bracket progression still follows confirmed results.

The court desk keeps the immediate call visible and gives volunteers the full division reporting order, including completed bouts and assignments to other courts. The elimination ladder opens with the first round on the left and the final on the right. A volunteer can reverse the direction to match a printed draw. The first-listed competitor in each pairing wears red tasuki and the second wears white. Show the side beside each name in the reporting order, ladder and on-deck call, using both text and a red or outlined white ribbon. A confirmed winner advances to the named feeder slot and takes that slot’s colour for the new bout. An incomplete pairing is marked as awaiting its feeder result. Show unresolved slots such as “Winner of Q3” in muted italic text alongside any confirmed name. The bout becomes ready to call once both competitors are known and available.

The embedded club desk keeps the default bout length in **Session settings**, its override in **Divisions**, and the session-wide notation in **Session settings → Display**. The following controls describe the multi-court design drafts. Each draft scoring desk groups **Timer setup** and **Scorecard marks** under its title, beside the division name. Timer setup controls regulation and encho durations for the selected division. Scorecard marks switches the notation on the current screen. The TV presenter can also choose the scorecard notation. Setup is available before a bout starts. Keep **Prepare encho** with Start, Stop and Resume by the live clock. Each bout takes a copy of its division’s settings when it starts. A change to the division defaults applies to future bouts. A timekeeper can also adjust a stopped bout’s durations, keeping the time already elapsed. When the shushin calls encho in a tied bout, the timekeeper confirms the next period and starts it on resumption. The B.C. 1–2 dan example uses 3:00 regulation and one 2:00 encho, as in the [2013 Steveston tournament rules](https://eanet.com/sckf/articles/2013/130223/invite.pdf). Unlimited encho normally uses successive 3:00 periods. Each expiry signals time and the clock stays at zero. If the bout is still tied and the shushin calls for another period, prepare it and start on resumption. The organizer can change the period length. If the shushin calls the next period while the desk clock still shows time, or orders an extra period beyond the division’s limit, the timekeeper can explicitly confirm that call. Prior points and hansoku carry forward. A deciding point, including one awarded for paired hansoku, prompts the table to confirm the result.

The court can use a separate timekeeper or start, stop and resume the app clock for the bout. After a false start, stop the clock, select Reset, and confirm the displayed starting duration. Resetting leaves the clock ready for the next start and preserves the scorecard. A pause preserves the remaining time and turns the whole timer panel yellow. Show an outlined yellow flag, “Clock stopped,” and a Resume button. The panel returns to its usual colour on resumption. At zero, pulse the timer panel three times, then hold it steady on “Time expired” with the raised flag. Use the steady indication immediately when the device requests reduced motion. Prompt the timekeeper to call “TIME!” In kana mode, show “時間です！” with the reading “Jikan desu!” The shushin stops the bout and gives the decision. Keep the scorecard open for that decision. Delayed score entry and paper edits have no effect on the clock. Keep the next confirmed competitors and reporting court visible alongside the current bout. [FIK regulations, Subsidiary Rule 22 and Figure 5](https://www.kendo-fik.org/wp-content/uploads/2025/04/Regulations-of-Kendo-Shiai-and-Shinpan-EN_Jul2023.pdf) · [Pacific Northwest score-table guidance](https://www.kendo-usa.org/reference/scoretable_inst.htm) · [Kingston Kendo Club glossary](https://www.kingstonkendo.org/Glossary.pdf)

### Court-side edits

The court scoresheet shows one compact row per bout. Put the competitors’ names and event dojo codes on the outer sides, with the point marks and a separate space for each side’s outstanding hansoku between them. Preserve the order of awarded points across both sides. Put × in the centre only for a confirmed hikiwake. Keep the surrounding bouts visible while scoring or comparing a row with the official paper. Show the clock, entry buttons and correction history once for the selected bout. [Australian referee booklet, scoreboard example on PDF page 14](https://www.kendoaustralia.asn.au/publicdocs/referee_booklet_2011_edition3.pdf#page=14) · [CKF 2023 Nationals, court scores in the tournament tree](https://docs.google.com/spreadsheets/d/1OiaaY1np1CBg_mriJ32IRJ0k-vIPB5bo/edit)

During a live bout, keep **Undo last entry** beside the scoring controls, including while a deciding point awaits confirmation. Let the scorer select an earlier mark by side, competitor and strike or penalty. The correction records the operator’s initials and why the score changed. A mistaken click removes the entry from the effective card. A referee’s wave-off (torikeshi) preserves the awarded strike as cancelled. Withdrawing a hansoku recalculates the opponent’s penalty point from the remaining penalties. Keep the original call and correction in history in every case. An undo that removes a deciding point makes ordinary scoring available again within the same period. After confirmation, use the attributed result-correction workflow.

- Fix a competitor's name, dojo, or spelling (timestamped CompetitorEdited event).
- Swap red/white if they lined up on the wrong side.
- Record a substitution or wrong-competitor correction with a required note.
- Reorder the court's queue within a division (e.g. let a competitor rest between matches).
- Undo a confirmed result: allowed until the next match in that bracket starts; after that it requires court authority (below) or the main table.

### Court authority

- The court shunin or shinpan-cho approves decisions at the court station by entering their initials; the approval is recorded in the event payload, so it works offline and leaves an audit trail.
- Later, for formal events: optional per-court PIN (reset by the main table if forgotten), or the approval request pushed to the shunin's phone over the venue LAN.
- Delegable decisions: undo a confirmed result after the next match started, accept an outcome outside the round's rules, clear informational flags for that court.
- The organizer chooses which decisions are delegated to courts and which stay with the main table.
- Corrections that affect matches already played on another court always go to the main table.

### Timer

- Optional desk timer with start, pause and resume. Many courts use a separate physical timer, so it is not required to record a match.

### Paper record

At most events today the paper scoresheet is the official record: a court volunteer scores on the laptop live while the same or another volunteer keeps the paper sheet, and runners carry sheets to the main table. The software mirrors paper; it doesn't replace it unless the organizer chooses.

- The court UI must work for one person doing both jobs: entering only the final result after the match is as smooth as live scoring, and live timing is never required.
- Print or export each court's scoresheets with pre-filled match pairings and **immutable short human-readable match codes** (e.g. `A-12`, which stay permanently bound to that match even if it is later moved to Court C), so a court that loses its laptop keeps going on paper.
- **Paper check at the main table:** when a runner's sheet arrives, the main table clicks the bout in the division grid or types its short match code (`A-12`) to mark it "checked against paper" or record a correction if it differs (avoiding fragile webcam QR scanning of crumpled sheets). Unchecked and mismatched matches are visible on the oversight dashboard.
- Bulk-enter mode for back-filling paper results quickly, with the original wall time recorded.

The organizer can select paper or electronic as the official record at tournament creation. Paper is the default. A live confirmation can drive displays while the sheet remains authoritative. The owning court or main table may reconcile the confirmed card later with initials. The paper source and an explanatory note are optional. A supervised edit can record both the scorekeeper and the approver. A correction may change a strike target, add a missed point or mark a strike as torikeshi. A waved-off strike remains visible in the history and contributes zero ippon. Replay retains the live card and every before/after revision. Two operators editing the same version must reconcile a stale edit.

### Input options

- Touchscreen laptop or tablet in a browser connected to the court laptop.
- Keyboard shortcuts for fast operators.
- Optional: cheap USB numpad or game controller as a dedicated scoring keypad.

## Whiteboard mode

Whiteboard mode is a zero-setup, fully independent scoring sheet: type two names, record the result, next row. It runs a 12-person club shiai on one laptop and is the fallback for any court that loses contact with everything else.

### How it works

Welcome lists saved club sessions and their progress. Continue opens Divisions before play and Court after a bout has begun. Each division opens its competitor form with that division already selected. The Add one and Add a list tabs support single-name entry and a preview of typed or pasted names. Divisions owns draw planning and bout-length overrides. Session settings in the header owns the date, court name, default bout length and time budget. A division links directly to its competitors and its draw. The reporting order, ladder and results refer to the same scheduled bout. A volunteer can enter a result from paper while another bout is on court.

- **Start:** choose Start a club session from Welcome. No tournament, enrollment, divisions, or draws needed.
- **First bout at the club:** choose Start a bout on Divisions or Competitors to enter Red and White immediately. A prepared court shows the next scheduled pairings first and still offers an unscheduled bout. The volunteer can score live or enter the referee’s result from paper.

### Planned sheet and display interactions

- **The sheet:** one row per match, laid out like a paper scoresheet but cleaner. Type the red and white names; names already typed autocomplete.
- **Scoring:** tap M, K, D, T, or hansoku per side, or type shorthand (e.g. `MK` vs `D`). The winner is worked out automatically and every cell stays editable.
- **Keyboard first:** Tab between cells, Enter for a new row. A fast operator never touches the mouse.
- **Optional structure:** buttons to turn the typed names into a pool or a bracket, but the sheet can stay completely freeform.
- **TV output:** the court view shows the current row and the next few rows over HDMI, with no network required.
- **Print and export:** the sheet prints cleanly and exports to CSV or PDF.

### Planning a practice

The volunteer can paste separate groups the night before and still start any ready pairing at the table. Compare the number of junior, adult and optional team bouts on one court. Multiply bouts by regulation plus changeover and reserve minutes for setup, rotations, delays and discussion. Show a range for conditional bouts. Encho and extra pool tiebreaks can extend the estimate.

The practice opening split pairs everyone before a bye can occur. With an odd field, three people form an opening pool. Its winner enters the main draw and its other two enter consolation. This is a club preset alongside the formal first-loss eligibility policy in D37. Five-a-side fixed-order training records all five bouts without declaring a winning team.

### Still safe underneath

- Every entry is an event in a local log, so undo works and nothing is lost on a crash or power blip.
- **Attach later:** a Whiteboard sheet can be attached to a full tournament. Typed names are matched to registered competitors with confirmation, and rows become results for that court. This is how a court that fell back mid-event rejoins.

Because it needs no sync or draws, Whiteboard mode ships in the first release (the single-laptop club tournament, see MVP scope) alongside the guided flow.

## Main table operations

The main table sets up divisions, draws and initial court assignments, and resolves flags. Volunteers at any table can initiate routine court moves. Each court records results for the matches it owns.

### Awards

The head table opens Awards from the Floor Board to see first, second and third across the tournament. Show each division once, even when several courts share it. List the team as the recipient in team divisions. In an elimination division with shared third, each confirmed semifinal can supply one bronze recipient while the final is still pending. If the organizer schedules a bronze playoff, use its confirmed result. Pool medals follow confirmed standings and the division’s tiebreak rules. A paper correction that changes a feeder for an already contested final flags the affected division for review before presentation.

An optional Spirit award (*kantosho*) appears beside the placings on the Floor Board Awards tab (`SpiritAwardRecorded`). A court shunin or head referee selects the competitor; the selection and who made it are recorded independently of match results and can be set or cleared per division.

### Registration

The club desk registers a single name or reviewed list using canonical `CompetitorRegistered` (and `DojoDefined`) events committed atomically. The planned **registration inbox** handles imported proposals. The organizer reviews likely duplicates, division eligibility and nafuda names before accepting entries.

| Source | How | When |
| --- | --- | --- |
| Typed | Quick entry (below); goes straight in, no review step | First release |
| Excel / CSV | Column-mapping screen that remembers mappings for next year | First release |
| Google Forms | Responses land in a Google Sheet; download as XLSX and import. A ready-made Google Form template maps automatically | First release (via download); direct Sheets link later |
| Messy emails, PDFs, screenshots | Optional MCP server: the organizer's own AI assistant (e.g. Claude) parses the material and proposes entries into the inbox. The AI can propose, never confirm | Later / exploratory |
| Registration website | Optional separate online service feeding the same inbox; needs internet, so it stays outside the offline core | Later |

- If built later, an MCP server exposes tools such as listing divisions and proposing registrations; no AI or API key is built into the app.

**Quick entry** (as fast as writing on a whiteboard; the default for small club events):

- One box: type a name, press Enter, type the next. Focus stays in the box. "Kevin" and "Kevin Buckham" are both fine; first names only is normal when everyone knows each other.
- **Add a list** accepts typed or pasted names, one per line. Comma-separated lists, including Japanese punctuation, have an explicit separator choice and a preview.
- Preserve the entered spelling, script, spacing within a name, and name order. Record family and given names only when supplied. Bulk entry can capture confirmed parts using the source list’s family-first or given-first order. The session’s Display settings independently select full-name order and Latin or kana scorecard marks. When only the full name is available, show it as entered. Future script selection uses explicitly supplied forms or parts for the requested script.
- The desk distinguishes duplicate display names by division and dojo, adding a number when needed. Select a roster entry to edit it or change availability. A duplicate-entry prompt and a right-click or long-press menu are planned.
- Late additions use the same form. Register the competitor, then review and accept a placement in the prepared draw.
- Registration uses the selected division. Immediate two-name scoring is also available without creating a draw.
- In the multi-court design, player lists and draws reach courts by sync or USB pack.

### Last-minute changes

| Situation | Action | Effect |
| --- | --- | --- |
| Competitor resting or temporarily unavailable | Choose another ready bout in this court and round | The call order wraps around to the skipped bout |
| Confirmed no-show or withdrawal | Court confirms Fusen for the bout, or records the withdrawal | Standings and bracket follow the confirmed outcome and withdrawal rules |
| Name wrong | Edit competitor (main or court) | One event; every display updates |
| Wrong competitor fought | ParticipantCorrected with note | Result reassigned; any already-advanced downstream matches flagged for review |
| Late entry | Add by quick entry at any time | App proposes a placement (see Late arrivals); organizer accepts with one click |
| Injury mid-event | Kiken / withdraw | Remaining matches forfeit per rules |
| Division rank/age error | Move competitor to another division | Allowed before their first match; otherwise flagged |
| Rule changed on the day | Edit tie policy (division, stage, or round) | Applies to matches not yet started; recorded results stand |
| Shinpan applied the wrong rule | Court records what happened, with confirmation | Result counts; informational flag at main table |

### Moving work between courts

The head table sees every configured court together. A court card names the division of the current bout and the division of the on-deck pair, including when the next bout belongs to a different division. Several courts can show the same division. Use the organizer’s division name as entered, such as 1–2 dan, Women’s open or Non-bogu. An idle court shows its next assignment when known.

Each court has a current bout and a queue. Each bout has a stable identity, a place in its division or bracket, and a scorecard that follows it through a court move. The organizer can assign a whole round in advance or move selected pending bouts when another court becomes free. For example, quarterfinals can finish on A and C while their semifinal is already scheduled on B and the final on the featured court.

The bracket, court queues and competitor lookup use the same bout assignment and feeder results. Before both quarterfinals finish, B can show “Semifinal 1 — waiting for the winner of quarterfinal 2.” Once the pairing is known and the competitors are available, B can call it by name. The main table can see which bouts are ready to move, where each competitor should report, and which court recorded a completed result.

A volunteer at the head table or any court table can select one or more pending matches and assign them to a destination court. A division, pool, bracket section or round can be selected together. Record the volunteer’s initials, the selected bouts and their source and destination courts. If useful, the volunteer can also note who gave the instruction. A tournament may later choose to require a designated person’s sign-off for this action. For ordinary moves, the volunteer’s entry is sufficient to start the handoff.

1. The initiating table records `OwnershipTransferRequested` for the selected bouts, for example two pending quarterfinals moving from A to C.
2. When Court A is online and the selected bouts have **neither been called (`MatchCalled`) nor started (`MatchStarted`)**, Court A serializes the auto-ack inside its court write lock (re-checking `!Called && !Started` atomically against any concurrent Start tap), emits `OwnershipTransferAcked`, drops them from its queue, and shows a calm non-blocking notice (*"Q3–Q4 moved to Court C by JB"*, highlighted more clearly if the immediate on-deck bout changed) so a busy scorer is not interrupted mid-bout. If a bout has already been called or started on A, it stays on A unless explicitly resolved.
3. Court C picks them up as soon as the ack arrives. Matches already played stay recorded as played on A.
4. If A is offline, the transfer waits. The main table can force it (`OwnershipForced`), with a warning to confirm A is not running those matches. A force travels to A by sync or USB pack and stops A's queue.

Common patterns, all the same mechanism:

- Split a ladder: top half on court A, bottom half on court B.
- Move the final (and semi-finals) to a featured court.
- Merge two light courts late in the day.
- Balance load: the main table sees each court's remaining matches and estimated finish time and gets suggested moves.

### Oversight dashboard

- Per court: current match, queue length, estimated finish time, last sync time, offline warning.
- Flags inbox: conflicts, quarantined events, corrections needing review.
- Results by division, printable for medal presentation.

## TV displays

Displays are read-only browser pages fed live from any enrolled device; HDMI from a court laptop is the baseline, and streaming sticks or a Raspberry Pi are optional upgrades.

### Layouts

- **Selectable external display formats:** Keep the scorer desk UI ("use") separate from external displays (competitors, shinpan, spectators), and offer selectable TV display formats: an **FIK / AJKF standard** layout (ruled horizontal strip with M/K/D/T or kana marks, circled first ippon, hansoku underneath, `×` for confirmed draws) alongside an **improved / modern spectator display** (larger scores and clearer callouts for parents and spectators).
- **Court view:** court name and number, division, current match with red and white sides (nafuda name large, then full name and dojo, ippon marks M/K/D/T, hansoku triangles), match state (called, in progress, encho, hantei), and the next three scheduled matches in that court’s reporting order, when available. Label the current bout **On court** and the next pair **On deck**. Keep both on-deck names visible at hall distance, including during a team encounter. The header identifies the reporting court for local bouts. When a pairing moves, show its new court beside the affected match. Show the next individual competitors and their teams. The call should remain visible through score changes and PA announcements. Put the match number on each row under one On deck heading. Give the first pairing a modest size advantage, keeping the second and third pairs legible. After a move use the acknowledged destination. Show a waiting state when a feeder has yet to determine the pair. Center the division in the header, with the court at left and the time at right. Give circled points and hansoku triangles enough size to read from the waiting area. Use one red and one white column heading for all upcoming pairings. Show the time of day in the header without a caption. Keep the bout countdown, pause and expiry signals at the timekeeper’s desk (D38). Place the red and white name panels on the outer edges. Between them, align the ippon marks with the competitors’ names on one off-white field. Three short writing lines on either side of a centre rule show the order of the awards. Each side has a separate line for its outstanding hansoku. Show × between the sides only for a confirmed hikiwake. Team wins have their own labelled line. Let the presenter put either tasuki on the left to match the physical court, including the upcoming pairings. The score-first layout puts the current bout above a white on-deck panel. The call-first layout puts the queue first on a charcoal panel and uses red and white for tasuki. Check each from the waiting area with a two-second glance at a real TV.
- **Hall overview:** all courts in a grid, current match and next-up per court, rotating pages if courts exceed screen space. Suited to the lobby.
- **Bracket view:** live bracket or pool table for one division, auto-cycling divisions.
- **Results view:** finished divisions with placings, for the medal area.
- **Announcement overlay:** main table can push a message ("Lunch break until 1:00", "Women's teams to court B") to all screens.

#### Public address announcements (future)

A volunteer at the microphone gets a queue of short, editable scripts they can read aloud or copy. Court and match calls use the same confirmed pairing, public names and reporting court as the on-deck display. For a team match, name the next two individual competitors and their teams. The operator can also call finalists to assemble, page a missing player to a specific table, or enter a hall-wide notice such as a lunch break and restart time.

For example, “On deck for Court B. Clara Kim in red and Haru Ono in white, please report to Court B.” If the bout moves while that call is queued, flag the old script and offer the updated call once the move is acknowledged. If the call has already gone out, offer a follow-up that names both courts so people already walking know to change direction.

A later option could play the reviewed script through the venue PA using an offline voice on the announcer’s laptop. The announcer chooses when to speak, can preview name pronunciation and can repeat or skip a call. The TV can keep its brief on-deck wording while the announcer reads a full sentence.

Design rules: readable at 10 m (large type, high contrast), red/white colours matching tasuki, no animation beyond a brief highlight on a score change, works at 720p and 1080p, and a visible "last update" stamp plus an offline banner if the feed stops.

### External displays per laptop

- **Standard setup:** one HDMI TV per court laptop. The volunteer drags a single `/display` browser tab onto the extended TV display once and clicks the in-page **Fullscreen** button (the display page auto-reconnects if the feed drops, requests Screen Wake Lock where supported, and stays legible even if an OS notification or HDMI blip exits browser fullscreen). Avoid fragile multi-TV `--app` browser-window positioning choreography (`--window-position` / `--user-data-dir`) and avoid introducing Wails v3 just for window placement.
- **Hall / extra TVs:** drive additional hall, bracket, or results TVs from inexpensive browser-at-URL devices (e.g. Raspberry Pi or mini PC) connected to the opt-in TLS 1.3 Display LAN Server (`ECDSA P-256`, 4-digit pairing code → 256-bit Bearer capability token, server-enforced Privacy mode, D46) rather than juggling multiple external browser windows on a volunteer laptop.

### Streaming devices

| Device | Approach | Notes |
| --- | --- | --- |
| Fire TV Stick | Small kiosk app (sideloaded) or Silk browser at the local URL | Kiosk app finds the server by mDNS and shows a pairing code |
| Google TV / Chromecast with Google TV | Same kiosk app (Android) | Preferred over the Cast protocol |
| Older Chromecast (no OS) | Chrome tab casting as last resort | Laggy and tied to a browser tab |
| Raspberry Pi | Boots straight into the display page | Most robust; wired Ethernet possible |
| Any smart TV browser | Open the local URL | Varies by TV; fine as a fallback |

The Cast protocol's custom receiver is avoided: it must be hosted over public HTTPS and browsers block it from talking to a plain local server.

### Pairing a display

A new display shows a 4-digit code. The main table or any court picks a view and enters the code. No typing URLs on a TV remote.

## Failure modes and recovery

At launch, the local status window optionally checks available memory, free space on the selected data volume, small write-and-sync latency, and a disposable SQLite scoring rehearsal. The rehearsal saves a fictional point and a paper correction, closes the database, then verifies the result after reopening. All test files live in a private subdirectory of the data folder. The check runs in the background with a two-second work budget. A filesystem call already in progress can finish later. If the check is slow the status window offers a manual refresh. Warnings are advisory and the setting can be changed in the app or its local JSON file for the next launch.

Every failure has a fallback that a volunteer can execute from an on-screen prompt, without calling the developer.

| Failure | What the user sees | Recovery |
| --- | --- | --- |
| Network down | Banner: "Offline — results saved here" | Keep scoring; USB pack runs every 30–60 min or when the banner prompts |
| Court laptop dies | Court can't score | Paper sheets; spare laptop enrolled as replacement; import latest pack; back-fill paper results |
| Main machine dies | No structural changes possible | Promote the pre-enrolled **standby main** laptop with one click (after checking sync freshness / quick USB sweep if stale); detached recovery-key fallback if standby is also unavailable |
| Power blip | App restarts | Database writes are atomic (SQLite WAL); app reopens to the same screen |
| Clock wrong on a laptop | Nothing | HLC ordering ignores wall clocks; main table warns if drift exceeds 5 min |
| Wrong pack imported (other tournament) | Refused with reason | None needed |
| Same pack imported twice | "Nothing new" | None needed |
| Display loses feed | Offline banner and last-update time on TV | Auto-reconnect; switch to HDMI from a court laptop |
| Operator confirms wrong result | Undo, or correction at main table | Correction event; history kept |
| Two courts ran the same match | Conflict flag at main table | Main table picks the valid result; the other is voided with a note |

Operational safeguards:

- Automatic local backups every few minutes and on every confirmed result.
- One-button "export everything" to USB for end-of-day archiving.
- A pre-event self-test: each device checks discovery, sync, display output, and USB write, then shows a green tick.

## Additional features worth including

Beyond the requirements listed so far, these are the gaps most likely to matter at a real event; the top three are worth designing in from day one.

| Feature | Why it matters | Priority |
| --- | --- | --- |
| Shinpan assignment and rotation | Referee scheduling is a major day-of headache; track who is on which court and avoid shinpan judging their own dojo | High |
| Youth name privacy | Option to show first name and last initial (or dojo only) on public screens for minors | High |
| Practice / demo mode | Built-in sample club tournament (~12 fictional competitors) in a sandbox marked "PRACTICE — not real", one-button reset, never mixes with real data; guided tour a mentor can walk a newcomer through; fast-forward with random results to fill a bracket during a demo | High, first release |
| Day-of check-in desk | Mark attendance before draws lock; no-shows removed before the first call instead of mid-pool | Medium |
| Phone results page | Coaches and parents scan a QR code to see their division on the venue LAN; read-only, rate-limited | Medium |
| Printable outputs | Court sheets, pool sheets, bracket posters, placings for medals, certificates | Medium |
| Shinai inspection log | Record pass/fail per competitor at the check station | Medium |
| Spirit award (kantosho) | Optional competitor recognition per division, with the selector recorded for the head table | Low |
| Results export | Spreadsheet, PDF, and a static HTML results page; configurable export templates (column mapping, like import) so any federation or region can match its own reporting format | Medium |
| Internationalized UI | Translation-ready from day one; English and French first for Canadian events, Japanese a likely next; kendo terms kept as-is | Medium |
| Statistics | Ippon by technique, match durations; useful for planning next year's schedule | Low |
| Audit export | Full event history for a disputed result | Low (free from the log) |

Estimated finish times per court come cheaply from recorded match durations and feed both the main table's load balancing and the "next up" lists on TVs.

## MVP scope and phases

The first release is a single-laptop club session with no external display, aimed at a UVic Kendo in-house event run by people who may be new to kendo. Multi-court sync and TVs follow. Everything is built on the event log from day one, so later phases extend the first release rather than replace it. Each phase ends with a gate it must pass before the next starts.

1. **Core log and model**: event log, HLC, entities, standings and brackets, store. No UI.
2. **Single-laptop club session (first release)**: quick entry, club activities, scoring, results export, practice mode.
3. **Court stations and sync**: multiple laptops over LAN or USB packs.
4. **Displays**: TVs and pairing.
5. **Main table operations**: ownership transfers, corrections, flags, paper check.
6. **Full feature set**: formal team divisions, consolation, shinpan rotation, printing, kiosk apps, translations.
7. **Primary use**: organizer may make the software the official record.

The feature checklist and gate for each phase are in `docs/ROADMAP.md`, the source of truth for scope and progress.

Out of scope: payments, cloud hosting, live video, federation ranking integration.

## Implementation notes

Stack: a single Go executable per OS that embeds the web UI, runs a local web server, and opens the laptop's existing browser. The same pages serve the laptop's own screen, TVs, and phones.

**Delivery:** laptops are volunteers' own and must not need anything installed. One signed portable executable (run from a download or USB stick) needs no installer, no admin rights (for single-laptop mode or court clients; hub laptops on Windows use admin-allowed firewall rules or a Private-network travel router), and no system web view: Edge ships with Windows 10/11, and macOS and Linux always have a browser. Tauri and Wails were rejected because they depend on WebView2 (absent on a small number of Windows 10 machines) or WebKitGTK and are distributed as installers.

**Language:** Go over Rust, because AI agents produce working Go fastest (simple language, one obvious way, fast build-test loop), the maintainer reads and debugs Go fluently at venues, and pure-Go builds (`CGO_ENABLED=0`, `modernc.org/sqlite`) cross-compile to Windows, macOS, and Linux from one machine with no toolchains. Accepted trade-offs: no compiler-enforced exhaustive enums (the `exhaustive` linter plus golden and property tests compensate); more antivirus false positives on Go binaries (signing and Microsoft submission mitigate); a radio-firmware wire codec cannot share code with the app (radio is exploratory and the codec is small). Zig was rejected (pre-1.0 churn, thin ecosystem, manual memory management).

**Verify on a real Windows laptop before volunteer use** (standard user, Public network profile and Private travel-router profile): signed and unsigned exe from a download, FAT32/exFAT stick, and NTFS stick (SmartScreen, Smart App Control, Defender); firewall behaviour on 127.0.0.1 vs 0.0.0.0 as non-admin and admin on Public vs Private (travel router) networks; signing from macOS with jsign and the hardware token; mDNS on Public vs Private profiles; VirusTotal scan of the signed build; single HDMI `/tv` browser tab + Fullscreen recovery across HDMI sleep/unplug.

### Stack

| Concern | Choice |
| --- | --- |
| Core domain, events, derivations | Go, pure functions, no I/O (`internal/core`) |
| Storage | SQLite via `modernc.org/sqlite` (pure Go, no cgo; WAL mode), event table plus materialized view caches |
| Local server | The club desk uses Go `net/http` on loopback `127.0.0.1` (default port `41905` with `:0` fallback). Opt-in mutual-TLS 1.3 LAN sync (`:41906`), TLS 1.3 Display LAN Server (`:41907`), and 915 MHz LoRa radio sync stay OFF in single-laptop mode. |
| Discovery | Pure-Go mDNS/DNS-SD (`internal/sync`) plus manual IP + 6-character code fallback when venue Wi-Fi blocks mDNS |
| Crypto | Go standard library `crypto/ed25519`, `crypto/ecdsa` (P-256 for browser-compatible Display TLS), `crypto/ecdh` (X25519), `crypto/aes` (AES-256-GCM), and `crypto/tls` |
| App shell | The executable opens the system browser. Closing a tab leaves the local server running. Quit on the club desk or status page stops it. External TVs use a dragged `/display` browser tab + Fullscreen (one HDMI TV per court laptop) or browser-at-URL boxes paired by 4-digit code for hall/extra TVs (D22, D43, D46). |
| Builds | `CGO_ENABLED=0` cross-compiles for Windows, macOS, and Linux from any machine; CI produces unsigned artifacts |
| Signing | Locally: Windows with jsign and the hardware token (one signature per exe), macOS signed and notarized |
| UI | React, bundled locally and embedded in the executable with `go:embed`, served by the local server so the laptop, TVs, and phones get the same pages |
| TV kiosk app | Minimal Android WebView app with mDNS lookup and pairing code (Fire TV, Google TV) |
| Raspberry Pi | Chromium kiosk image pointing at discovered server |

### Repository layout

One Go module (`github.com/kevin-buckham/shinpanda`):

- `cmd/shinpanda` serves the local HTTP API, Floor Board, Sync & Display APIs, opens the browser, and provides laptop status and Quit.
- `cmd/lora-bench` is a standalone pure-Go RF probe & encrypted benchmark CLI for Waveshare `USB-TO-LoRa-HF` (SX1262) dongles.
- `internal/core` contains pure tournament rules, Protocol v2/v3 authority & `OwnerGeneration` replay, Review Inbox reconstruction, and projections (zero I/O).
- `internal/store` persists signed history, current state, quarantine, forked-device isolation, atomic checked writes, and `VACUUM INTO` backups in SQLite.
- `internal/session` coordinates club/taikai sessions, scoring, draws, Floor Board oversight, court moves, LAN/USB/LoRa sync lifecycle, and the session catalog.
- `internal/sync` implements mutual-TLS 1.3 LAN hub/client sync, 6-digit SAS pairing, pure-Go mDNS discovery, signed `.ktpack` v2 & `.shinpanda-enroll` USB files, removable-drive scanning, and the ECDSA TLS 1.3 Display LAN Server.
- `internal/lora` implements pure-Go (`CGO_ENABLED=0`) serial drivers (macOS/Linux/Windows CH343 discovery), Waveshare `Ver1.2` AT configuration, COBS+CRC16 framing, X25519+AES-256-GCM transport, and priority delta queues.
- `internal/export` produces zero-dependency pure-Go `.xlsx` workbooks, formula-safe UTF-8 BOM `.csv`, custom export templates, and print-friendly HTML sheets.
- `internal/startupcheck` and `internal/storagecheck` run the optional laptop rehearsal. `internal/sim` generates test tournaments.
- `web/` contains the React desk, Floor Board, Sync & Stations, and `/display` TV UI plus its embedded build (`web/assets/`). `docs/design-drafts/` holds separate browser prototypes.

Future packages include the Android TV kiosk app (Phase 6).

### Invariants to test

- **Convergence:** any set of devices that has received the same events derives identical state, regardless of order, duplication, or partition. Property-test this with randomized event delivery.
- **Determinism:** replaying a log reproduces brackets, draws (from the recorded seed), and standings exactly.
- **Ownership:** a non-owner's result never changes derived state without a main-table decision.
- **Rules never reject results:** a match result that violates the configured tie policy or match rules is still applied to derived state; it only raises an informational flag.
- **Pack safety:** fuzz the pack parser; tampered or foreign packs are refused.

### Working with Claude Code

- This doc lives in `docs/DESIGN.md`; the principles and invariants are summarized in `CLAUDE.md` so every session sees them.
- Build `internal/core` first with golden-file tests (a pool of 5, a 37-person bracket with byes, a team match with daihyosen, a club red/white match with uneven teams) before any UI.
- Build a tournament simulator early: it generates registrations, plays random matches across N courts with network drops, and checks convergence. It also becomes the practice-mode data source.

## Open questions

- [x] Consolation eligibility: does a bye count as a first match? **Decided:** organizer chooses per division with interactive guidance; default is no.
- [x] Pool tiebreak order used at BC events, and whether it differs by tournament. **Decided:** varies by tournament; organizer chooses with guidance, sensible default provided.
- [x] Do local tournaments run hantei in individual elimination, or unlimited encho only? **Decided:** varies by tournament and by round; handled by a tie policy set per division and overridable per stage or round.
- [x] Team order: submitted once per tournament or per match? **Decided:** organizer chooses per division (fixed at registration, per stage, or per match); default fixed at registration.
- [x] Who enters results today at Steveston: court table volunteers or runners to the main table? **Answered:** both. Court volunteers score on a laptop live; paper is the official record and runners carry sheets to the main table. Drives the paper check and single-operator court UI.
- [x] Hardware realities: how many laptops and TVs are available, and are they owned by the organizers or borrowed? **Answered:** mostly volunteer Windows laptops; venue-rented TVs, one or two per court; unreliable venue Wi-Fi or a private network; mains power. See Hardware reality.
- [x] Licence: open source from the start? AGPL, GPL, or a permissive licence affects reuse of ideas from existing projects. **Decided:** open source, Apache-2.0, for wide community adoption (no AGPL policy friction, explicit patent grant, project name protected). Code copied from other projects must be Apache-compatible; reusing ideas is unrestricted.
- [x] Federation reporting format, if any, for CKF/BCKF results. **Answered:** none known for BCKF/CKF. Other regions (e.g. Japan) may differ; unconfirmed. Handled by configurable export templates and scheme-tagged external IDs rather than any hard-coded format.
- [ ] Confirm with someone running events in Japan: required results paperwork. (Name display convention answered: kanji in Japan, romanized elsewhere.)
- [x] Slow-link authentication: per-frame Ed25519 signature (64 bytes, about a quarter of a LoRa frame) or a truncated MAC with a tournament group key (8–16 bytes, but any enrolled device could forge another's frames)? **Decided (amended Dec 15):** Phase 3 LAN and USB sync carry plain gzipped JSON of full Ed25519-signed envelopes; compact wire codecs and per-device truncated MACs are deferred to Later/exploratory until a slow radio deployment demands them (D20).
- [x] Club red/white matches: how are uneven teams handled, and how are teams picked? **Answered:** someone on the smaller team fights twice; the app suggests evenly matched teams and the organizer adjusts freely.
- [x] Club red/white matches: point match, kachinuki, or both? **Decided:** point match by default; kachinuki available but rarely used.
- [ ] Backup link outside Wi-Fi bands: prototype and compare powerline adapters, Wi-Fi HaLow, and SX1262 FSK/LoRa at a real venue.
