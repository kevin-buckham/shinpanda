# Shinpanda Phase 3 — Devil’s Advocate architecture review

## Executive verdict

**Keep the hardware. Keep the star topology. Keep the browser-based scoreboard. Reconsider several of the guarantees made by both designs.**

Both documents have good architectural foundations. Their biggest weakness is treating unproven operational assumptions as solved engineering problems.

| Decision | Verdict |
|---|---|
| Four Waveshare USB LoRa dongles | Good experimental purchase, pending Canadian certification verification |
| Star topology | **Keep** |
| LAN → LoRa → USB fallback | Keep, but simplify transport coordination |
| Gzipped signed JSON | Keep initially. Measure actual payloads |
| Automatic dongle replacement | Keep as a goal. Remove the 300 ms guarantee |
| Over-the-air enrollment | Defer until ordinary sync works |
| Four-digit pairing verification | Insufficiently specified |
| Offline one-click court takeover | **Reject as currently designed** |
| Browser-rendered `/display` | **Keep** |
| Cross-platform native monitor detection | Defer most of it |
| Guaranteed one-click TV placement | **Reject the guarantee** |
| Remote TV receiving the tournament log | **Reject** |
| Hidden public countdown | Keep and strengthen |

The biggest risks are surprisingly mundane.

- A volunteer accidentally scoring on a laptop that has lost authority.
- A TV confidently directing the wrong competitors onto the court.
- A radio receiving a packet that the application mistakes for a committed result.
- A public display exposing information that should never have left the desk.
- An uncertified radio configuration being mistaken for a compliant one.

I would ship reliable LAN/USB synchronization and reliable HDMI displays before making either radio enrollment or automatic window placement a tournament dependency.

---

# Part 1 — LoRa multi-court design

[Reviewed design](docs/plans/2026-12-16-lora-multicourt-design.md)

## 1. Critical findings

### P0 — Canadian compliance is unproven

**Document lines 15–19.**

The assertion that `AT+BW=2` makes this configuration RSS-247 compliant is incorrect.

Under the current [ISED RSS-247 Issue 4](https://ised-isde.canada.ca/site/spectrum-management-telecommunications/en/devices-and-equipment/radio-equipment-standards/radio-standards-specifications-rss/rss-247-digital-transmission-systems-dtss-frequency-hopping-systems-fhss-and-licence-exempt-local), the relevant DTS requirements are in **§6.3**, including the following.

| Requirement | Implication |
|---|---|
| Minimum measured 6 dB bandwidth of 500 kHz | A nominal 500 kHz modulation setting does not establish compliance |
| Maximum conducted PSD of 8 dBm/3 kHz | Must be established by measurement |
| Maximum peak conducted power of 1 W | The dongle's nominal 22 dBm is below this ceiling |
| Maximum EIRP of 4 W | Antenna gain and configuration matter |
| Unwanted emissions requirements | Band-edge operation needs particular attention |
| Category I equipment certification | The actual product and approved configuration must be verified |

A 22 dBm transmitter with a 6 dBi antenna produces approximately 28 dBm EIRP before losses. That fact alone establishes very little about certification.

I found the [Waveshare product documentation](https://www.waveshare.com/usb-to-lora.htm), but could not establish Canadian certification for the exact ordered SKU, hardware revision and supplied antenna.

**Fix**

1. Obtain the ISED certification number and hardware version identification number from Waveshare.
2. Verify them against the [Canadian Radio Equipment List](https://ised-isde.canada.ca/site/certification-engineering-bureau/en/wireless-program/radio-equipment-list-rel).
3. Verify the approved antenna, modulation, channel and power configurations.
4. Establish an approved Canadian radio profile before over-the-air testing.
5. If certification cannot be established, retain the dongles for appropriate laboratory evaluation and select certified hardware for tournament deployment.

Do not expose an unrestricted frequency or transmit-power selector to volunteers.

**This is the first hardware task.**

---

### P0 — The proposed Court D takeover contradicts the existing authority model

**Document lines 69–79.**

The design promises that Laptop 2 can emit `CourtDeviceChanged` and immediately become the active scorer.

The existing code explicitly prevents this.

- [`internal/core/tournament.go:72–77`](internal/core/tournament.go#L72-L77) requires Main authority for `CourtDeviceChanged`.
- [`internal/core/tournament.go:173–183`](internal/core/tournament.go#L173-L183) checks the previous assigned device.
- [`internal/core/match_fold.go:32–34`](internal/core/match_fold.go#L32-L34) rejects actions by a non-owning device.

There is a deeper distributed-systems problem even if those checks are changed.

#### Failure scenario

| Time | Laptop 1 | Laptop 2 |
|---|---|---|
| 10:00 | Owns Court D | Standby |
| 10:01 | Radio disconnects | Loses contact with Laptop 1 |
| 10:02 | Continues scoring offline | Volunteer clicks Take over |
| 10:03 | Records D-17, Red wins | Records D-17, White wins |
| 10:05 | Reconnects | Reconnects |

Both volunteers believe their records are official.

Laptop 1 cannot automatically become read-only while disconnected. No cryptographic mechanism can deliver information to an unreachable laptop.

The document's promise that two volunteers can never double-score is therefore impossible alongside unrestricted offline takeover.

#### Recommended v1 handoff

**Normal handoff**

1. Laptop 1 finishes the current bout.
2. Laptop 1 selects **Hand over Court D** and locally disables further ordinary scoring.
3. Main receives the final committed events and handoff request.
4. Main signs the reassignment.
5. Laptop 2 receives the reassignment and required preceding history.
6. Laptop 2 displays **You are scoring Court D**.

All of this can happen remotely without physically visiting Main.

**Emergency handoff**

If Laptop 1 dies, Main explicitly authorizes a replacement after checking the latest received match and paper record.

If Main is unreachable, continue on paper or in isolated recovery capture. Preserve the record for later human reconciliation.

That follows `CLAUDE.md`'s existing principles of recording reality and letting humans resolve ambiguity.

#### Additional architectural hole

[`internal/core/authority.go:89–94`](internal/core/authority.go#L89-L94) identifies the previous court owner using only a `DeviceID`.

That permits an ABA problem.

```text
Laptop 1 → Laptop 2 → Laptop 1
```

A delayed request originally referring to Laptop 1 may appear valid again.

**Fix:** Give court assignments an explicit revision, reference the expected previous assignment event, and bind scoring actions to the assignment generation under which they were recorded. Define deterministic handling for late events around a handoff.

Do not depend solely on HLC ordering and device identity to establish the authority boundary.

---

### P0 — Enrollment is described as implemented infrastructure, but it does not exist yet

**Document lines 55–63 and 87–90.**

[`internal/core/tournament.go:85–86`](internal/core/tournament.go#L85-L86) explicitly says `DeviceEnrolled` has no projection.

The repository currently has separate mechanisms for:

- Trusting public keys.
- Validating signatures.
- Assigning court ownership.
- Designating a standby Main.
- Applying tournament events.

Those mechanisms do not automatically constitute a secure enrollment protocol.

There is also a role mismatch. A helper requesting registration privileges does not automatically receive them under [`tournament.go:78–82`](internal/core/tournament.go#L78-L82), which currently requires Main or a court device for roster edits.

**Fix**

Define a small authorization matrix before implementing enrollment.

| Capability | Main | Helper | Active court | Spare court | TV |
|---|---:|---:|---:|---:|---:|
| Enroll devices | Yes | No | No | No | No |
| Change ownership | Yes | No | Request | Request | No |
| Record court results | Existing authority rules | No | Own court | No | No |
| Register/check in | Yes | Explicit grant | Existing policy | No | No |
| Promote to Main | — | Designated standby only | No | No | No |
| Receive private tournament history | Yes | As authorized | As authorized | As authorized | No |

Every permission must be enforced by the server and replay model. Hiding React buttons is insufficient.

Enrollment must bind the tournament, bootstrap trust root, device public key, device identity, role and authorization revision.

USB and radio enrollment should produce identical verified trust records.

---

### P0 — A tournament-wide radio key creates a large trust domain

**Document lines 85–90.**

The proposed shared ChaCha20-Poly1305 key means every holder can potentially authenticate radio transport messages as another station.

Ed25519 still protects signed tournament events. It does not automatically protect unsigned radio control traffic.

That distinction matters for:

- ACKs.
- Digest responses.
- Station status.
- Handoff requests.
- Fragment metadata.
- Hub announcements.
- Standby promotion notifications.

A compromised or mistakenly enrolled TV should never possess the authority or data required to impersonate a court transport endpoint.

**Fix**

The star topology makes this relatively simple.

Use a separate authenticated link between Main and each station, with separate directional keys. Maintain Ed25519 signatures on tournament events.

For v1, I would avoid encrypted group broadcasting entirely. A small number of individual links is easier to reason about, revoke and diagnose.

The trade-off is additional downlink airtime. Measure that explicitly.

---

### P0 — The proposed nonce construction is incomplete

**Document lines 87, 90 and 97.**

The proposed nonce is:

```text
srcAddr (2 bytes) || frameCounter (4 bytes)
```

That is six bytes. Standard ChaCha20-Poly1305 requires a unique **12-byte nonce** per invocation under a given key. See [RFC 8439](https://www.rfc-editor.org/rfc/rfc8439.html).

Padding the six bytes to twelve would fix the length problem while leaving the dangerous lifecycle problem unresolved.

Consider:

- Application crash and counter rollback.
- SQLite backup restoration.
- Reinstalling a station.
- Reassigning a radio address.
- Main promotion.
- Two laptops accidentally using copied configuration.
- A counter wrapping.
- Restarting the radio transport independently of Shinpanda.

Reusing a nonce with the same key is a serious cryptographic failure.

**Recommended fix**

Establish fresh authenticated, directional traffic keys whenever a link session is established. Use a monotonically increasing counter within that session, encoded into the required nonce format.

Specify the following invariants.

- Restarting the transport requires a fresh authenticated session.
- No encrypted traffic resumes under a previous key with a reset counter.
- Retries resend identical encrypted bytes, or use a fresh nonce.
- Header fields are authenticated as associated data.
- Counter exhaustion forces rekeying.
- Restored databases cannot resume old transport sessions.

This also keeps transport counters separate from durable event sequence numbers.

---

### P0 — A strict monotonic replay check will discard legitimate frames

**Document line 90.**

Suppose frames arrive in this order.

```text
100 → 102 → 101
```

A receiver that rejects every counter below the highest observed counter will reject legitimate frame 101.

This can leave a permanently incomplete message.

**Fix**

Use a bounded replay window per authenticated link session, tracking received counters within the window. Authenticate before advancing replay state.

Duplicate authenticated packets may need another ACK, especially when the original ACK was lost. They must never cause the underlying event to be applied twice.

---

### P0 — Four-digit verification does not yet describe an authenticated pairing protocol

**Document lines 48–59 and 89.**

The sequence currently has the joining laptop display a verification value immediately after sending its join request.

How does it authenticate the Head Table's contribution before receiving anything from the Head Table?

X25519 supplies key agreement. It does not establish who is on the other end.

The six-character Crockford code contains at most 30 bits of entropy if generated uniformly. A four-digit comparison supplies approximately 13.3 bits of human verification.

Those can be useful components of a carefully designed protocol. They are insufficient as an informal collection of ingredients.

#### Problems to resolve

- Verification value generated before both parties contribute.
- Organizer approves without actually comparing screens.
- Two concurrent stations named Court B.
- A previously observed join request is replayed.
- Role or court changes during approval.
- Join code remains usable after enrollment.
- Main changes RF channel when generating a fresh join code.
- An unapproved device consumes unbounded enrollment resources.

**Fix**

For v1, prefer USB enrollment or authenticated LAN enrollment.

If radio enrollment remains desirable, use a reviewed pairing protocol with authenticated transcript binding, fresh contributions from both endpoints and explicit key confirmation. A password-authenticated exchange is worth evaluating if the short join code is intended to authenticate the exchange. [RFC 9382](https://www.rfc-editor.org/rfc/rfc9382.html) describes one such established construction.

The volunteer interaction should be unmistakable.

> **Court B · Timing & scoring**
>
> Both laptops must show **4821**.
>
> [Codes match — approve] [Decline]

Show the final assigned role on both devices. An organizer changing the role must trigger confirmation of the final grant.

Limit attempts, bound pending requests, expire unused invitations and close enrollment by default.

My stronger recommendation is to **defer radio pairing altogether**. Enrollment is infrequent. Radio reliability matters all day.

---

## 2. Waveshare-specific hardware findings

The [Waveshare USB-TO-LoRa-xF wiki](https://www.waveshare.com/wiki/USB-TO-LoRa-xF) confirms several proposed parameters, including SF7, bandwidth selector 2, coding-rate selector 1, LBT and packet mode.

It also reveals several traps missing from the design.

### P0 — Factory defaults are dangerous to assume

The HF unit's documented default channel is **18, corresponding to 868 MHz**.

The module defaults to transparent transmission mode.

The command sequence described in the design simply says to probe `AT`.

That risks treating serial data as radio payload under the existing configuration.

The documented configuration entry sequence uses `+++` with CRLF, followed by AT commands. The interface defaults to 115200 baud.

**Fix**

Treat the dongle as an unknown-state peripheral until positively identified and configured.

Use an explicit state machine.

```text
Disconnected
    ↓
Port identified
    ↓
Configuration mode established
    ↓
Firmware and configuration verified
    ↓
Approved radio profile verified
    ↓
Data mode
    ↓
Authenticated peer reachable
```

Fail closed if any step is uncertain.

Do not send application traffic simply because a serial port opened successfully.

### P1 — The dongles are not stateless

**Document line 14.**

The cryptographic identity can live entirely on the laptop. The dongle still has mutable state.

That includes:

- Baud rate.
- Operating mode.
- Address.
- TX/RX channels.
- Network ID.
- Radio parameters.
- Firmware revision.
- RSSI output.
- Internal encryption configuration.

A returned dongle might be in relay mode, factory defaults or a configuration left over from another experiment.

The vendor also documents a multifunction button with firmware-update and factory-reset behaviour.

**Fix**

Record the firmware and effective settings during commissioning. Verify settings after every attachment and resume. Avoid repeatedly writing unchanged persistent settings.

Label each physical device and discourage pressing the button.

Replace the 300 ms promise with measured reconnect percentiles, including OS enumeration time.

### P1 — The serial stream has no trustworthy message boundaries

**Document lines 16–18 and 96–97.**

A Go `Read()` can return:

- Half a packet.
- One packet.
- Several packets.
- A packet plus an RSSI byte.
- A partial AT response followed by binary data.

Waveshare documents automatic packetization, a 960-byte cache, no flow control and a maximum single-packet data size of 240 bytes.

Its packet mode also adds a destination/channel prefix on transmission.

The current wire format has no explicit payload length.

That is a problem when trying to find the end of ciphertext, the authentication tag and any appended RSSI byte.

**Fix**

- Initially disable RSSI output.
- Define explicit, bounded frame lengths.
- Use a resynchronizing binary framing scheme such as COBS if testing demonstrates that the serial byte stream requires it.
- Specify exactly which wrapper bytes count against the module's packet limit.
- Measure what appears on the receiving serial port.
- Test split reads, coalesced reads, corrupted lengths, binary payloads containing command-like sequences and back-to-back transmissions.
- Bound queued writes so the module's cache cannot silently overflow.

Start below the theoretical maximum packet size. Increase it only after confirming actual behaviour.

### P1 — RSSI is diagnostic information, not a link guarantee

The vendor describes an appended hexadecimal RSSI value. Validate its encoding against the exact firmware.

Do not display a guessed negative dBm value simply because a byte is appended.

More importantly, volunteers do not need a radio engineering dashboard.

Show:

> **Main received Court B · 2 seconds ago**

or:

> **3 results waiting to send · Keep scoring**

Leave RSSI, retransmissions and serial errors in a diagnostic panel.

### P1 — Serial discovery can violate the no-CGO requirement

The commonly used `go.bug.st/serial` library is a reasonable candidate for ordinary serial communications.

However, its [USB enumerator documentation](https://pkg.go.dev/go.bug.st/serial/enumerator) explicitly identifies a macOS IOKit dependency requiring cgo.

That is directly relevant to Shinpanda.

| OS | Likely problem | Practical mitigation |
|---|---|---|
| Windows | Dynamic COM numbers, missing driver, busy port, sleep disconnect | Test real non-admin Windows laptops and reconnect by identity |
| macOS | `/dev/cu.*` and `/dev/tty.*` duplicates, cgo enumeration, USB permissions | Prefer callout devices and a pure-Go-compatible discovery path |
| Linux | Serial permissions, ModemManager interference, changing device names | Use stable device metadata where available and verify user access |
| All | Multiple identical adapters, unrelated serial equipment | Restrict probing to plausible devices and offer manual selection |

Never blindly write AT commands to every serial device connected to a volunteer's laptop.

A cross-compiled executable is insufficient evidence. Test the exact adapters on all three OS families with ordinary user accounts.

If a particular USB driver or Linux group membership is required, document that as a hardware prerequisite discovered during rehearsal. It is a real exception to the otherwise excellent install-nothing experience.

---

## 3. The airtime and payload assumptions need correction

### Actual repository measurement

I inspected and recompressed the signed events in [`internal/store/testdata/phase1d-300.json.gz`](internal/store/testdata/phase1d-300.json.gz).

The fixture contains 1,652 events.

Using compact JSON and ordinary gzip compression, I measured:

| Data | Compressed size | Proposed 212-byte payload frames |
|---|---:|---:|
| Full event array | ~255 KB | 1,205 |
| Median competitor registration | 320 B | 2 |
| Median `MatchEnded` | 505 B | 3 |
| `ResultCorrected` | 568 B | 3 |
| Median stage definition | ~2,045 B | 10 |

These measurements use individual one-event arrays for the event rows. The fixture primarily contains paper-result events, so it does not establish the distribution of live individual marks.

The important result is that **the proposed 150–300-byte live event assumption is not a safe capacity-planning baseline**.

Production events may additionally carry request receipts and attribution.

### The advertised 50–90 ms frame time is optimistic

At SF7, BW500, CR4/5, assuming an explicit header, CRC and an eight-symbol preamble, a 240-byte LoRa payload takes approximately **95 ms of radio airtime**.

This excludes any additional proprietary module overhead, buffering, serial transfer, collision avoidance, ACKs and retransmissions. Verify the assumptions using the [Semtech LoRa calculator](https://calculator.semtech.com/).

Consequently:

- A typical fixture result already needs roughly a quarter-second of idealized transmission airtime.
- The full fixture approaches two minutes of uninterrupted idealized airtime to one receiver.
- Sending independent copies to three peers multiplies downlink demand.
- Concurrent activity and intermittent loss will push actual elapsed times higher.

### Star topology still has fan-out costs

**Document line 28** implies there is no doubled airtime.

Consider a Court A result that must reach Main, Court B and Court C.

```text
A → Main
Main → B
Main → C
```

With individual delivery, a three-frame result can require nine data transmissions before ACKs.

A hub-and-spoke design removes routing complexity. It does not eliminate replication costs.

### Recommendation

Keep JSON, gzip and Ed25519 for now.

Prioritize these traffic classes.

1. Authority changes and committed results.
2. Court assignments, corrections and required bracket dependencies.
3. Live marks.
4. Background history reconciliation.
5. Display updates and diagnostics.

Do not transmit clock ticks over LoRa.

Do not use LoRa for the initial tournament snapshot during normal operations.

Do not advertise end-to-end latency until the four-node test produces results.

---

## 4. Wire format and synchronization holes

### The proposed chunk format cannot represent a full tournament transfer

**Document line 97.**

`TotalChunks(1)` permits at most 255 ordinary chunks.

```text
255 × 212 = 54,060 bytes
```

That is far below even the document's estimated snapshot size.

**Fix:** Transfer bounded batches of signed events. Each batch has an independent identifier and size limit. Do not build a monolithic snapshot-fragmentation protocol.

Handle individual oversized events explicitly, including large draw definitions.

### Other mandatory framing decisions

| Failure mode | Concrete fix |
|---|---|
| One-byte magic matches arbitrary ciphertext | Explicit framing and authenticated validation |
| Two-byte stream ID repeats | Scope identifiers to authenticated link sessions and bounded transfer lifetimes |
| Duplicate chunk has different contents | Reject and invalidate that transfer |
| Attacker advertises enormous decompressed output | Limit compressed bytes, decompressed bytes, event count and nesting |
| Incomplete transfers accumulate | Per-peer memory budget, expiry and cancellation |
| Destination header is changed | Authenticate intended sender, recipient, message type and context |
| Lost ACK causes endless resending | Bounded retries followed by ordinary reconciliation |
| One permanently damaged batch blocks the queue | Isolate failed batches and surface a diagnostic |
| Older software sees an unknown event | Explicit protocol/schema compatibility checks before joining |
| Digest exceeds one frame | Support bounded multipart digests or compact negotiated station indices |

### ACK must have a defined meaning

There are at least four different milestones.

1. Serial write completed.
2. Peer received the packet.
3. Peer durably stored and verified the event.
4. Event was accepted into the official tournament projection.

Those are materially different.

The volunteer-facing **Main received** indicator should require durable, authenticated acceptance. An event that arrived but requires authority review deserves a different status.

### There is no existing `Import(events)` implementation matching the design

**Document line 33.**

The relevant existing primitives are:

- [`internal/core/log.go:48–90`](internal/core/log.go#L48-L90) — signature verification, quarantine, duplicate handling and merge.
- [`internal/store/store.go:87–118`](internal/store/store.go#L87-L118) — transactional event persistence.
- [`internal/core/tournament.go:13–45`](internal/core/tournament.go#L13-L45) — replay and projection.

These are good foundations. Phase 3 still needs a transport-independent integration layer governing verification, persistence, trust updates, projection, conflict reporting and acknowledgements.

A particularly important detail is that `Log.Add` checks for an existing event ID before verification. An untrusted quarantined event can already occupy that ID.

Ensure untrusted traffic cannot indefinitely poison legitimate enrollment or exhaust quarantine storage.

### Keep the existing contiguous version vectors

[`internal/core/version.go`](internal/core/version.go) already does something better than the general architecture prose suggests.

It tracks the highest **contiguous** accepted sequence.

That is correct for detecting gaps.

However, a missing early event means `Missing()` can repeatedly offer a long suffix of already-received events.

Use bounded batches and targeted gap repair. Add a cheap periodic history consistency check because two histories with conflicting content under identical event IDs can have equal version vectors.

Never silently resolve an `ErrIDConflict`.

---

## 5. Transport failover and RF contention

### Five seconds of silence does not establish network failure

**Document line 34.**

A healthy LAN can be silent between bouts. A WebSocket can remain apparently connected while its upstream path is broken.

**Fix**

Track authenticated peer liveness and confirmed synchronization progress independently.

Use modest hysteresis when switching preferred transports. Preserve the same outstanding event queue throughout transitions.

LAN recovery should trigger a digest exchange. It should not blindly retransmit every outstanding radio packet.

### LBT is not collision prevention

Two courts can both hear Main while being unable to hear each other.

They can both decide the channel is free and transmit simultaneously.

Additional problems include:

- Three courts finishing at roughly the same time.
- Main transmitting a digest while a court sends a result.
- Three receivers responding to a broadcast simultaneously.
- A returning station demanding the complete backlog.
- Repeated collisions caused by identical retry intervals.

**Fix**

Start with randomized backoff, one outstanding transfer per peer, bounded retransmissions and prioritized queues.

If contention proves significant, test a simple Main-controlled polling schedule before developing complicated collision algorithms.

The bench should measure actual delivery failures. Unless the firmware exposes explicit LBT telemetry, do not claim to measure LBT collisions directly.

### Join-code-derived radio channels are unnecessary trouble

Regenerating a join code must not require an operational tournament to retune existing stations.

It also complicates enrollment while Main is busy serving active courts.

Use a fixed, approved radio profile for the commissioned kit. Treat enrollment and channel selection as independent concerns.

---

## 6. Standby Main is not just another helper

**Document lines 35–36 and 44.**

The existing Main recovery model is considerably more disciplined than the new document implies.

[`internal/core/authority.go:51–86`](internal/core/authority.go#L51-L86) implements authority revisions and a designated standby.

Keep that model.

Only one specifically designated standby should have emergency promotion authority. Ordinary helpers should have no promotion capability.

Additional requirements:

- Show the last durably received result for each court before promotion.
- Identify missing history.
- Ensure radio addresses and authenticated sessions cannot collide with the returning Main.
- Reestablish station trust under the new authority.
- Disable the former Main's administrative controls when it learns of the promotion.
- Flag conflicting structural changes created during a partition.
- Designate a new standby after promotion.

A standby becoming Main cannot magically revoke the operational behaviour of the disconnected original.

Treat promotion as an explicit emergency procedure with a human decision.

---

## 7. Power, battery and clock recovery

The document assumes a spare laptop is continuously synchronized while also proposing that one dongle be moved between laptops.

Those conditions cannot both hold when radio is the only connection.

**Document lines 71–79.**

A spare without a radio or LAN connection is a cold spare. It needs synchronization before becoming operational.

Use distinct readiness labels.

| Status | Meaning |
|---|---|
| Ready to take over | Connected, current history, verified assignment prerequisites |
| Catching up | Some events missing |
| Last synchronized at 10:42 | Offline with known history |
| Paper recovery required | Insufficient verified state |

### The clock is a separate problem

[`web/src/Timer.jsx:22–86`](web/src/Timer.jsx#L22-L86) stores the timekeeper clock in browser `localStorage`.

The event log does not contain a continuously recoverable clock.

Potential failures include:

- Browser process crashes.
- Laptop sleeps during a running clock.
- OS wall time changes.
- Browser storage is unavailable.
- A fresh laptop knows the score but has no reliable remaining-time value.

**Recommendation**

Keep the physical stopwatch as the recovery reference.

On an unexpected takeover, display:

> **Time remaining is unknown. Check with the timekeeper.**

Require an explicit time confirmation. Preserve the encho period and signed marks separately.

Do not invent a distributed clock synchronization subsystem for Phase 3.

---

## 8. What `cmd/lora-bench` should actually prove

The bench CLI is the right idea. Its first purpose should be to invalidate assumptions cheaply.

### Stage A — Hardware characterization

Before tournament protocol work:

- Establish Canadian authorization.
- Inventory all four firmware versions and USB identities.
- Check port permissions on all target OSes.
- Verify configuration persistence through unplugging and power loss.
- Establish the real packet limits and serial framing.
- Test the RSSI suffix.
- Test rapid writes and cache overflow.
- Measure cold attachment and reconnect times.
- Verify operation through the intended USB-C adapters and hubs.

### Stage B — Four-node transport testing

Use fictional payloads representing actual tournament events.

| Test | What it exposes |
|---|---|
| Three simultaneous result submissions | Collision and backoff behaviour |
| Missing middle fragment | Reassembly correctness |
| Lost final ACK | Duplicate handling |
| USB unplug during transmission | Serial recovery |
| Main restart | Session renewal and backlog recovery |
| One court absent for 20 minutes | Catch-up starvation |
| Full tournament seed during normal scoring | Priority inversion |
| Laptop suspend/resume | Port and authentication recovery |
| LAN flapping alongside radio | Duplicate and failover handling |
| Eight-hour continuous operation | Leaks, drift and intermittent failures |

Measure p50, p95, p99 and maximum **durable delivery latency**, bytes transmitted per committed result, retry counts, queue depth, recovery time and final convergence.

Suggested initial engineering targets for the four-node gym test, subject to actual measurements:

- No silently lost committed events.
- No duplicate projected results.
- Ordinary confirmed results reach Main within three seconds at p95.
- Losing any one radio never blocks local scoring.
- Ordinary reconnection requires no application restart.
- Every simulated partition resolves to the same accepted history or an explicit conflict.

Correctness comes before latency.

---

# Part 2 — External TV display design

[Reviewed design](docs/plans/2026-12-16-external-tv-display-design.md)

## 1. The biggest problems are already in the shipped scoreboard

I would fix these before implementing `internal/displaycheck`.

### P0 — The TV can display another court's result

[`internal/session/session.go:714–748`](internal/session/session.go#L714-L748) filters unfinished matches to the local court, but appends completed matches to history without the same court filter.

[`web/src/display.jsx:358–365`](web/src/display.jsx#L358-L365) chooses the last completed bout from the entire returned collection.

Once multiple courts share a tournament log, this creates a plausible failure:

> Court A finishes its bout. Court B finishes five seconds later. Court A's TV switches to Court B's result.

The same issue affects the reporting queue. [`internal/session/board.go:100–120`](internal/session/board.go#L100-L120) has no court identifier in `QueueRow`.

**Fix**

Create an explicit court-scoped public projection.

```text
GET /api/display/{sessionID}/{courtID}
```

The response should include the selected court's:

- Current bout.
- Held result.
- Authorized reporting order.
- Public display names and affiliations.
- Scorecard projection.
- Public warnings.
- Source freshness and revision.

The TV should never reconstruct court membership from a general session history.

---

### P0 — The TV can call an unavailable competitor

[`display.jsx:369–371`](web/src/display.jsx#L369-L371) filters primarily on whether a pairing is complete.

[`display.jsx:536–540`](web/src/display.jsx#L536-L540) labels the first remaining row `NEXT`.

The server already computes `Ready`, `Started` and `Conflict` in [`internal/session/board.go:456–460`](internal/session/board.go#L456-L460).

The TV ignores those distinctions when assigning the next-up label.

Even the idle view falls back to the first upcoming pairing when none are ready.

This can publicly call:

- A withdrawn competitor.
- Someone temporarily away.
- An unresolved bracket feeder.
- A participant awaiting clearance.
- A pairing under correction.
- A bout already started elsewhere.

**Fix**

Let the server explicitly project three different states.

| State | Public wording |
|---|---|
| Organizer-authorized next pairing | **REPORT NOW** |
| Expected subsequent pairing | **ON DECK** |
| Unresolved or held pairing | **AWAITING CONFIRMATION** |

Never promote an unresolved pairing to `NEXT` merely to fill an empty screen.

Never show a private explanation of why a competitor is unavailable.

---

### P0 — Unknown scores can become a fictional 0–0 result

[`cmd/shinpanda/court_api.go:184–190`](cmd/shinpanda/court_api.go#L184-L190) correctly exposes `ScoreKnown`.

[`display.jsx:498`](web/src/display.jsx#L498) displays:

```jsx
points={displayBout[side + 'Points'] || 0}
```

A winner-only paper record can consequently show a large `0–0` alongside a winner badge.

That contradicts the system's commitment to preserving what actually happened.

**Fix**

Use an explicit presentation model.

- Known score → display the recorded score.
- Winner only → display the winner, with score omitted.
- Hantei → display the decision.
- Fusen or kiken → display an appropriate public outcome.
- Corrected or disputed result → display the current authorized status.
- Incomplete marks → never invent missing strikes.

The AJKF ledger should also distinguish unrecorded marks from a genuine zero-point performance.

---

### P0 — A remote TV should never receive the private tournament log

**Document lines 25–27 and 69–70.**

The current `/display` fetches the ordinary session API.

[`cmd/shinpanda/court_api.go:176–208`](cmd/shinpanda/court_api.go#L176-L208) contains information including injury cause, correction history, notes and operator attribution.

The existing same-machine display is already receiving more information than it needs.

A standalone TV receiving the complete replicated log makes this substantially worse.

The established design actually provides a better answer. [`docs/DESIGN.md:158`](docs/DESIGN.md#L158) specifies display subscriptions to derived views.

**Fix**

Reuse the React rendering components while providing a separate, minimized display data contract.

A remote display should receive only the authorized public projection.

Exclude:

- Private injury information.
- Volunteer identities.
- Registration contact information.
- Correction notes.
- Unrelated competitors and sessions.
- Device signing keys.
- Tournament-wide decryption keys.

Give each remote TV a revocable, view-scoped credential.

The TV's read-only property must be enforced by the server.

---

### P0 — A stale scoreboard can look perfectly healthy

**Document line 69.**

The claim of instantaneous 0 ms updates is inaccurate.

The desk sends a notification. The TV subsequently fetches the session data.

See [`app.jsx:866–874`](web/src/app.jsx#L866-L874) and [`display.jsx:294–327`](web/src/display.jsx#L294-L327).

The display can continue showing:

- A previous score.
- A previous winner.
- An outdated reporting order.
- An advancing wall clock.

That last item is particularly dangerous. A moving wall clock makes a frozen scoreboard appear healthy.

The current error message does not establish freshness guarantees.

**Fix**

Track two independent conditions.

1. Is the display communicating with its local server?
2. Is that server receiving current information from the authoritative court?

A remote node can answer HTTP requests successfully for hours while its LoRa link is dead.

Suggested behaviour:

| Condition | Display behaviour |
|---|---|
| Healthy | Normal scoreboard |
| Expected heartbeat missed | Small connection warning |
| Feed materially stale | Prominent **UPDATES DELAYED** with last verified time |
| Prolonged outage | Suppress reporting instructions and show **CHECK WITH COURT DESK** |
| Reconnected | Refresh complete authoritative view before clearing warning |

Use heartbeat freshness, not elapsed time since the last scored point.

An uneventful three-minute bout is perfectly normal.

---

## 2. Browser placement is less reliable than the document suggests

### P1 — `getScreenDetails()` is a progressive enhancement

**Document lines 56–61.**

The Window Management API is useful. It is unsuitable as a deployment guarantee.

The [Chrome Window Management documentation](https://developer.chrome.com/docs/capabilities/web-apis/window-management) requires support detection and permission handling.

Potential failures include:

- Browser support differences.
- Enterprise policies.
- User declining permission.
- Permission revoked after the first use.
- Popup restrictions.
- Operating-system window-placement restrictions.
- Display disconnected between discovery and placement.
- Browser ignoring the requested destination.

A particularly important detail is that [Permissions Policy](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Permissions-Policy/window-management) can cause `screen.isExtended` to return false.

**False does not prove mirroring.**

### Loopback is good. Plain LAN HTTP is different.

[`cmd/shinpanda/main.go:373`](cmd/shinpanda/main.go#L373) binds the server to:

```go
127.0.0.1:0
```

Loopback HTTP is generally considered potentially trustworthy for secure-context browser APIs. Ordinary LAN HTTP addresses generally are not. See [MDN Secure Contexts](https://developer.mozilla.org/en-US/docs/Web/Security/Defenses/Secure_Contexts).

This supports the present local architecture.

There is a less obvious problem, however.

### P1 — The random HTTP port changes the browser origin

Because Shinpanda requests an ephemeral port, restarting the process can change the browser origin.

That affects origin-scoped:

- `localStorage`.
- BroadcastChannel.
- Browser permissions.
- Saved display preferences.
- Stored timekeeper clock state.

For example:

```text
http://127.0.0.1:51234
http://127.0.0.1:53421
```

Those are different origins.

A previously opened TV window also continues polling the old server address.

**Fix**

Move meaningful persistent display settings into Shinpanda's server-managed configuration.

Keep transient browser conveniences in browser storage.

Evaluate a stable preferred loopback port with a safe collision fallback if reliable origin persistence becomes important. Preserve the existing host validation and single-instance protections.

Do not assume permission is requested only once across application restarts.

---

### P1 — One click cannot reliably pay for every browser gesture

The document proposes:

1. Request display permission.
2. Open a popup.
3. Position that popup.
4. Enter fullscreen.

Browser transient activation can expire or be consumed during that sequence. Fullscreen itself requires appropriate activation and can reject the promise. See [MDN transient activation](https://developer.mozilla.org/en-US/docs/Glossary/Transient_activation) and [requestFullscreen](https://developer.mozilla.org/en-US/docs/Web/API/Element/requestFullscreen).

A popup navigating to a new document cannot simply be assumed to inherit a usable fullscreen gesture.

**Recommended UX**

**Open TV display**

- Open the display directly from a volunteer click.
- Attempt placement when the API is available and permitted.
- Display a large **Enter fullscreen** button inside the TV window.
- Allow `F` as a shortcut.
- If placement fails, provide direct dragging instructions.
- If the popup fails, provide an ordinary link to open the display.

If a particular browser handles everything in one click, excellent. Treat it as an optimization.

### P1 — Non-primary does not mean TV

Common gym arrangements:

- The external TV is primary.
- The laptop has an internal display and two external monitors.
- A USB dock exposes an additional virtual display.
- One output drives a projector.
- A volunteer uses a portable monitor for the bracket.
- Two outputs mirror each other while a third is extended.

**Fix**

Prefer a display other than the current desk screen when exactly one candidate exists.

For multiple candidates, provide a simple chooser and an **Identify screens** function.

Use the browser's screen geometry for browser placement. Avoid mixing operating-system pixel coordinates with browser CSS coordinates.

---

## 3. Native display detection is over-engineered for the immediate problem

**Document lines 32–42.**

The design attempts to establish a cross-platform truth about physical display arrangements from three very different operating-system models.

That will absorb significant engineering effort and still produce false positives.

### Windows

[`QueryDisplayConfig`](https://learn.microsoft.com/en-us/windows/desktop/api/winuser/nf-winuser-querydisplayconfig) is the strongest option of the three.

Nevertheless:

- Active display paths can change while buffers are being allocated.
- API calls can return insufficient-buffer or access-denied errors.
- Remote desktop and non-console sessions differ.
- Adapter identity matters when comparing source IDs.
- A mixed clone/extend topology cannot be faithfully represented by the proposed three states.
- Physical display coordinates do not directly match browser CSS coordinates.
- HDR, SDR, scaling and overscan are separate from topology.

Microsoft also defines explicit [clone-group information](https://learn.microsoft.com/en-us/windows/win32/api/wingdi/ns-wingdi-displayconfig_path_source_info).

**Fix**

If native Windows detection earns its place:

- Query active paths with bounded buffer retries.
- Track adapter and source identity together.
- Account for mixed and virtual configurations.
- Return `unknown` or `mixed` where appropriate.
- Measure actual latency instead of promising under 2 ms.
- Use the result for guidance only.

A topology detector cannot establish whether white text is blown out by HDR processing or whether a projector has cropped the score.

### macOS

`system_profiler SPDisplaysDataType -json` is an acceptable diagnostic experiment.

It is a poor synchronous prerequisite for opening a scoreboard.

Problems to test include:

- Cold-start execution time.
- Large display configurations.
- Dock initialization.
- Changing JSON keys and missing mirror information.
- AirPlay.
- Sidecar.
- Sleeping external monitors.
- Restricted execution environments.
- Multiple displays participating in different mirror sets.

Apple provides native mirror-set concepts through [Quartz Display Services](https://developer.apple.com/documentation/CoreGraphics/quartz-display-services), but integrating them cleanly under the current no-CGO constraints adds complexity.

**Fix**

Run `system_profiler` only on demand, asynchronously, with a timeout and bounded output.

Cache diagnostics briefly. Never poll it continuously. A timeout means **Could not check automatically**.

### Linux

The proposed Linux detector is the weakest.

The kernel's [DRM documentation](https://docs.kernel.org/gpu/drm-kms.html) distinguishes connector availability from actual display activation.

Examples:

- An HDMI cable is connected, but the output is disabled.
- The laptop lid is closed.
- The compositor uses fractional scaling.
- The compositor exposes a synthetic XWayland layout.
- A virtual output exists without a physical DRM connector.
- A projector is connected but set to another input.

`xrandr --listmonitors` is useful under suitable X11 configurations. It cannot be treated as a universal description of a Wayland desktop.

**Fix**

Prefer compositor/browser observations and volunteer confirmation.

Return physical-connection information as advisory evidence. Never infer mirroring solely from two connected DRM outputs and a false `isExtended`.

### My recommendation for all three OSes

**Defer `internal/displaycheck` until the manual setup rehearsal demonstrates a need.**

The best initial detector is a visible test card on the intended screen.

```text
             COURT B

       RED         WHITE
        2            1

   Can you see all four corners?

   Is the scoring desk still private?
```

That tests the actual system, including the cable, selected input, projector, browser window and physical viewing position.

A native API cannot establish all of those.

---

## 4. Reject the proposed Windows `SetWindowPos` title fallback

**Document line 63.**

Using the browser window title to locate and reposition an external browser window is fragile.

- Multiple TV windows may have the same title.
- Browser tabs share top-level windows.
- Browser title formatting changes.
- Browser processes can reopen or move windows.
- DPI scaling changes physical coordinates.
- Another window can present the same title.
- A mistaken match could expose the private scorer desk.

This is precisely the kind of clever mechanism that can trap the maintainer into supporting unpredictable behaviour indefinitely.

**Delete this proposed fallback.**

Dragging one window is an excellent fallback.

---

## 5. Live browser synchronization and recovery

### BroadcastChannel should remain an acceleration mechanism

BroadcastChannel requires compatible same-origin browsing contexts and storage partitioning. See [MDN Broadcast Channel API](https://developer.mozilla.org/en-US/docs/Web/API/Broadcast_Channel_API).

It will not synchronize:

- Different browsers.
- Different profiles.
- Different origins.
- A remote laptop.
- A separately partitioned browsing context.

It also provides no durable message replay for sleeping or newly opened tabs.

Keep it for local HDMI responsiveness.

Let the server projection remain authoritative.

### Current polling can regress state

[`display.jsx:250–282`](web/src/display.jsx#L250-L282) starts periodic asynchronous session fetches.

The BroadcastChannel handler also triggers fetches.

Possible sequence:

```text
Request A starts with score 0–0
Request B starts with score 1–0
Request B returns
Request A returns late
TV displays 0–0 again
```

Changing sessions while a previous request is outstanding creates a similar cross-session problem.

**Fix**

- Track session and court identity with every request.
- Cancel obsolete requests.
- Coalesce simultaneous refresh requests.
- Reject obsolete response revisions.
- Refresh immediately on visibility restoration and resume.
- Use request timeouts.
- Avoid fetching the complete session list after every score notification.

For a tiny local display projection, polling plus BroadcastChannel may be entirely sufficient. There is no immediate need to introduce a second real-time networking framework.

### The public countdown can accidentally persist

[`display.jsx:10–25`](web/src/display.jsx#L10-L25) restores `showClock` from saved preferences.

[`display.jsx:188–220`](web/src/display.jsx#L188-L220) permits a URL override and saves the resulting preferences.

A volunteer can enable the timer during a practice session and later reuse that setting during a formal tournament.

This undermines D38.

**Fix**

A formal tournament's public-display policy must take precedence over saved browser preferences and URL parameters.

- Formal event → public countdown unavailable by default.
- Club drill → explicit temporary opt-in.
- New event → reset public timer permission.
- Unknown time state → omit countdown.

There is another bug worth fixing immediately.

- [`Timer.jsx:51–57`](web/src/Timer.jsx#L51-L57) defaults to 120 seconds.
- [`display.jsx:44–49`](web/src/display.jsx#L44-L49) defaults to 180 seconds.

A TV without access to the desk's clock can therefore display an incorrect time even before radio synchronization is considered.

A remote TV should never synthesize remaining time from bout duration.

### Fullscreen failures are silently ignored

[`display.jsx:338–355`](web/src/display.jsx#L338-L355) and [`display.jsx:660–671`](web/src/display.jsx#L660-L671) swallow fullscreen failures.

**Fix**

Handle fullscreen errors explicitly and listen for `fullscreenchange`.

Provide direct recovery guidance:

> **Fullscreen ended. Click here or press F.**

Also ignore repeated keydown events so holding `F` or `P` cannot rapidly toggle the state.

### Screen sleep remains an open failure mode

[`docs/DESIGN.md:494–498`](docs/DESIGN.md#L494-L498) already calls for Screen Wake Lock.

The shipped display does not implement it.

Use the [Screen Wake Lock API](https://developer.mozilla.org/en-US/docs/Web/API/Screen_Wake_Lock_API) where supported.

- Request during presentation.
- Detect release.
- Reacquire when the document becomes visible.
- Release when the presentation ends.
- Show an advisory if unavailable.

A browser wake lock cannot guarantee protection from lid closure, corporate lock policies, battery exhaustion, TV eco mode or HDMI-CEC power behaviour.

Make these part of the physical setup checklist.

---

## 6. HDMI hotplug is a privacy problem

The obvious failure is the scoreboard disappearing.

The worse failure is the private desk appearing on the public screen.

Consider a volunteer unplugging and reconnecting HDMI while the browser's windows are being rearranged by the OS.

The operating system may restore mirroring, move the scoring window or change the primary display.

Junior registration details or injury information could become visible.

**Fix**

- Start setup on a neutral test card containing fictional information.
- Provide a persistent **Privacy screen** action on the desk.
- Keep sensitive information out of the ordinary scoring screen wherever possible.
- Detect topology changes when browser support permits.
- Warn the operator after fullscreen loss or screen rearrangement.
- Provide a one-click **Show Court B again** recovery path.
- Require visual confirmation before declaring a new physical setup ready.

Also include Do Not Disturb and notification suppression in the setup checklist.

Avoid presenting any software assurance that the public screen is private when the application cannot observe the actual TV output.

---

## 7. Kendo etiquette and spectator legibility

### Keep the hidden timer policy

D38 is a strong decision.

I would soften the design's universal claim that public countdowns constitute illegal coaching. The specific governing rules and organizer policy determine that.

The product rationale stands. Public countdowns can encourage sideline time coaching.

For formal events, expose public timing only through an organizer-authorized setting.

Never use the spectator TV as the official timekeeper or as a substitute for shushin instructions.

### `FINAL` should reflect actual authority

[`docs/DESIGN.md:356`](docs/DESIGN.md#L356) allows paper to remain authoritative.

A public `FINAL` banner can imply that a result has been officially certified when the desk has only confirmed its local entry.

I would distinguish:

- **BOUT COMPLETE**
- **RESULT UNDER REVIEW**
- **CONFIRMED RESULT**, when that authority actually exists

Keep the result visible during sonkyo and bow-out. That is excellent.

However, the current clear-result behaviour stores only an in-memory `clearedBoutID`. Reloading the display can resurrect an old result.

[`display.jsx:423–428`](web/src/display.jsx#L423-L428) also still shows the previous result in the idle view after clearing.

Make **Clear result** genuinely clear the result for that presentation.

### Orientation currently applies inconsistently

The active scoreboard respects the selected `leftSide`.

The idle pairing at [`display.jsx:407–418`](web/src/display.jsx#L407-L418) and reporting table at [`display.jsx:525–544`](web/src/display.jsx#L525-L544) hard-code Red before White.

That can confuse competitors when the scoreboard is physically reversed.

Use one explicit orientation policy throughout the TV.

Keep it independent of the desk's viewing direction and independent of actual tasuki assignment.

### Three ledger slots can silently truncate recorded reality

[`display.jsx:68–95`](web/src/display.jsx#L68-L95) renders exactly three positions per side.

The core explicitly permits recording unexpected outcomes.

If the recorded score exceeds the ordinary representation, the TV must retain the truth. Provide a compact overflow treatment or fall back to numeric totals with an appropriate notation.

### `100vw × 100svh` does not guarantee legibility

**Document line 61.**

[`display.css:453–460`](web/src/display.css#L453-L460) and [`display.css:630–636`](web/src/display.css#L630-L636) include overflow clipping.

Potential failures:

- Projector overscan.
- 1366×768 televisions.
- 720p HDMI adapters.
- 4:3 projectors.
- Browser zoom at 125% or 150%.
- Six reporting rows with long names.
- CJK font fallback.
- HDR washing out the gold accents.
- Bright gym lighting.
- White judogi and backgrounds reducing apparent contrast.

**Fix**

1. Provide a selectable safe margin, initially around 5%.
2. Prioritize the court identifier, names, tasuki and score.
3. Reduce reporting rows before reducing important text.
4. Provide a high-glare projector preset.
5. Always encode Red/White with text as well as colour.
6. Verify glyph availability offline for marks, triangles, circles and Japanese characters.
7. Test from the actual waiting area at 10 metres and beyond.
8. Use nafuda names, dojo abbreviations and deterministic disambiguation as specified in [`DESIGN.md:81–88`](docs/DESIGN.md#L81-L88).

The most important usability test is whether a competitor wearing men, standing across the gym, can identify their court and recognize their next pairing.

---

# Part 3 — Creative ideas and missed opportunities

## A. Getting maximum value from the four Waveshare radios

### 1. Run a shadow tournament network

**My favourite use of the first four dongles.**

Keep LAN or paper as the established tournament workflow.

Run LoRa alongside it using fictional identifiers or an appropriately protected test workload.

Record:

- When each event was created.
- When Main received it.
- When other courts received it.
- How long reconciliation took.
- Which physical locations had problems.

At the end of the day produce a simple report.

```text
Court A     183/183 delivered
Court B     175/175 delivered
Court C     169/169 delivered

Longest delay          8.4 seconds
Unresolved results     0
Manual interventions   0
```

Those numbers are illustrative.

This lets the maintainer learn from a real crowded gym without making the competition depend on experimental RF.

### 2. Use the fourth dongle as a venue survey instrument

For a two-court rehearsal:

- Main.
- Court A.
- Court B.
- Roaming test laptop.

Walk the venue before registration.

Check the far end of the gym, spectator seating, behind bleachers, adjacent hall and registration table.

Measure application-level delivery reliability and latency in both directions.

The result should be a useful placement recommendation, not a sophisticated RF heatmap application.

### 3. Radio rescue mode

When the network deteriorates, deliberately reduce synchronization to essential traffic.

```text
Confirmed results
Corrections
Court assignments
Critical missing dependencies
```

Suspend background history and spectator traffic.

A delayed strike animation is inconsequential. A missing semifinal result can stop two courts.

### 4. A paper-friendly reconciliation strip

Give every court a simple status footer.

```text
COURT B

Last result saved here       B-18
Last received by Main        B-17

1 result waiting to send
Keep scoring normally
```

This makes the distributed system understandable without teaching volunteers version vectors or HLCs.

It also gives a runner an immediately useful answer when collecting paper sheets.

### 5. A physical deployment kit

The cheapest reliability improvements may be organizational.

Each dongle kit gets:

- Large physical identifier.
- Matching antenna.
- Short strain-relieved USB extension.
- USB-C adapter.
- Label with tested firmware revision.
- Small card explaining normal lights and recovery.
- Spare cable.

Keep the dongles interchangeable. Do not permanently hard-code Court A into the plastic or firmware.

### 6. Reserve a spare before spending a radio on a TV

For the first real event, I would use:

| Scenario | Allocation |
|---|---|
| Two active courts | Main + A + B + spare |
| Three active courts | Main + A + B + C |
| Club testing | Main + court + standby + roaming test device |

HDMI already gives each scoring laptop a display without consuming radio airtime or additional dongles.

A radio-connected spectator TV should be a later experiment.

---

## B. Making the TV dramatically better

### 1. A court identification and calibration card

One button in Laptop Status.

```text
┌──────────────────────────────────────────────┐
│ +                                          + │
│                                              │
│                  COURT B                     │
│                                              │
│       RED · AKA          WHITE · SHIRO       │
│                                              │
│        田中  MEN  △       KIM  KOTE  ○        │
│                                              │
│          SAMPLE DISPLAY • TEST ONLY           │
│                                              │
│ +                                          + │
└──────────────────────────────────────────────┘
```

Include:

- Four corner markers.
- Thin horizontal and vertical lines.
- Representative long names.
- Sample penalty and point symbols.
- Correct tasuki orientation.
- A large court identifier.
- A small changing test indicator.

One screen can expose incorrect placement, mirroring, overscan, missing glyphs, frozen updates and poor contrast.

### 2. Control the TV from the scoring desk

Volunteers should not need to drag a mouse across a gym-facing TV during competition.

Give the desk four compact controls.

```text
[Show score] [Show calls] [Hold result] [Privacy]
```

Keep visual presentation commands separate from tournament events.

A lost TV command must never affect scoring.

This would deliver more practical value than automatic window positioning.

### 3. Add a competitor-first mode

A waiting competitor generally needs three answers.

- Where am I fighting?
- Who am I fighting?
- Which tasuki do I need?

A call-first layout could emphasize:

```text
COURT C

REPORT NOW

RED                         WHITE
TANAKA K.                   MARTIN
VKC                         UVIC

JUNIOR OPEN · SEMIFINAL 2

ON DECK
CHEN (SFU)  /  SATO (VKC)
```

Keep the match identifier visible even when the row becomes `NEXT`. It should match the printed scoresheet and announcer's reference.

### 4. A calm hall overview

Large hall displays should help people navigate.

| Court | On court | Report now | Status |
|---|---|---|---|
| A | Junior pool 3 | A-14 | In progress |
| B | Senior semifinal | B-22 | Preparing |
| C | Team match | C-09 | In progress |
| D | — | — | Break |

Use the same court identifiers as the physical signs and printed sheets.

Avoid scrolling tickers, rapidly rotating pages and animated transitions that force spectators to wait for useful information.

### 5. A court-move intervention

When a bout moves from Court B to Court D, temporarily show on both displays:

> **B-18 has moved to Court D**

This solves a common real-world problem much more effectively than merely updating the internal schedule.

Require verified information before displaying the move. A stale TV should direct people back to the desk.

### 6. A quiet presentation mode

For formal competition:

- No audio.
- No flashing.
- No countdown.
- No celebratory victory effects.
- No predictive winner labels.
- No private injury explanations.
- Stable Red/White positions.
- Optional minimal score-change highlight.
- Hold the confirmed result until the next court action.

The display should respect the rhythm of the shiai and the authority of the shinpan.

### 7. A volunteer-proof five-minute rehearsal

From Laptop Status, offer **Test court setup**.

1. Display the calibration card.
2. Confirm private desk and public display separation.
3. Confirm Red/White orientation.
4. Award a fictional point.
5. Apply a fictional hansoku.
6. Undo the point.
7. Confirm a sample result.
8. Briefly interrupt the test feed.
9. Verify the stale warning and automatic recovery.

Use fictional data and an isolated presentation state.

This simultaneously trains the volunteer and checks the actual equipment.

---

# Recommended implementation order

The existing roadmap is more conservative than the new proposals, for good reason.

[D19–D21](docs/DECISIONS.md#L80-L87) establish LAN/USB synchronization with exploratory radio. [D43](docs/DECISIONS.md#L162-L164) establishes a simple dragged browser display.

I would retain those decisions until hardware evidence justifies revising them.

| Priority | Work | Acceptance condition |
|---|---|---|
| 1 | Fix public scoreboard correctness | No false calls, invented scores or cross-court results |
| 2 | Add freshness, recovery, wake lock and calibration | Complete the existing eight-hour display gate |
| 3 | Verify Waveshare certification and hardware | Exact approved configuration established |
| 4 | Build isolated `cmd/lora-bench` | Four-node measurements with actual event sizes |
| 5 | Define enrollment, authority generations and durable import | Adversarial replay and recovery tests pass |
| 6 | Implement LAN and signed USB synchronization | Existing six-court convergence gate passes |
| 7 | Implement normal and emergency court handoff | Partition, restart and conflicting-owner tests pass |
| 8 | Add LoRa as a constrained transport | Same convergence properties under radio loss |
| 9 | Add optional browser-assisted TV placement | Manual fallback always available |
| 10 | Revisit radio pairing and standalone radio displays | Demonstrated operational need |

One important correction to the LoRa document is that USB `.ktpack` support is **not currently an existing fallback**. It remains unchecked in [`ROADMAP.md:101–117`](docs/ROADMAP.md#L101-L117).

The two existing roadmap gates are excellent. Keep them.

---

# Final assessment

The proposed designs are closest to success when they rely on the architecture Shinpanda already has.

- Signed immutable records.
- Local durable scoring.
- Explicit human authority.
- Paper recovery.
- Ordinary browser windows.
- Cheap, replaceable peripherals.
- A single application binary.

They become fragile when they promise automatic detection, automatic authority transfer, universally seamless failover or guaranteed browser placement.

**The best possible tournament experience is one where a volunteer can unplug the radio, keep scoring, reconnect later and understand exactly what happened.**

The equivalent TV experience is one where a volunteer can connect HDMI, recognize the correct court immediately, trust what the screen says and recover from a cable interruption without stopping the bout.

Those are the two experiences I would optimize for relentlessly.

---

*Review scope:* I inspected both designs, the relevant repository implementation and the checked-in 300-competitor fixture, and checked vendor, regulatory and browser documentation. The payload sizes are measured. RF timing is modeled. Physical radio performance, Canadian certification and actual multi-monitor behaviour remain unverified. No application code was changed. The repository's required `STATUS.md` handoff update could not be saved because the workspace denied the write approval request.