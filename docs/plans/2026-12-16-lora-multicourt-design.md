# Phase 3 Multi-Court & LoRa Radio Sync Design

**Date:** 2026-12-16 *(revised after Codex `gpt-6.3-astra` Devil's Advocate review — see [2026-12-16-codex-astra-da-review.md](2026-12-16-codex-astra-da-review.md))*  
**Status:** Design revised — hardware certification & `cmd/lora-bench` characterization must pass before building tournament radio sync.  
**Guiding principle:** Err toward simplicity and reliability over cleverness. LAN + signed USB packs remain the Phase 3 baseline (D19–D21); LoRa is built as an incremental constrained transport over the same verified sync engine.

---

## 1. Hardware Baseline & Mandatory First Check (Canadian Compliance)

- **Ordered kit:** 4 × Waveshare `USB-TO-LoRa-HF` (SX1262, TCXO, 850–930 MHz, ABS case, USB-A, 6 dBi SMA antenna).
- **Mandatory Gate 0 — ISED RSS-247 Issue 4 verification:**
  - Setting `AT+BW=2` (500 kHz) alone does **not** establish Canadian compliance. Under ISED RSS-247 Issue 4 §6.3, DTS devices must satisfy measured 6 dB bandwidth ≥ 500 kHz, conducted PSD ≤ 8 dBm/3 kHz, EIRP ≤ 4 W (including the 6 dBi antenna), unwanted emissions, and Category I equipment certification.
  - Before any tournament deployment: obtain the exact ISED certification number / HVIN for the received SKU from Waveshare, verify it against the Canadian Radio Equipment List (REL), and lock Shinpanda to the approved Canadian channel/power/modulation profile. Never expose unrestricted frequency/power sliders to volunteers.
- **Physical kit hygiene:** Label each physical dongle with a number and tested firmware version, attach antennas before USB power, and use short 15–30 cm USB-A extension / USB-C adapter pigtails so antennas stand upright without stressing laptop ports. Discourage pressing the dongle's multifunction reset/DFU button.
- **Dongles are interchangeable spares, NOT stateless:**
  - Cryptographic identity and tournament keys live on the laptop (never in the dongle).
  - However, each Waveshare dongle holds mutable flash settings — and its **factory default is Channel 18 (868 MHz, EU band) in transparent mode**.
  - Shinpanda must treat any newly attached serial port as unknown-state and run a strict state machine (`Disconnected → Port identified → +++\r\n config mode → Firmware & profile verified → Data mode → Authenticated peer reachable`), failing closed if any step is uncertain. Never transmit blindly on an unverified port.
- **Pure-Go (`CGO_ENABLED=0`) serial caution:**
  - `go.bug.st/serial/enumerator` requires cgo/IOKit on macOS. Use pure-Go port discovery (macOS `/dev/cu.*`, Linux `/dev/serial/by-id` + permissions check, Windows COM registry/SetupAPI) with explicit manual port selection fallback, and test on real non-admin Windows, macOS, and Pop!_OS laptops. Never blindly probe unrelated serial peripherals with `AT` commands.

---

## 2. Topology, Bandwidth Reality & Multi-Transport Coordination

- **Star (Hub & Spoke) only for v1 — no ad-hoc mesh:**
  - **Head Table (Main)** is the hub (`0x0001`). Courts/helpers talk only to Main.
  - Note: Hub-and-spoke removes routing complexity, **not** downlink fan-out (a 3-frame Court A result relayed individually to B and C costs 9 data frames + ACKs).
- **Measured payload sizes (from `internal/store/testdata/phase1d-300.json.gz`, 1,652 signed events):**
  - Full 300-competitor event gzipped JSON: **~255 KB** (~1,205 frames at 212 B payload).
  - Median `MatchEnded`: **505 B** (3 frames). Median `ResultCorrected`: **568 B** (3 frames). Median competitor registration: **320 B** (2 frames). Median stage draw: **~2,045 B** (10 frames).
  - Idealized single 240-byte LoRa air frame at SF7/BW500/CR4/5 ≈ **95 ms** before module buffering, LBT, serial transfer, ACKs, or retries.
  - **Operational consequence:** Never use LoRa for the initial bulk tournament seed during normal setup — seed via LAN or USB `.ktpack` first, then run LoRa for live deltas. Never transmit bout clock ticks over LoRa.
- **Traffic priority queues & Radio Rescue Mode:**
  1. Authority changes (`MainChanged`, `CourtDeviceChanged`) and confirmed results.
  2. Court assignments, corrections, and bracket dependencies.
  3. Live marks.
  4. Background history reconciliation.
  5. Diagnostics.
  - Under RF degradation, **Radio Rescue Mode** suspends tiers 3–5 so confirmed results, corrections, and court moves never stall behind cosmetic traffic.
- **Contention & failover hygiene:**
  - Hardware `AT+LBT=1` reduces (does not eliminate — hidden nodes exist!) collisions. Use randomized backoff, one outstanding transfer per peer, bounded retries, and Main-driven polling if bench tests show contention.
  - Do **not** infer LAN failure from 5 seconds of silence; track authenticated peer liveness and confirmed sync progress independently with hysteresis, and use a version-vector digest exchange on LAN recovery instead of replaying radio queues.
  - Note: Signed USB `.ktpack` export/import is part of the Phase 3 sync deliverable (`ROADMAP.md`), not yet implemented in Phase 2 — build it alongside the shared `internal/sync` layer.

---

## 3. Station Roles, Enrollment & Authorization Matrix

### Plain-language station roles (enforced in `internal/core` replay, not just React UI)
| Capability | Main | Designated Standby | Helper | Active Court | Spare Court | Remote TV |
| --- | :---: | :---: | :---: | :---: | :---: | :---: |
| Enroll / revoke stations | Yes | No | No | No | No | No |
| Reassign court ownership | Yes | No | No | Request | Request | No |
| Record court scores/results | Existing rules | No | No | Own court only | No | No |
| Register / check in | Yes | Yes | Explicit grant | Existing policy | No | No |
| Emergency promote to Main | — | Yes (1 designated) | No | No | No | No |
| Receive full private tournament log | Yes | Yes | As authorized | As authorized | As authorized | **No** (public projection only) |

- **Enrollment in v1: USB (`.shinpanda-enroll`) and authenticated LAN first; defer over-the-air LoRa pairing until ordinary sync is proven.**
  - Enrollment binds: tournament ID, bootstrap trust root, station Ed25519 public key, station `DeviceID`, friendly station name (e.g. `Court B`, `Head table 2`), assigned role/court, and authorization revision.
  - The joining laptop pre-fills its **station name** and **requested role** (`Timing & scoring`, `TV display (read-only)`, `Head table (helper)`), so the Head Table approves in 1 click while retaining final signed authority to adjust role/court.
  - If over-the-air radio pairing is added later, use a fixed commissioned RF channel (never tie channel selection to rotating join codes) and a proper transcript-bound PAKE (e.g. SPAKE2, RFC 9382) with key confirmation and explicit matching check code on both screens *after* both sides contribute.

---

## 4. Multi-Laptop Courts (Battery Swaps & Shift Handoffs)

Multiple **Timing & scoring** laptops can be enrolled for the same court (e.g. `Court D (Laptop 1)` and `Court D (Laptop 2)` when there is no power at Court D), respecting `internal/core`'s Main-authority model:

- **Explicit assignment generations (fixing the ABA bug):** Extend `CourtDeviceChanged` with a monotonic court assignment generation and expected previous assignment reference; bind court scoring events to the assignment generation under which they were recorded so `L1 → L2 → L1` cannot confuse delayed events.
- **Normal between-bout handoff (no walk to Head Table):**
  1. Laptop 1 finishes and confirms the current bout, then clicks **Hand over Court D** (immediately locking local scoring).
  2. Main receives Laptop 1's final committed events + handoff request and signs the new `CourtDeviceChanged` generation for Laptop 2.
  3. Laptop 2 receives the signed reassignment + preceding history and displays **You are scoring Court D**.
- **Emergency handoff (Laptop 1 dies / battery gone):**
  - **No unrestricted offline takeover** (an unreachable Laptop 1 cannot be locked remotely and would cause silent double-scoring).
  - Main explicitly authorizes replacement to Laptop 2 after showing the last durably received bout from Laptop 1 so the volunteer verifies against the paper sheet.
  - If Main is also unreachable, continue on paper or isolated local capture for later human reconciliation.
- **Honest readiness labels (including single-dongle cold spares):**
  - `Ready to take over` (connected + caught up) · `Catching up` · `Last synced at HH:MM` (offline cold spare) · `Paper recovery required`.
- **Clock on unexpected mid-bout swap:** Do not sync timer ticks over LoRa. If a takeover happens mid-bout, show *"Time remaining unknown — check with timekeeper"* and require explicit confirmation while preserving synced marks and Encho period.

---

## 5. Security, Framing & Durable Sync Semantics

- **Per-station directional session keys (no tournament-wide shared radio key):**
  - Star topology makes this clean: Main establishes an authenticated link session with each station using fresh directional **AES-256-GCM** keys (Go stdlib `crypto/aes` + `crypto/cipher`, full 16-byte tag, zero external crypto dependencies, `CGO_ENABLED=0` — chosen over ChaCha20-Poly1305 to avoid third-party dependencies while retaining all session lifecycle guarantees). Keys are derived per session via an Ed25519-authenticated ephemeral **X25519** (`crypto/ecdh`) handshake + **HKDF-SHA256** (`c2mKey`, `m2cKey`), with a 96-bit session-scoped monotonic nonce and full metadata AAD. Sessions are never persisted or resumed: every boot, restore, replacement, promotion, or counter exhaustion forces a fresh X25519 rekey so restored backups can never reuse a nonce.
  - Every tournament event keeps its **Ed25519 signature** end-to-end.
- **Bounded replay window:** Track a sliding replay window per authenticated link session (authenticating before advancing window state) so out-of-order frames (`100 → 102 → 101`) are accepted instead of dropped.
- **Serial & batch framing (fixing the 54 KB limit and stream boundaries):**
  - Disable Waveshare RSSI suffix initially (validate exact encoding in `cmd/lora-bench` before ever enabling).
  - Transfer **bounded event batches** (never one monolithic 255 KB transfer with a 1-byte chunk counter), with explicit frame lengths + COBS resynchronization on the serial stream, bounded write queues (avoiding 960 B cache overflow), and strict compressed/decompressed size caps (zip-bomb protection).
- **Clear ACK meaning & volunteer-friendly status:**
  - Separate transport receipt from durable verified persistence on Main.
  - Show volunteers a plain paper-reconciliation footer instead of raw dBm gauges:
    > **Court B · Last saved here: B-18 · Last received by Main: B-17 · 1 waiting to send — keep scoring**
  - Keep RSSI, retries, and serial counters inside a diagnostic drawer.
- **Quarantine safety & gap repair:** Guard `Log.Add` against untrusted quarantine ID-poisoning/storage exhaustion; use `internal/core/version.go` contiguous vectors with bounded targeted gap repair and periodic history digest checks (never silently resolve `ErrIDConflict`).

---

## 6. Build & Validation Sequence

1. **Gate 0 — Hardware & ISED certification check:** Verify exact Waveshare SKU certification on Canadian REL and inspect factory firmware/defaults.
2. **`cmd/lora-bench` (Stage A + B):**
   - Stage A: firmware/USB IDs, non-admin OS port permissions (Windows/macOS/Linux), `+++` config persistence, real packet/cache limits, RSSI suffix format, USB-C adapter stability.
   - Stage B: 4-node tests with real fixture-sized payloads (3 simultaneous results, missing middle chunk, lost ACK, USB unplug mid-TX, Main restart, 20-min partition catch-up, 8-hour soak). Target: 0 silent drops, 0 duplicate projections, p95 durable result delivery < 3 s.
3. **Core authority + `internal/sync` (LAN + signed USB `.ktpack` first):** Implement `DeviceEnrolled` projection, authorization matrix, court assignment generations, durable `Import`, and pass the Phase 3 6-court convergence gate over LAN/USB.
4. **Shadow LoRa tournament run:** Run all 4 LoRa dongles alongside LAN/paper at a real club day/taikai (generating an end-of-day delivery & latency report, plus using the 4th dongle for pre-event venue walk-testing) before making LoRa a live tournament transport.
