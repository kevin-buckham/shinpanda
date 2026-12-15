<p align="center">
  <img src="docs/design-drafts/branding/shinpanda.png" alt="Shinpanda referee panda holding red and white flags" width="156">
</p>

<h1 align="center">Shinpanda</h1>

<p align="center">
  <strong>Offline-first kendo tournament software that fails like paper.</strong><br>
  Single portable executable · Signed append-only event log · Built for real gym floors and volunteer laptops
</p>

<p align="center">
  <a href="https://kevin-buckham.github.io/shinpanda/"><img alt="Try Live UI Preview" src="https://img.shields.io/badge/Live%20UI%20Preview-Open%20in%20Browser-165a45?style=for-the-badge"></a>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-285449"></a>
  <img alt="Go 1.27+" src="https://img.shields.io/badge/Go-1.27%2B-00ADD8">
  <img alt="Pure Go · CGO_ENABLED=0" src="https://img.shields.io/badge/CGO__ENABLED-0-285449">
  <img alt="Status: Phase 2" src="https://img.shields.io/badge/status-Phase%202%20(Club%20Desk)-b86b1b">
</p>

---

Real kendo tournaments (*taikai*) run in noisy gyms with flaky Wi-Fi, volunteer personal laptops, paper scoresheets as the official record, and table helpers who may be brand new to the software.

**Shinpanda** is designed from the ground up for those conditions. It ships as **one zero-install executable** per OS (Windows, macOS, Linux) that serves an embedded React UI to the laptop's existing browser and stores every action in an **Ed25519-signed, append-only SQLite event log**. No central server, no internet dependency, and no dropped connection or dead laptop ever stops a court.

---

## Screen Tour

> **[Try the interactive UI preview in your browser →](https://kevin-buckham.github.io/shinpanda/)** (no install required; fictional competitors and scores). The embedded single-laptop club desk runs on the verified SQLite event store today, with the court UX refresh and multi-court sync next on the [roadmap](docs/ROADMAP.md).

### On the Court TV
Designed to be read in a two-second glance from the waiting area—with nafuda names large, dojo codes beside every competitor, circled first ippon, `△` hansoku underneath, `×` reserved strictly for confirmed draws, and the bout countdown kept at the timekeeper's desk (never shown to spectators).

| [Score-first Court TV](https://kevin-buckham.github.io/shinpanda/court-tv.html?layout=score) | [Call-first Court TV](https://kevin-buckham.github.io/shinpanda/court-tv.html?layout=call) |
| :---: | :---: |
| ![Court TV score-first layout showing Mara Chen (UVIC) vs Emi Kato (RNB) with circled Men mark, white hansoku triangle, and three on-deck pairings](docs/design-drafts/tv-score.png) | ![Court TV call-first layout highlighting the next three on-deck pairings with red and white tasuki headers above the live bout](docs/design-drafts/tv-call.png) |
| *Traditional horizontal score strip + On deck queue* | *High-contrast queue lead for busy waiting areas* |

### At the Court Table & Head Table
| [Court Desk](https://kevin-buckham.github.io/shinpanda/court-first.html) | [Paper-Style Scoresheet](https://kevin-buckham.github.io/shinpanda/scoresheet.html) |
| :---: | :---: |
| ![Court desk showing high-contrast red and white scoring panels, Men/Kote/Do/Tsuki and Hansoku buttons, and live reporting order](docs/design-drafts/court-first.png) | ![Court scoresheet showing one bout per row with chronological marks, live clock, and paper reconciliation controls](docs/design-drafts/scoresheet.png) |
| *High-contrast Red/White scoring + live Reporting Order* | *One bout per row for live scoring & paper-sheet checks* |

| [Multi-Court Floor Board](https://kevin-buckham.github.io/shinpanda/board-first.html) | [Club Practice Whiteboard](https://kevin-buckham.github.io/shinpanda/whiteboard.html) |
| :---: | :---: |
| ![Head table floor board displaying four courts side by side with active divisions, on-deck pairs, and bout-moving controls](docs/design-drafts/board-first.png) | ![Club practice whiteboard comparing round robin, single elimination, opening-split consolation, pools, and double elimination against a 120-minute gym budget](docs/design-drafts/whiteboard.png) |
| *Head table oversight across courts with live bout moves* | *One-court club planner comparing formats & gym time* |

---

## Why Shinpanda?

- **Fails like paper:** Every court laptop holds the full event log. If Wi-Fi drops, courts keep scoring and sync later over the LAN or by carrying a signed `.ktpack` file on a USB stick.
- **Nothing is overwritten:** Every registration, draw, strike, penalty, and paper correction is an append-only Ed25519-signed event ordered with Hybrid Logical Clocks (HLC). Corrections supersede prior revisions while preserving the full audit history.
- **Record reality, never block:** Tournament rules guide the UI, but never prevent recording what the *shinpan* (referees) actually decided. Out-of-rules outcomes are recorded and flagged for human review.
- **Built for real kendo rules:**
  - **Scoring:** Ippon (`M / K / D / T` or kana `メ / コ / ド / ツ`), *hansoku* (`△`, two = opponent ippon), *torikeshi*, *encho*, *hantei*, *hikiwake*, *fusen*, and *kiken* (with injury cause and medical clearance holds).
  - **Formats:** Pools / round robin with configurable tiebreak chains & playoffs, single elimination with byes & dojo separation, first-loss consolation interleaved in reporting order, fixed-order club training, and formal **point-match** & **kachinuki** team encounters with *daihyosen*.
  - **Real-world chaos:** Late arrivals (join pool, open bye, play-in, consolation, friendly), withdrawals, unavailable competitors, and international names (explicit *nafuda* names; never assuming Western given/family splits).
- **Install nothing:** Pure Go (`CGO_ENABLED=0`) + embedded React UI + pure-Go SQLite (`modernc.org/sqlite` in WAL mode). Cross-compiles for Windows, macOS, and Linux from one machine—no installer, no runtime, no admin rights needed on court laptops.

---

## Architecture at a Glance

```mermaid
flowchart LR
    UI["Embedded React UI (Court desk, Club setup, Displays)"]
    HTTP["Local Go HTTP Server (127.0.0.1 loopback)"]
    CORE["Pure Deterministic Core (internal/core)"]
    STORE["SQLite WAL Event Store (Ed25519 + HLC + backups)"]
    SYNC["Phase 3 Sync (LAN gzipped JSON & USB .ktpack)"]

    UI <--> HTTP
    HTTP <--> CORE
    CORE <--> STORE
    STORE -.-> SYNC
```

- **`internal/core`** — Pure domain model, canonical event types, deterministic seeded draws, pool/bracket/team derivations, and LWW conflict detection (zero I/O, zero `time.Now()`, zero goroutines, verified by golden-file and shuffle/partition convergence property tests).
- **`internal/store`** — Pure-Go SQLite (WAL) append-only store with trigger-validated bout projections, atomic idempotent writes (`WriteBatch`), and crash-safe `VACUUM INTO` recovery backups.
- **`internal/session`** — Session catalog, multi-court-safe board/queue projections, HLC ordering, and structured error classification.
- **`cmd/shinpanda`** — Local loopback server, embedded React assets (`web/`), and background startup check measuring RAM, disk space, durable write latency, and a disposable save-and-reopen scoring rehearsal.

---

## Roadmap & Current Progress

| Phase | Focus | Status |
| :--- | :--- | :--- |
| **Phase 1** | Core signed event log, draws, brackets, pools, team encounters, late arrivals, 300-competitor / 1,652-event replay & convergence gate | **Complete** |
| **Phase 2** | Single-laptop club desk (UVic Kendo in-house workflow), canonical event convergence, UX upgrades, Practice Mode, Excel / CSV / Print-PDF export | **In progress** |
| **Phase 3** | Multi-court LAN & USB sync (gzipped JSON envelopes, 6-char pairing codes, pre-enrolled standby main, Whiteboard *Attach later*, signed Windows builds) | **Next** |
| **Phase 4** | External TV displays (FIK/AJKF standard & modern spectator layouts, one HDMI `/tv` tab per court laptop + browser-at-URL boxes for hall TVs) | **Planned** |
| **Phase 5–7** | Head-table operations, non-blocking court moves, paper checks via short match codes (`A-12`), formal team divisions, optional electronic record | **Planned** |

---

## Quick Start

### Run the club desk locally
Requires **Go 1.27.1+**:

```sh
go run ./cmd/shinpanda
```

This starts a local loopback server on `127.0.0.1`, runs a fast non-blocking startup check (RAM, disk space, and a disposable save-and-reopen scoring rehearsal), and opens your browser:
- Start a club session, add competitors one by one or by pasting a list, compare formats and court-time budgets in **Divisions**, and score live or from paper with full audit history.
- View **Laptop settings & status** (`/status`) to inspect storage timings or toggle the startup check.
- Pass custom paths or run headless with:

```sh
go run ./cmd/shinpanda -data-dir ./tournament-data -config ./settings.json -no-browser
```

### Try the interactive UI preview (no install required)
Open the hosted browser preview directly:
- **[Interactive UI Preview Gallery](https://kevin-buckham.github.io/shinpanda/)** — Court Desk, Floor Board, Scoresheet, and Score-first / Call-first Court TVs with guided walkthrough tasks.
- **[Club Practice Whiteboard](https://kevin-buckham.github.io/shinpanda/whiteboard.html)** — One-court club planner with roster paste, format/time comparisons, brackets, and live scoring.

You can also open [`docs/design-drafts/index.html`](docs/design-drafts/index.html) or [`docs/design-drafts/whiteboard.html`](docs/design-drafts/whiteboard.html) directly from a local clone with no server required.

### Test & Cross-Compile
```sh
go test ./...
go vet ./...

# Zero-cgo cross-builds from any OS
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build ./...
```

Frontend assets are pre-bundled and embedded into the Go binary via `go:embed`. When modifying `web/src/`, rebuild and test with:

```sh
cd web && npm ci && npm test && npm run build
```

---

## Documentation

| Document | Purpose |
| :--- | :--- |
| [docs/DESIGN.md](docs/DESIGN.md) | Full system architecture, data model, sync protocol, kendo rules, and failure modes |
| [docs/DECISIONS.md](docs/DECISIONS.md) | Settled design decisions (`D1`–`D43`) and rejected alternatives |
| [docs/ROADMAP.md](docs/ROADMAP.md) | Phased feature checklists and human-tested release gates |
| [docs/STATUS.md](docs/STATUS.md) | Current implementation status, measurements, and next steps |
| [docs/GLOSSARY.md](docs/GLOSSARY.md) | Kendo terminology and project vocabulary |

Licensed under the [Apache License 2.0](LICENSE).
