<p align="center">
  <img src="docs/design-drafts/branding/shinpanda.png" alt="Shinpanda referee panda holding red and white flags" width="156">
</p>

<h1 align="center">Shinpanda</h1>

<p align="center">
  <strong>Offline-first kendo tournament software that fails like paper.</strong><br>
  Single portable executable · Signed append-only event log · LAN, USB, and 915 MHz LoRa multi-court sync
</p>

<p align="center">
  <a href="https://github.com/kevin-buckham/shinpanda/releases"><img alt="Download Releases" src="https://img.shields.io/badge/Download%20Releases-macOS%20%C2%B7%20Windows%20%C2%B7%20Linux-165a45?style=for-the-badge"></a>
  <a href="docs/VENUE-GUIDE.md"><img alt="Venue Quick-Start Guide" src="https://img.shields.io/badge/Venue%20Guide-LAN%20%C2%B7%20USB%20%C2%B7%20LoRa-285449?style=for-the-badge"></a>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-285449"></a>
  <img alt="Go 1.27+" src="https://img.shields.io/badge/Go-1.27%2B-00ADD8">
  <img alt="Pure Go · CGO_ENABLED=0" src="https://img.shields.io/badge/CGO__ENABLED-0-285449">
  <img alt="Status: Phases 1–5 + LoRa" src="https://img.shields.io/badge/status-Phases%201%E2%80%935%20%2B%20915%20MHz%20LoRa-165a45">
</p>

---

Real kendo tournaments (*taikai*) run in noisy gyms with flaky Wi-Fi, volunteer personal laptops, paper scoresheets as the official record, and table helpers who may be brand new to the software.

**Shinpanda** is designed from the ground up for those conditions. It ships as **one zero-install executable** per OS (Windows, macOS, Linux) that serves an embedded React UI to the laptop's existing browser and stores every action in an **Ed25519-signed, append-only SQLite event log**. Courts stay synchronized over **mutual-TLS 1.3 LAN**, **signed USB update packs (`.ktpack`)**, or **encrypted 915 MHz Waveshare SX1262 LoRa radios** when a gym has no Wi-Fi at all. No central cloud server, no internet dependency, and no dropped connection or dead laptop ever stops a court.

> **New to running an event?** Read the 1-page **[Venue & Demo Quick-Start Guide](docs/VENUE-GUIDE.md)** for step-by-step checklists covering single-laptop club sessions, LAN multi-court pairing, 915 MHz LoRa demos, and paired Lobby TVs.

---

## Screen Tour

> Every screenshot below is captured directly from the live compiled Shinpanda binary (`cmd/shinpanda`) using fictional competitors and scores. *(Early standalone browser-only UI prototypes from initial design exploration are also archived on [GitHub Pages](https://kevin-buckham.github.io/shinpanda/), without the Go/SQLite backend, Floor Board, or sync.)*

### External Court & Hall TVs (`/display`)
Designed to be read in a two-second glance from across a gym—with nafuda names large, compact duplicate disambiguators (`#1` / dojo), circled opening ippon (`◯`), `△` hansoku, `BOUT COMPLETE` hold, auto-paginated 720p **Brackets & Pools**, **Results & Awards**, **Hall Overview**, persistent Standby privacy screen, and the bout countdown kept at the desk (locked off in formal tournaments).

| Score-first Court TV (`Big score`) | Call-first Court TV (`Big call list`) |
| :---: | :---: |
| ![Live Court TV in Big score mode showing a 1–1 live bout with circled M, D, hansoku triangle, and compact two-row On deck strip](docs/screenshots/tv-score-live.png) | ![Live Court TV in Big call list mode showing REPORT NOW, ON DECK, and Consolation reporting order above the live scoreboard](docs/screenshots/tv-call-list.png) |
| *Unobstructed 720p/1080p scoreboard + compact On deck* | *High-contrast reporting order for busy waiting areas* |

### Head-Table Floor Board & Multi-Court Hall Overview
Head Table oversees every court at once with live scores, remaining counts, estimated finish times, non-blocking **Move bouts**, **Recover live bout**, **Fast Paper Check**, **Awards** (including optional *Kantosho* Spirit awards), and **4-digit TLS paired Lobby TVs**.

| Head-Table Floor Board (`Courts`, `Paper check`, `Awards`, `Displays`) | Multi-Court Lobby TV (`Hall Overview`) |
| :---: | :---: |
| ![Head-Table Floor Board showing 3 courts with live scores, estimated finish times, Move bouts, Recover live bout, and Paper check tabs](docs/screenshots/floor-board.png) | ![Hall Overview TV showing Courts A, B, and C live with scores, On deck pairings, and recent court-move callouts](docs/screenshots/tv-hall-overview.png) |
| *Live oversight, bout transfers, and estimated court finish times* | *Read-only Lobby TV paired via 4-digit code over TLS 1.3* |

### At the Court Desk (Aizome Dark & Washi Light)
During a live bout, Shinpanda automatically switches to compact **Court focus mode** so the clock (`Space` to start/stop), both competitors, all four ippon targets, hansoku, clickable mark chips (`torikeshi` / target edit), and Undo fit on a 13" laptop screen with zero scrolling.

| Live Court Desk (Aizome Dark) | Live Court Desk (Washi & Aizome Light) |
| :---: | :---: |
| ![Live Court desk in Aizome dark mode showing 1–1 score, timer, Men/Kote/Do/Tsuki and Hansoku buttons, and recorded mark chips](docs/screenshots/court-live-dark.png) | ![Live Court desk in Washi light mode showing high-contrast Red and White scoring panels, timer bar, and one-click Undo](docs/screenshots/court-live-light.png) |
| *Compact 13" laptop focus layout — zero scrolling* | *High-contrast light mode for bright gym floors* |

### Multi-Court Sync (LAN, USB, & 915 MHz LoRa) + Official Paper Loop
Enroll courts with a **6-character LAN code + 6-digit SAS check** or a single **`.shinpanda-enroll` USB file**, carry signed `.ktpack` sticks when Wi-Fi is absent, or connect **Waveshare `USB-TO-LoRa-HF` (SX1262)** dongles for encrypted 915 MHz Canadian ISM radio sync. Paste spreadsheets (`Name, Dojo, Division`) or import `.csv`/`.tsv`, then print blank court sheets with immutable match codes (`J-1`, `A-1`).

| Sync & Stations (LAN, USB, & 915 MHz LoRa Radio) | Printable Blank Court Scoresheet |
| :---: | :---: |
| ![Sync & Stations panel showing LAN Multi-Court Sync and 915 MHz Canadian ISM LoRa Radio Sync controls](docs/screenshots/sync-lora.png) | ![Printable blank court scoresheet with immutable match codes J-1 to J-6, mark legend, draw revision stamp, and referee sign-off lines](docs/screenshots/blank-court-sheet.png) |
| *LAN hub, `.shinpanda-enroll` USB invites, and live 915 MHz LoRa sync* | *Official paper record with shared match codes & draw rev* |

<details>
<summary>More screenshots: Multi-column CSV/TSV roster import</summary>

![Multi-column roster paste and CSV import showing live Name/Dojo/Division preview table and duplicate-name alerts](docs/screenshots/roster-csv-import.png)

</details>

---

## Why Shinpanda?

- **Fails like paper:** Every court laptop holds the full event log. If Wi-Fi drops, courts keep scoring and sync later over LAN, via signed `.ktpack` files on a USB stick, or over an encrypted 915 MHz LoRa radio link.
- **Nothing is overwritten:** Every registration, draw, strike, penalty, court move, and paper correction is an append-only Ed25519-signed event ordered with Hybrid Logical Clocks (HLC). Corrections supersede prior revisions while preserving the full audit history.
- **Safe multi-court ownership:** Per-match `OwnerGeneration` tracking defeats split-brain and `A→B→A` moves. Unstarted transfers auto-ack calmly without interrupting scorers; forced takeovers preserve in-progress live scorecards and route late offline results to Head Table's **Review Inbox** for canonical 1-click adoption.
- **Record reality, never block:** Tournament rules guide the UI, but never prevent recording what the *shinpan* (referees) actually decided. Out-of-rules outcomes are recorded and flagged for human review.
- **Built for real kendo rules:**
  - **Scoring:** Ippon (`M / K / D / T` or kana `メ / コ / ド / ツ`), *hansoku* (`△`, two = opponent ippon), *torikeshi*, *encho*, *hantei*, *hikiwake*, *fusen*, and *kiken* (with injury cause and medical clearance holds).
  - **Formats:** Pools / round robin with configurable tiebreak chains & playoffs, single elimination with byes & dojo separation, first-loss consolation interleaved in reporting order, fixed-order club training, and core **point-match** & **kachinuki** team encounters with *daihyosen*.
  - **Real-world chaos:** Late arrivals (join pool, open bye, play-in, consolation, friendly), withdrawals, unavailable competitors, optional *Kantosho* Spirit awards, and international names (explicit *nafuda* names; never assuming Western given/family splits).
- **Install nothing:** Pure Go (`CGO_ENABLED=0`) + embedded React UI + pure-Go SQLite (`modernc.org/sqlite` in WAL mode). Cross-compiles for Windows, macOS, and Linux from one machine—no installer, no runtime, no admin rights needed on court laptops.

---

## Architecture at a Glance

```mermaid
flowchart LR
    UI["Embedded React UI (Desk, Floor Board, Sync, /display TV)"]
    HTTP["Local Go HTTP Server (127.0.0.1 loopback)"]
    CORE["Pure Deterministic Core (internal/core · Protocol v3)"]
    STORE["SQLite WAL Event Store (Ed25519 + HLC + Quarantine + Backups)"]
    LAN["LAN Sync & Display TLS 1.3 (internal/sync · mDNS · .ktpack)"]
    LORA["915 MHz LoRa Radio Star Sync (internal/lora · SX1262 · AES-GCM)"]
    EXPORT["Pure-Go Export (internal/export · .xlsx · .csv · Print)"]

    UI <--> HTTP
    HTTP <--> CORE
    CORE <--> STORE
    STORE <--> LAN
    STORE <--> LORA
    CORE --> EXPORT
```

- **`internal/core`** — Pure domain model, canonical event types, Protocol v2/v3 authority cutoffs & per-match `OwnerGeneration`, canonical Review Inbox reconstruction, deterministic seeded draws, and pool/bracket/team derivations (zero I/O, zero `time.Now()`, zero goroutines).
- **`internal/store`** — Pure-Go SQLite (WAL) append-only store with trigger-validated bout projections, atomic checked writes (`WriteBatchChecked`), quarantine & persistent forked-device isolation, and crash-safe `VACUUM INTO` backups.
- **`internal/session`** — Session catalog, multi-court Floor Board oversight, transactional auto-ack court transfers, LAN/USB/LoRa sync lifecycle, and plain-English error classification.
- **`internal/sync`** — Opt-in mutual-TLS 1.3 LAN hub/client sync, commit-then-reveal 6-digit SAS pairing, pure-Go mDNS discovery, signed `.ktpack` v2 & `.shinpanda-enroll` USB files, on-demand removable-drive scanning, and the ECDSA P-256 TLS 1.3 Display LAN Server (4-digit TV pairing + server-enforced Privacy mode).
- **`internal/lora`** — Pure-Go (`CGO_ENABLED=0`) raw `115200 8N1` serial drivers with fail-closed CH343 (`VID 0x1A86 / PID 0x55D3`) discovery on macOS, Linux, and Windows; Waveshare `Ver1.2` Canadian 915 MHz AT configuration; COBS+CRC16 framing; X25519 + Ed25519 + HKDF-SHA256 + AES-256-GCM star transport; and Radio Rescue Mode.
- **`internal/export`** — Zero-dependency pure-Go `.xlsx` workbooks, formula-safe UTF-8 BOM `.csv`, persisted custom export templates, and print-friendly HTML sheets.
- **`cmd/shinpanda`** & **`cmd/lora-bench`** — Main desktop/venue binary (embedded React UI + optional startup check) and standalone 915 MHz LoRa RF probe/benchmark CLI.

---

## Roadmap & Current Progress

| Phase | Focus | Status |
| :--- | :--- | :--- |
| **Phase 1** | Core signed event log, draws, brackets, pools, team encounters, late arrivals, 300-competitor / 1,652-event replay & convergence gate | **Complete** |
| **Phase 2** | Single-laptop club desk (Whiteboard & Taikai modes, CSV/TSV roster import, Practice Mode, blank court sheets, `.xlsx` / `.csv` / Print-PDF export, rolling backups) | **Software complete** *(club paper trial pending)* |
| **Phase 3** | Multi-court LAN (mutual-TLS 1.3 + 6-digit SAS), USB (`.shinpanda-enroll` / `.ktpack`), Standby Main promotion, Whiteboard *Attach later*, **915 MHz Waveshare SX1262 LoRa radio sync** | **Gate passed** *(live 2-machine 915 MHz RF verified; Windows signing & laptop checklist pending)* |
| **Phase 4** | Multi-layout `/display` TVs (Court Score/Call, Hall Overview, auto-paginated 720p Brackets & Pools, Results & Awards, Announcements, 4-digit TLS 1.3 pairing) | **Software complete** *(automated soak passed; 8h venue soak pending)* |
| **Phase 5** | Head-table **Floor Board**, `OwnerGeneration` live court moves & Force recovery, Review Inbox canonical adoption, Fast Paper Check (`A-12`), Awards + *Kantosho* Spirit award, export templates | **Software complete** *(3-court race gate passed; club shadow run pending)* |
| **Phase 6–7** | Formal team divisions UI, manual competitor seeding UI, shinpan rotation, bracket posters & certificates, TV kiosk apps, French/Japanese i18n, primary electronic record | **Next** |

---

## Quick Start

### Option 1: Download a prebuilt binary
Grab the latest single-file executable (`shinpanda-*` and optional `lora-bench-*`) from **[GitHub Releases](https://github.com/kevin-buckham/shinpanda/releases)** and verify with `SHA256SUMS.txt`.

### Option 2: Run from source (requires Go 1.27.1+)
```sh
go run ./cmd/shinpanda
```

This starts a local loopback server on `http://127.0.0.1:41905` (with `:0` fallback), runs a fast non-blocking startup check, and opens your browser. Pass custom paths or run headless with:

```sh
go run ./cmd/shinpanda -data-dir ./tournament-data -config ./settings.json -no-browser
```

### Multi-court LAN, USB, & 915 MHz LoRa setup
See **[docs/VENUE-GUIDE.md](docs/VENUE-GUIDE.md)** for full step-by-step instructions. To test two **Waveshare `USB-TO-LoRa-HF` (SX1262)** dongles over 915 MHz RF before an event:

```sh
# Laptop 1 (Hub):
go run ./cmd/lora-bench -role hub -channel 65 -power 14 -verify-profile

# Laptop 2 (Peer):
go run ./cmd/lora-bench -role peer -channel 65 -power 14 -verify-profile -count 10
```

### Test & Cross-Compile
```sh
go vet ./...
go test -race ./...

# Zero-cgo cross-builds from any OS
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/shinpanda ./cmd/lora-bench
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/shinpanda ./cmd/lora-bench
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/shinpanda ./cmd/lora-bench
```

Frontend assets are pre-bundled and embedded into the Go binary via `go:embed`. When modifying `web/src/`, rebuild and test with:

```sh
cd web && npm ci && npm test && npm run build
```

---

## Documentation

| Document | Purpose |
| :--- | :--- |
| [docs/VENUE-GUIDE.md](docs/VENUE-GUIDE.md) | Practical step-by-step guide for club practice, LAN/USB/LoRa multi-court setup, and Court/Lobby TVs |
| [docs/DESIGN.md](docs/DESIGN.md) | Full system architecture, data model, sync & LoRa protocols, kendo rules, and failure modes |
| [docs/DECISIONS.md](docs/DECISIONS.md) | Settled design decisions (`D1`–`D47`) and rejected alternatives |
| [docs/ROADMAP.md](docs/ROADMAP.md) | Phased feature checklists and human-tested release gates |
| [docs/STATUS.md](docs/STATUS.md) | Current implementation status, measurements, and next steps |
| [docs/GLOSSARY.md](docs/GLOSSARY.md) | Kendo terminology and project vocabulary |
| [Early Design Prototypes](https://kevin-buckham.github.io/shinpanda/) | Archived Nov/Dec static HTML mockups ([Whiteboard draft](https://kevin-buckham.github.io/shinpanda/whiteboard.html), browser-only — see Releases for the live app) |

Licensed under the [Apache License 2.0](LICENSE).
