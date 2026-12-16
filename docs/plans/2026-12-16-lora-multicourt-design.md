# Phase 3 Multi-Court & LoRa Radio Sync Design

**Date:** 2026-12-16  
**Status:** Design agreed — ready for hardware bench testing once the 4 Waveshare SX1262 HF USB dongles arrive.  
**Guiding principle:** Err toward simplicity and reliability over cleverness. Every workflow must make sense to a first-time volunteer in a loud gym and degrade gracefully if radio or Wi-Fi drops.

---

## 1. Hardware Baseline

- **Module:** Waveshare `USB-TO-LoRa-HF` (SX1262, TCXO, 850–930 MHz, ABS case, USB-A, 6 dBi SMA omni antenna).
- **Initial kit:** 4 dongles (1 Head Table + 3 Courts, or 1 Head Table + 2 Courts + 1 Spare/TV).
- **Physical tip:** Use a short 15–30 cm USB extension / USB-C adapter cable per dongle so antennas stand upright and never lever against laptop USB ports. Always attach antennas before plugging into USB.
- **Stateless, interchangeable dongles:** Cryptographic device identity and tournament keys live in the laptop's local Shinpanda data folder — **never** inside the USB dongle. Whenever any Waveshare dongle is plugged in, Shinpanda auto-detects its serial port, probes `AT`, and configures the laptop's saved radio parameters in ~300 ms. Any dongle can replace any other dongle without re-pairing.
- **Radio parameters (North America 915 MHz — Canada ISED RSS-247):**
  - Mode: `AT+MODE=2` (Packet Transfer Mode: 2-byte destination address + 1-byte channel).
  - Modulation: `AT+SF=7`, `AT+BW=2` (500 kHz — wideband DTS compliant under RSS-247 §5.2; ~21.8 kbps raw air rate, ~50–90 ms per 240-byte frame), `AT+CR=1` (4/5).
  - Collision & diagnostics: `AT+LBT=1` (Listen Before Talk), `AT+RSSI=1` (append live dBm per packet).
  - Power: `AT+PWR=12` (10–14 dBm indoors — plenty for a 60 m gym without saturating nearby receivers; configurable up to 22 dBm only if needed across walls).

---

## 2. Topology & Multi-Transport Priority

- **Star (Hub & Spoke) only for v1 — no ad-hoc mesh:**
  - **Head Table (Main)** is the hub (radio address `0x0001`).
  - **Courts / Helpers / TVs** get sequential addresses (`0x0002`, `0x0003`, …) and talk directly to the Head Table.
  - No routing tables, no multi-hop relay loops, no doubled airtime. If a remote court is ever truly out of RF range, existing **USB update packs** (`.ktpack`) are the zero-surprise fallback.
- **Collision & loss handling:**
  - Courts push new signed events immediately using `AT+LBT=1` + small random jitter, expecting a 1-packet ACK (retry with backoff if missed).
  - Head Table sends a quiet periodic **heartbeat/digest** (~5–10 s when idle) carrying its version vector; any peer behind pulls missing events automatically.
- **Automatic transport failover (zero mode switches for volunteers):**
  - LAN WebSocket, LoRa serial, and USB packs all feed the **same idempotent `Import(events)` merge path** (`internal/core`).
  - If LAN is connected, use LAN (keeps 915 MHz airtime free and bulk syncs instant); if LAN is absent or silent for >5 s, LoRa takes over seamlessly.
- **Standby Main promotion:**
  - If the Main laptop fails, a pre-enrolled **Head table (Helper / Standby)** laptop promotes itself to Main in 1 click (`MainChanged`), takes over hub heartbeats, and continues running the event (D32).

---

## 3. Station Roles & Joining Flow

### Plain-language station roles
1. **Head table (Main):** Creates draws, assigns courts, approves joining stations, exports final results.
2. **Head table (Helper / Standby):** Assists with registration/check-in/paper checks, views all courts, and can promote to Main in 1 click.
3. **Timing & scoring:** Assigned to a specific court (`Court A`, `Court B`, `Court C`, `Court D`…) for live scoring, bout clock, and paper entry.
4. **TV display (read-only):** External scoreboard / reporting board (`/display`); never writes events.

### Over-the-air join (primary flow — zero USB required)
1. **Head Table** clicks **Host / Allow joining** → displays a **6-character join code** (Crockford Base32, e.g. `K7M-4PX`, 10-minute TTL).
2. **Joining laptop** plugs in its LoRa dongle (auto-detected — no COM port, baud rate, or frequency setup), clicks **Join event**, and fills in three simple fields:
   - **Station name:** e.g. `Court B` *(placeholder: `e.g. Court A, Court B, Head table 2`)*
   - **Requested role:** `Timing & scoring` (default) / `TV display (read-only)` / `Head table (helper / standby)`
   - **Join code:** `K7M-4PX`
3. Joining laptop derives the 915 MHz channel deterministically from the join code, generates its local Ed25519 keypair + ephemeral X25519 key, sends the join request, and displays a **4-digit check code** (`4821`).
4. **Head Table** shows a clear approval card:
   > **`Court B`** wants to join as **`Timing & scoring`** *(Check: `4821`)*  
   > Role: `[ Timing & scoring ▼ ]` · Court: `[ Court B ▼ ]` *(pre-filled from request; editable by organizer)*  
   > **`[ Approve ]`**  `[ Decline ]`
5. Clicking **Approve** signs the device enrollment (`DeviceEnrolled` + `CourtDeviceChanged`), encrypts the tournament's 256-bit radio key via X25519, assigns a 2-byte radio address, and syncs the event.

### USB stick bootstrap (fast bulk seed & fallback)
- Produces the exact same enrolled trust state via `.shinpanda-enroll` + initial snapshot.
- Especially useful for large 200–300 competitor tournaments (~100–150 KB compressed: **~2 s via USB** vs ~90–120 s per court over LoRa), after which live scoring deltas (~150–300 B, **~60–180 ms**) flow over LoRa all day.

---

## 4. Multi-Laptop Courts (Battery Swaps & Shift Handoffs)

Multiple **Timing & scoring** laptops may be enrolled for the same court (e.g. `Court D (Laptop 1)` and `Court D (Laptop 2)` when there is no power outlet at Court D or volunteers rotate shifts):

- **One Active Scorer per court at a time:** Both laptops stay live-synced, so Laptop 2 always has the current bout, marks, and queue ready.
- **Calm standby bar on the non-active laptop:**
  > *Court D is currently scored on **Court D (Laptop 1)** (synced 2s ago).* **`[ Take over Court D ]`**
- **1-click handoff between bouts (no trip to Head Table):**
  - Clicking **`Take over Court D`** emits a signed `CourtDeviceChanged` event.
  - Laptop 2 immediately becomes the active scorer ready to call the next bout; Laptop 1 automatically switches to read-only *"Court D moved to Laptop 2"* so two volunteers can never double-score.
  - *(Note: Seamless live mid-bout clock handoff is deferred to a future pass — normal battery/shift swaps happen between bouts. In an unexpected mid-bout crash, synced marks are already on Laptop 2 and the volunteer can enter remaining time or use a physical stopwatch.)*
- **Unplugging/moving a single dongle:** If Court D only has one dongle and Laptop 1's battery is dying, unplug the dongle from Laptop 1, plug it into Laptop 2 (Shinpanda reconfigures it in ~300 ms), and click **`Take over Court D`**.
- **Dead-battery / offline crash:** **`Take over Court D`** still works immediately when Laptop 1 is offline, displaying *"Last sync from Laptop 1 was Xs ago"* so the volunteer can check the score against paper. Any late-reconnecting conflicting marks are flagged for review without silently breaking brackets.

---

## 5. Security & Privacy on Open 915 MHz RF

Anyone within 1–5 km with an SX1262 can listen to or transmit on 915 MHz. Because tournaments include youth/junior names and injury (*kiken*) notes:

- **Confidentiality (Application-Layer AEAD):** Encrypt every LoRa frame payload in Go with **ChaCha20-Poly1305** using a per-tournament 256-bit radio key + unique nonces (`srcAddr || frameCounter`). Do not rely on Waveshare's undocumented `AT+KEY` alone.
- **Integrity & Authority:** Every synced event retains its **Ed25519 signature** from an enrolled station key (`internal/core`). Joining laptops can *request* a role, but only the Head Table's signed approval grants authority. Tampered or unenrolled packets are dropped/quarantined.
- **Pairing security:** Never encrypt the permanent radio key directly under the 6-char join code (vulnerable to offline brute-force if sniffed). Use ephemeral **X25519** key exchange authenticated by the **4-digit visual check** on Head Table before clicking Approve.
- **Replay & DoS resilience:** Monotonic per-sender `frameCounter` rejects RF replays; `internal/core` is already idempotent on `(DeviceID, Seq)`. Against physical RF jamming, local-first SQLite + USB packs ensure scoring never stops.

---

## 6. Wire Framing & Build Order

- **Wire format (v1):** Keep **gzipped JSON of existing Ed25519-signed envelopes** (identical to LAN & USB sync — one merge path, zero codec drift), chunked into ≤240-byte LoRa frames:
  `[Magic(1) | VerFlags(1) | Src(2) | FrameCounter(4) | StreamID(2) | ChunkIdx(1) | TotalChunks(1) | Ciphertext(≤212) | Poly1305Tag(16)]`
  *(Compact CBOR/binary wire encoding remains deferred unless real 4-node gym testing shows single-frame optimization is needed.)*
- **Implementation sequence once the 4 dongles arrive:**
  1. **`cmd/lora-bench` (Hardware Bench CLI):** Pure-Go serial auto-detection (`CGO_ENABLED=0`), Waveshare AT configuration (`SF7`, `BW500`, `LBT=1`, `RSSI=1`, `MODE=2`), and a 4-node bench test measuring latency, packet loss, LBT collisions, and RSSI indoors.
  2. **`internal/sync` (Transport-Agnostic Sync Engine):** Shared version-vector exchange + chunked AEAD LoRa transport + LAN WebSocket transport + USB `.ktpack` import/export.
  3. **Enrollment & Head Table UI:** Host/Join screens (station name + requested role + 6-char code + 4-digit check), Stations dashboard with live RSSI/last-seen status, court work assignment, and 1-click **`Take over Court`** handoff.
