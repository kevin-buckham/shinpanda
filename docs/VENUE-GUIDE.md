# Venue & Demo Quick-Start Guide

Practical step-by-step checklists for running Shinpanda on one laptop, across multiple courts over LAN or USB, over **915 MHz Waveshare LoRa radios**, and on **external Court & Lobby TVs**.

---

## 1. Single-Laptop Club Practice (2 minutes)

1. Double-click `shinpanda` (macOS/Linux) or `shinpanda.exe` (Windows). Your browser opens automatically on `http://127.0.0.1:41905`.
2. On the Welcome screen, pick:
   - **Quick bouts (Whiteboard)** to score two competitors right away, or
   - **Plan a taikai** to set up divisions, paste a spreadsheet/CSV roster (`Name, Dojo, Division`), preview & generate draws, and print blank court sheets.
   - New volunteers can click **Practice mode** first for a 5-step guided sandbox with fictional competitors.
3. On the **Court** tab:
   - Press `Space` to start/stop the bout timer (time stays at the desk; hidden on TVs).
   - Tap **Men / Kote / Do / Tsuki** or **Hansoku (△)**; click any recorded mark chip to edit its target or mark *torikeshi*.
   - Confirm the result. Shinpanda saves to SQLite immediately and writes a rolling backup automatically.
4. At the end of the day, open **Results** to check matches against paper (`Mark as matching paper`) and export **Excel (.xlsx)**, **CSV**, or **Print / Save as PDF** (choose **Anyone (safe to share)** for public posting).

---

## 2. Multi-Court over Wi-Fi / Travel Router (LAN Sync)

**Recommended kit:** A small travel router configured as a **Private** network (especially if Head Table runs Windows, because Windows Firewall blocks inbound traffic on Public venue Wi-Fi).

### On Head Table (Laptop 1)
1. Create or open your tournament, then open **Sync & Stations**.
2. Click **Start LAN Hub**. Note the Head Table IP address and click **Generate 6-character pairing code**.
3. Open **Floor Board → Courts** and click **+ Add court** for each additional shiaijo (`Court B`, `Court C`, …).

### On each Court / Standby / Helper laptop (Laptop 2+)
1. Open Shinpanda and click **Join an existing taikai** on the Welcome screen.
2. Select the discovered Head Table (or enter its IP address) and type the 6-character pairing code, laptop name (e.g. `Court B`), and requested role (`Court timing & scoring` or `Standby Head Table`).
3. Confirm the **6-digit SAS code** matches aloud on both screens, then click **Approve** on Head Table (assigning `Court B`).
4. Court B lands directly on its **Court** screen. Move bouts from **Floor Board → Courts → Move bouts** and watch them appear on Court B automatically.

> **If Wi-Fi drops mid-event:** Keep scoring on every court. Either wait for Wi-Fi to return, or carry a USB stick between laptops using **Sync & Stations → USB Update Packs (`.ktpack`)**.

---

## 3. Multi-Court over 915 MHz LoRa Radio (Zero Wi-Fi)

Tested with **Waveshare `USB-TO-LoRa-HF` (SX1262, WCH CH343, firmware `Ver1.2`)** dongles in the Canadian 902–928 MHz ISM band (default **Channel 65 = 915 MHz**, `BW=500 kHz`, `LBT=1`, encrypted X25519 + Ed25519 + AES-256-GCM).

> **Hardware tip:** Plug **one dongle directly into each laptop's USB port** (avoid plugging two dongles into one unpowered USB hub, which can brown out on TX). On Linux, ensure your user is in the `dialout` group (`sudo usermod -aG dialout $USER`). On Windows 10/11, Windows inbox `usbser.sys` (or WCH's signed CH343 driver) installs automatically and Shinpanda detects the dongle's `COM` port in the dropdown (or type `COMx` manually if needed).

### Step A — Seed Laptop 2 once by USB (30 seconds)
Initial draws and rosters are seeded by USB so the low-bandwidth radio only carries live deltas:
1. On **Head Table (Laptop 1)**: open **Sync & Stations** → **USB Enrollment (`.shinpanda-enroll`)**.
2. Enter the station name (e.g. `Court B`), pick role `Court timing & scoring` and court `Court B`, and click **Create USB invite (.shinpanda-enroll)** (downloads the file or writes it straight to a USB stick).
3. On **Court B (Laptop 2)**: on the Welcome screen click **Join an existing taikai → Join with USB (.shinpanda-enroll)**, select the file (or scan the USB stick), confirm the tournament fingerprint, and click **Accept & Join**.

### Step B — Start 915 MHz Radio Sync on both laptops
*(Leave LAN Hub **OFF** to verify pure RF sync.)*
1. Plug one Waveshare dongle into each laptop (with antenna attached before powering on).
2. On **Head Table**: open **Sync & Stations → 915 MHz LoRa Radio Sync**, verify the detected port, keep **Ch 65 (915 MHz)** and **10 dBm (Indoor / Desk)** (use **14 dBm** in a standard gym or **20 dBm** in a large hall), and click **Start 915 MHz Radio Hub**.
3. On **Court B**: open **Sync & Stations → 915 MHz LoRa Radio Sync**, pick the same channel, and click **Connect via 915 MHz Radio**.
4. **Demo it live:**
   - On Head Table, open **Floor Board → Courts** and move bout `A-1` to **Court B** (~5–9 seconds over RF).
   - On Court B, score `Men`, `Kote`, and **Confirm result**.
   - Within ~5–9 seconds, the confirmed result appears on Head Table, **Floor Board** shows Court B **Online**, and **Results** updates automatically.

### Optional: Pre-event RF range test (`lora-bench`)
Use the companion `lora-bench` binary from Releases to test link quality and RTT across a gym before the event:

```sh
# Laptop 1 (Head Table / Hub):
./lora-bench -role hub -channel 65 -power 14 -verify-profile

# Laptop 2 (Court / Peer):
./lora-bench -role peer -channel 65 -power 14 -verify-profile -count 10
```

Look for `0 retries` and `p50` durable RTT around `1.5–2.0 s` for `505 B` match results.

---

## 4. External Court TVs & Paired Lobby TVs

### Option A — HDMI TV directly attached to a Court Laptop (Zero network required)
1. Set the laptop's OS display settings to **Extend** (not Mirror).
2. On the Court desk, click **Open TV display** (opens `/display`), drag that browser tab onto the TV screen, and click **Fullscreen**.
3. Use **TV controls** on the desk to switch between **Big score** and **Big call list**, flip left/right tasuki to match the physical court, or turn on **Privacy standby** between sessions.
   - The bout timer is hidden on TVs by default (and locked off in formal taikai mode) so spectators cannot coach from the countdown.

### Option B — Remote Lobby / Brackets / Results TVs (4-digit pairing over LAN)
1. On Head Table, open **Floor Board → Displays & Notices** and click **Start Display LAN Server** (serves HTTPS on port `41907`).
2. On the Lobby TV / Raspberry Pi / spare laptop, open the displayed `https://<head-table-ip>:41907/display` URL (accept the one-time local self-signed certificate prompt).
3. The TV shows a **4-digit pairing code**. On Head Table's **Floor Board → Displays & Notices**, click that waiting code (or type it), choose its layout (**Hall Overview**, **Brackets & Pools**, **Results & Awards**, or a specific **Court**), and click **Pair display**.
4. Push hall-wide or court-specific **Announcements** (e.g. `"Lunch break until 1:00 PM"`) from the same tab.

---

## 5. Emergency Recovery & Paper Reconciliation

- **Court laptop dies mid-tournament:** Plug in a spare laptop, join it as a replacement for that court (LAN or `.shinpanda-enroll`), and keep scoring. Or use **Floor Board → Courts → Move bouts** (with **Recover live bout** if a bout was already underway on the dead laptop).
- **Offline court reconnects after a forced move:** Its stranded result never overwrites canonical state — Head Table sees it in **Sync & Stations → Review Inbox** with a 1-click **Adopt result** option after checking paper.
- **Head Table laptop dies:** On the pre-enrolled **Standby Head Table** laptop, open **Sync & Stations** and click **Promote to Head Table (Main)**.
- **Paper check:** Print blank court sheets (`J-1`, `A-1`, …) from **Divisions** or **Results**, then reconcile rapidly on **Floor Board → Paper check** by clicking match codes as sheets arrive from the floor.
