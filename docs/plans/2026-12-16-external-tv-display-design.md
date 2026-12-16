# External Court TV & Display Setup Design

**Date:** 2026-12-16  
**Status:** Design agreed — `/display` live TV route is shipped (`87b1e78`, `c2b19af`, `b78de91`); OS display detector, dedicated setup section, and 1-click `Send to TV` placement are queued next.  
**Guiding principle:** Keep Shinpanda a single portable `CGO_ENABLED=0` binary with one scoreboard UI across HDMI, LAN, and future LoRa TVs, while removing the real-world gym stumbling blocks (mirrored monitors, dragging/misaligning windows, and accidental spectator coaching).

---

## 1. Kendo Etiquette & Live Scoreboard Behaviour (Shipped)

- **Bout countdown clock hidden by default (D38):** Public countdown timers invite illegal sideline coaching (*"20 seconds left, hold on!"*). `/display` hides remaining bout time by default, showing only the local time of day and a clean `ENCHO` badge during overtime. An opt-in `Clock: Show timer` selector (or `?clock=1`) remains in the presenter bar for casual club drills.
- **Post-bout `FINAL` hold:** Confirming a bout keeps the completed scoreboard visible (final marks, score, gold `FINAL` banner, and `WINNER` badge) while competitors perform *sonkyo* and bow out. Calling the next bout transitions automatically; a `Clear result` button in the presenter bar allows clearing during breaks.
- **Two layouts × two visual styles:**
  - **Layouts:** `Score-first` (split live scoreboard + On deck bar, hiding empty On deck on single-match club sessions) and `Call-first` (large reporting table on top with Red/White tasuki badges + live bout below).
  - **Styles:** `Modern Aizome` (low-glare deep bogu navy + lacquer red + crisp white + antique gold) and `AJKF Classic` (traditional formal paper/red/white split with center 3-slot underlined ledger and circled first ippon).
- **Independent hall orientation & circle rule:** Presenter bar lets the TV reverse Red/White left-to-right independently of the table's `Flip view`, switch `1st / side` vs `1st / bout` circling, press `F` for Fullscreen, and press `P` to hide/show controls.

---

## 2. Why Browser-Based (Option 2) Instead of a Native Mac/Windows GUI Binary

We explicitly chose **browser-rendered `/display` + OS-assisted setup** over a native WKWebView / WebView2 / Go GUI window:

- **Preserves `CGO_ENABLED=0` single-machine cross-builds:** No Xcode SDKs, WebView2 runtime installers, WebKitGTK version breakage, or extra notarized binaries.
- **One scoreboard codebase everywhere:** The exact same `/display` UI drives:
  1. An HDMI TV/projector plugged straight into a **Timing & scoring** laptop (zero extra hardware or LoRa dongle), AND
  2. A standalone **TV display (read-only)** device (spare laptop, mini PC, or Raspberry Pi) over LAN or LoRa in Phase 3.
- **Avoids Wayland & `--app` traps:** Modern Linux (Wayland / Pop!_OS) blocks native apps from choosing monitor placement anyway, and Chromium's `--app --window-position` breaks when the user's browser is already running.

---

## 3. Cross-OS Display Detection (`internal/displaycheck` + `GET /api/displays`)

Because Shinpanda runs a native Go server locally, it can inspect the physical display arrangement (pure Go, `CGO_ENABLED=0`) and combine that with the browser's `window.screen.isExtended`:

| OS | Detection method | Distinguishes |
| --- | --- | --- |
| **Windows** | Pure-Go `user32.dll` (`GetSystemMetrics(SM_CMONITORS)` + `QueryDisplayConfig(QDC_ONLY_ACTIVE_PATHS)`), <2 ms, no console flash | `single`, `mirrored` (2+ active paths sharing 1 source), `extended` |
| **macOS** | Built-in `system_profiler SPDisplaysDataType -json` (3s timeout) | `single`, `mirrored` (`spdisplays_mirror: spdisplays_on`), `extended`, display names & resolutions |
| **Linux** | Pure-Go `/sys/class/drm/card*-*/status` + `xrandr --listmonitors` (when X11/XWayland available) + browser `screen.isExtended` fallback for pure Wayland | `single`, `mirrored` (2+ connected DRM outputs with `isExtended === false` or identical offsets), `extended` |

All OS errors degrade safely to `mode: "unknown"`, letting browser `screen.isExtended` and plain setup instructions still work cleanly.

---

## 4. Dedicated "TV & Display Setup" Section + 1-Click "Send to TV"

### Dedicated Setup Section (in Laptop Status modal + `/display` helper strip)
- **Live status readout:** Shows detected mode (`Only 1 screen`, `Mirrored`, or `Extended — Ready`), connected display names, and a **`Re-check`** button.
- **Exact OS-specific guidance when Single or Mirrored:**
  - **Windows:** *"Press `Win + P` and choose **Extend**."*
  - **macOS:** *"Open **System Settings → Displays** (or Control Center → Screen Mirroring) and switch from Mirror to **Extended Display**."*
  - **Linux:** *"Open **Settings → Displays → Join Displays** (or press `Super + P`)."*
- **Auto-hiding strip inside `/display`:** Appears automatically below the presenter bar only when `single` or `mirrored` (or when clicking **`TV setup`**), and hides automatically once Extended + Fullscreen or when pressing `P`.

### 1-Click "Send to External TV" Placement
1. **Chrome & Edge (Windows / macOS / Linux — covers all Windows Edge laptops and most Mac/Linux setups):**
   - Uses the browser **Window Management API** (`window.getScreenDetails()`): requests display permission once, finds the non-primary monitor's exact bounds, opens `/display` directly onto Monitor 2, and enters borderless fullscreen (`requestFullscreen({ screen: externalScreen })`).
   - Eliminates dragging, misaligning, resizing, and stray URL bars in one click.
2. **Graceful fallback (Safari / Firefox / declined permission):**
   - Opens `/display` in a **detached popup window** (`window.open(..., 'popup=yes,width=1280,height=720')`) so volunteers just drag one window onto the TV and press **`F`** (fluid `100vw × 100svh` layout guarantees clean framing on any aspect ratio).
3. **Optional future Windows fallback (only if needed after real venue testing):**
   - Pure-Go `user32.dll` (`SetWindowPos`) can snap any browser window titled `"Shinpanda · Court Display"` straight onto Monitor 2 without cgo or a second binary.

---

## 5. Live Sync Path

- **Same laptop (HDMI today):** Instant 0 ms updates via `BroadcastChannel('shinpanda.live')` + `localStorage` sync between Table Desk and `/display`, backed by 1.5 s polling of `GET /api/sessions/{id}`.
- **Remote / standalone TV (Phase 3 LAN / LoRa):** Opens the same `/display` view against the local Shinpanda node enrolled as **`TV display (read-only)`**, fed by the shared event sync engine (`2026-12-16-lora-multicourt-design.md`).
