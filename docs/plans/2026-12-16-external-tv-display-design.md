# External Court TV & Display Setup Design

**Date:** 2026-12-16 *(revised after Codex `gpt-6.3-astra` Devil's Advocate review — see [2026-12-16-codex-astra-da-review.md](2026-12-16-codex-astra-da-review.md))*  
**Status:** Design revised — browser-based `/display` is shipped; public projection API, correctness/freshness fixes, Wake Lock, calibration test card, and desk remote controls are the immediate priority.  
**Guiding principle:** One portable `CGO_ENABLED=0` binary, one HTML/CSS scoreboard everywhere, zero false calls or leaked private desk data, and simple manual-first HDMI ergonomics.

---

## 1. Architecture: Browser-Based `/display` + Dedicated Public Projection API

We keep **browser-rendered `/display`** (D22, D43) rather than a native WKWebView / WebView2 binary or Chromium `--app` window-positioning hacks, with two critical architectural boundaries:

1. **Minimized, Court-Scoped Public API (`GET /api/display/{sessionID}` with optional `?court=<courtID>`):**
   - `/display` must **never** read the full private session API or replicate the full private tournament log to remote TVs.
   - The public display projection exposes **only** authorized public state for the selected court:
     - Court name/ID, session title, division/round label, formal-event flag, mark notation, server timestamp, and monotonic state revision.
     - Active bout on **this court only** (public display names, marks sanitized to `{side, type, torikeshi}`, `scoreKnown`, `encho`).
     - Held last completed bout on **this court only** (preventing Court B's finished match from hijacking Court A's TV in multi-court mode).
     - Server-classified reporting queue (`report_now`, `on_deck`, `awaiting`) so the TV **never** promotes a withdrawn, away, conflicted, or unresolved competitor to `NEXT`.
   - **Explicitly excluded from public display payloads:** injury/kiken causes, volunteer full names/initials, correction histories/reasons, registration contact info, unrelated courts/sessions, and keys.
2. **Authoritative Server State + Local `BroadcastChannel` Acceleration:**
   - `BroadcastChannel('shinpanda.live')` accelerates same-laptop HDMI updates and carries transient desk presentation commands (`Show score`, `Show calls`, `Calibration card`, `Privacy screen`, `Clear result`).
   - All fetches use request cancellation (`AbortController`) + session/court/revision guards so out-of-order responses can **never** regress a `1–0` score back to `0–0` or bleed across sessions.

---

## 2. Kendo Etiquette, Truthfulness & Legibility Rules

- **Hidden public countdown by default (D38):** Public countdowns can encourage sideline time-coaching.
  - Formal tournaments (`mode === "taikai"`): public countdown is locked off on `/display` (cannot be accidentally carried over from a club practice `localStorage` flag or `?clock=1`).
  - Club drills: temporary per-tab opt-in only (not persisted across sessions), and **never** synthesized from `durationSeconds` if the desk's live clock is unavailable.
  - During overtime, display a calm **`ENCHO`** indicator without revealing remaining seconds.
- **Never invent scores (`ScoreKnown`):**
  - Winner-only paper records (`scoreKnown === false`) display the winner and decision cleanly with score digits omitted — never a fabricated `0–0`.
- **Honest post-bout hold (`BOUT COMPLETE`):**
  - Keep the completed bout on screen while competitors perform *sonkyo* and bow out, labeled **`BOUT COMPLETE`** (respecting paper's official authority under `DESIGN.md:356`), until the next bout starts or the desk clicks **`Clear result`** (persisted in `sessionStorage` so reload doesn't resurrect cleared results, and truly cleared from the idle view too).
- **Consistent hall orientation:**
  - `Left side` (`Red` vs `White`) applies consistently across the live scoreboard, the idle "Up next" card, and the reporting order columns — independent of the table's `Flip view`.
- **Never truncate recorded reality:**
  - The AJKF ledger expands past 3 slots cleanly if more than 3 marks are recorded on a side.
- **Quiet formal presentation & projector legibility:**
  - No audio, no flashing, no celebratory effects, no private injury causes.
  - Selectable **5% overscan safe margin** for gym projectors, high-contrast Red/White text + colour encoding, and offline-verified mark/kanji/kana glyphs.

---

## 3. Freshness, Recovery & Power Hygiene

- **Never let a moving wall clock hide a frozen scoreboard:**
  - Track heartbeat/server-fetch freshness independently of when the last point was scored (an uneventful 3-minute bout is normal!).
  - After brief fetch failures (>6 s): show a subtle **`UPDATES DELAYED`** badge with last verified time.
  - After prolonged outage (>20 s): show a prominent **`CHECK WITH COURT DESK`** banner and suppress reporting calls so stale names are never called.
- **Screen Wake Lock:** Acquire `navigator.wakeLock.request('screen')` while `/display` is visible and re-acquire on `visibilitychange` (with a clear advisory if unsupported, plus OS sleep/Do Not Disturb reminders in the physical checklist).
- **Fullscreen & key hygiene:** Handle `requestFullscreen()` rejections explicitly with a clickable recovery prompt, track `fullscreenchange`, and ignore repeated keydown events on `F` / `P`.
- **Loopback port stability (follow-up):** Because `127.0.0.1:0` picks a new ephemeral port on every launch, browser origin-scoped permissions and `localStorage` reset across restarts. Long-term display preferences belong in server config (with an optional stable preferred loopback port + safe collision fallback).

---

## 4. Practical Volunteer Setup: Calibration Card + Desk Remote Controls (Instead of Heavy Native OS Detectors)

Per Codex's DA review, we **defer cross-OS native display detection (`internal/displaycheck`)** and **permanently reject the fragile Windows `SetWindowPos` title-matching hack**:

- **Why:** Native OS APIs (`system_profiler`, Linux `/sys/class/drm`, Windows clone groups) are brittle across Wayland, AirPlay, Sidecar, HDR, overscan, and wrong HDMI inputs — and still cannot verify what is actually visible on the gym TV.
- **What actually solves the volunteer stumbling blocks (simpler & more reliable):**
  1. **Control the TV from the Scoring Desk:** Compact desk controls (`[Score]`, `[Calls]`, `[Test card]`, `[Privacy]`, `[Clear]`) let volunteers manage the gym-facing TV without ever dragging a mouse onto the public monitor.
  2. **One-Button Court Calibration & Privacy Test Card:** Displays 4 corner markers (`+`), huge **`COURT A`**, sample kanji/kana/triangles (`田中  MEN  △` / `KIM  KOTE  ◯`), `"SAMPLE DISPLAY · TEST ONLY"`, and two plain visual checks: *"Can you see all 4 corners? Is the scoring desk still private?"* — verifies HDMI cable, projector input, mirroring vs extending, overscan, CJK glyphs, and privacy in 5 seconds.
  3. **Instant `Privacy` screen:** Blanks the TV to a calm court crest (`Shinpanda · Court A · Standby`) during HDMI setup, hotplug recovery, breaks, or disputes so junior registration or injury notes are never exposed.
  4. **Detached popup window + optional Chrome/Edge `Send to TV`:** Open `/display` in a detached popup window (easy drag to TV + big **`Enter fullscreen`** button). Chrome/Edge `window.getScreenDetails()` is a purely optional progressive enhancement — never a guarantee.
  5. **Simple OS cheat-sheet in the setup panel:** One-line Extend instructions (`Win + P` → Extend on Windows, System Settings → Displays on macOS, Settings → Displays → Join Displays on Linux) + reminder to turn on Do Not Disturb and plug into AC power.

---

## 5. Future Multi-Court Hall Enhancements (Phase 3+)

- **Court-move TV banner:** When Main moves a pending bout from Court B to Court D, briefly show **`B-18 moved to Court D`** on both courts' TVs once verified.
- **Calm multi-court hall overview:** Static table of all courts (`Court | Division | On court | Report now | Status`) — no scrolling tickers or auto-rotating slides.
- **Remote TVs:** Subscribe to the minimized public projection API with revocable view-scoped credentials (never the raw tournament log).
