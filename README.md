# ATS Live Weather v2.8.11

Live real-world GPS weather, seasonal daylight, CB radio weather co-pilot, and a phone/tablet Trucker Dash for **American Truck Simulator**.

No Python, no Command Prompt window, and no browser needed while driving—just launch **`ATS-Live-Weather.exe`**, let it sit quietly in your System Tray, and it automatically wakes up when you start ATS.

---

## Key Features

- **Live NOAA Airport Weather (METAR/ASOS):** Tracks your truck's in-game GPS and syncs real-world conditions (Clear, Cloudy, Overcast, Fog, Rain, Snow, Heavy Storm) with **Wheel-Safe Mode** (queues updates while moving and applies cleanly when stopped).
- **Slippery Snow & Ice Grip:** Automatically scales braking & stability during freezing precipitation and restores your exact dry settings when roads clear.
- **Phone / Tablet GPS Radar & Trucker Dash:** Scan the 1-click QR code (works over LAN or encrypted HTTPS tunnel across separate Wi-Fi/VLANs) for a full-screen moving map, transparent rain/snow radar, live US Speed Limit sign, Cruise badge, NOAA alerts, destination weather, fuel range, and truck vitals.
- **CB Radio Voice Weather Co-Pilot:** Optional offline neural voices with walkie-talkie radio DSP for weather shifts, icy roads, state-line welcomes, NOAA advisories, and delivery milestones—playable on your phone, PC speakers, or both.
- **Smart Time Sync & Seasonal Daylight:** Keeps ATS's sun/season synced to today's real calendar and pauses clock sync during deliveries so truck-stop sleeping and deadlines work normally.

---

## Quick Setup

1. **Download & Unzip** the latest release from [GitHub Releases](https://github.com/n3rdyj/ats-live-weather/releases/latest) into any folder on your Windows PC.
   - *(Optional)* Download 64-bit `scs-telemetry.dll` from [RenCloud's scs-sdk-plugin](https://github.com/RenCloud/scs-sdk-plugin/releases) and place it next to `ATS-Live-Weather.exe` for 1-click install.
2. **Run `ATS-Live-Weather.exe`** *(if Windows SmartScreen prompts, click **More info → Run anyway**)*.
3. **Complete the 1-Click Setup Checklist** (opens automatically on first run):
   - **Enable Developer Console** (`g_developer` & `g_console` in `config.cfg`, with automatic backup).
   - **Install Telemetry DLL** into `<ATS>\bin\win_x64\plugins\`.
   - **Install Companion `.scs` Mod** into `Documents\American Truck Simulator\mod\`.
4. **In-Game ATS Settings:**
   - Enable **ATS Live Weather Companion** near the **top** of your Mod Manager load order.
   - Set **Options → Graphics** to **Borderless Windowed / Windowed** (not exclusive Fullscreen) so the floating PC HUD stays visible on top of ATS.

---

## Using the App

### In-Game Hotkeys
| Hotkey | Action |
|---|---|
| **`Ctrl + Shift + M`** | Open / close the clickable **In-Game Menu** (Esc to return to ATS) |
| **`Ctrl + Shift + H`** | Show / hide the floating PC HUD |
| **`Ctrl + Shift + S`** | Force-sync live weather now |
| **`Ctrl + Shift + T`** | Sync real-world local time once (while parked) |

### System Tray & PC HUD
- **Left-click** the tray icon to toggle the In-Game Menu; **right-click** for quick toggles (**Start with Windows**, **Auto-Hide When ATS Closed**, **Web Setup Dashboard**, or **Quit**).
- Customize HUD **Style** (*Slim 1-Line Visor* or *Standard*), **Position** (6 snap spots including *Top-Center* for triple monitors), and **Opacity** (`70%` / `85%` / `95%`) in the In-Game Menu or Web Dashboard.

### Phone / Tablet Companion
- Open the Web Dashboard from the System Tray and enable **Phone / Tablet Companion** (use **1-Click Secure HTTPS Tunnel** if your phone and PC are on different Wi-Fi/VLAN subnets), then scan the QR code.

### Convoy Multiplayer
- **`ats_live_weather_companion.scs`** is Convoy-optional (`mp_mod_optional: true`), so friends without it won't be blocked.
- **Dedicated Servers / Joining Clients:** Set **Live Control → OFF** and **Time Sync → Off** to keep the live weather HUD and phone dash without fighting the server.
- **P2P Convoy Host:** Only the host should keep **Live Control → ON** (with **Time Sync → Off**).

---

## Updating

- ATS Live Weather automatically checks [GitHub Releases](https://github.com/n3rdyj/ats-live-weather/releases/latest) at startup and when ATS launches, showing an update banner when a newer version is available.
- **To update:**
  1. Right-click the System Tray icon → **Quit ATS Live Weather**.
  2. Replace `ATS-Live-Weather.exe` with the new `.exe` from the latest release zip (your saved settings are preserved).
  3. Relaunch `ATS-Live-Weather.exe` (and click **Install / Update .scs Mod** if the release notes mention a `.scs` update).

---

## Troubleshooting

- **Floating PC HUD isn't showing over ATS:** Switch ATS from exclusive Fullscreen to **Borderless Windowed** in **Options → Graphics**.
- **Weather/Time isn't syncing into ATS:** Make sure **Live Control** is **ON**, ATS isn't paused in the Escape menu, and if Steam/ATS runs as **Administrator**, run `ATS-Live-Weather.exe` as **Administrator** too.
- **Using heavy graphics/skybox mods (PNG, JBX, Weather 4.0, SnowyMoon):** Keep **8K / 16K Texture Mod Delay** enabled in Web Setup, and either customize your skybox numbers or turn **Skybox Control** OFF to let your graphics mod choose skyboxes naturally.
- **Want falling snow instead of rain in freezing weather:** Install a regional snowfall mod (such as **Original SCS Snow Add-On** on Steam Workshop) and place it **above** your graphics mod in Mod Manager.
- **Phone won't load the local LAN QR code:** Switch to **1-Click Secure HTTPS Tunnel** in the Phone / Tablet Companion card (no router port forwarding or firewall tweaks required).
- **CB Radio voice takes a few seconds the first time:** Each neural voice downloads once to your PC (~10 seconds), then plays locally offline in under a second. You can also drop extra Piper `.onnx` + `.onnx.json` voice files into the app's `voices/models/` folder.
