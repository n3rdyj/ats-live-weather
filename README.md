# ATS Live Weather v2.6.3

Real-time GPS weather, seasonal daylight, and smart time-of-day companion app for **American Truck Simulator**.

**No Python, no Command Prompt window, and no web browser required while driving.** Enable **Start Automatically with Windows** once and forget it—the HUD stays hidden while ATS is closed, pops up automatically whenever you launch the game, and notifies you automatically when a new release is posted to [GitHub Releases](https://github.com/n3rdyj/ats-live-weather/releases/latest).

---

## What's Included in `dist/`

1. **`ATS-Live-Weather.exe`** — Single standalone 64-bit Windows GUI app with a **System Tray icon**, **In-Game Floating HUD Overlay**, clickable **In-Game Menu**, and built-in **1-click ATS setup**.
2. **`ats_live_weather_companion.scs`** — Patch-safe ATS companion mod that syncs ATS's solar calendar (`day_in_year` & DST) to today's real-world season and boosts thunderstorm probability during live storms. *(The `.exe` can also install or refresh this automatically with 1 click.)*

---

## Easy Setup (For You & Friends)

1. Put `ATS-Live-Weather.exe` in any folder on your Windows PC.
   - **Tip for sharing with friends:** Download the 64-bit (`win_x64`) `scs-telemetry.dll` from [RenCloud's scs-sdk-plugin releases](https://github.com/RenCloud/scs-sdk-plugin/releases) and place it in the **same folder** as `ATS-Live-Weather.exe` before zipping it up—your friends will get a **1-Click Install** button inside the app!
2. **Double-click `ATS-Live-Weather.exe`**.
   - *(Because the `.exe` isn't commercially code-signed, Windows SmartScreen may ask the first time—click **More info → Run anyway**.)*
   - On first run (before setup is complete), a web setup checklist opens automatically once. After setup is finished, future launches start silently into the System Tray + In-Game HUD with no browser popup!
3. Complete the **1-Click Setup Checklist**:
   - Click **Enable Automatically** to turn on `g_developer` and `g_console` in `config.cfg` (automatic backup saved as `config.cfg.bak`).
   - Click **1-Click Install** (or **Open Plugins Folder**) to place `scs-telemetry.dll` into `<ATS>\bin\win_x64\plugins\`.
   - Click **Install / Update .scs Mod** to install `ats_live_weather_companion.scs` into `Documents\American Truck Simulator\mod\`.
4. **In-Game ATS Settings:**
   - Open **Mod Manager** and activate **ATS Live Weather Companion (Seasons & Storms)** near the **top** of your load order (above map and graphics mods).
   - In **Options → Graphics**, use **Borderless Windowed / Windowed** mode (uncheck exclusive Fullscreen) so the floating In-Game HUD renders cleanly on top of ATS.
   - Launch into your truck cab, press **`Ctrl + Shift + M`**, and make sure **Live Control: ON** is green.

---

## In-Game HUD & Hotkeys

While sitting in ATS, the compact corner HUD is **click-through** and never steals focus from your wheel or pedals.

- **`Ctrl + Shift + M`** — Open / close the clickable **In-Game Menu** (frees your mouse cursor cleanly so you can test weather profiles, sync weather/time, toggle Wheel-Safe Mode, move the HUD corner, or quit). Press **Esc** or **Hide Menu** to return straight to ATS.
- **`Ctrl + Shift + H`** — Show / hide the In-Game HUD completely (the app keeps running silently in the System Tray).
- **`Ctrl + Shift + S`** — Sync live real-world weather immediately (**instant** transition).
- **`Ctrl + Shift + T`** — Sync real-world local time once.

### System Tray Icon (Near Your Windows Clock)
- **Left-click** the tray icon to toggle the In-Game Menu.
- **Right-click** the tray icon for quick toggles—including **Start Automatically with Windows** and **Auto-Hide HUD When ATS Closed**—plus **Open Full Setup & Web Dashboard** or **Quit ATS Live Weather**.
- **Auto-Hide Dormant Mode (ON by default):** While ATS is closed, the HUD stays completely invisible (~0% CPU) and appears automatically the moment ATS connects.
- **Built-in Update Checker:** Automatically checks [GitHub Releases](https://github.com/n3rdyj/ats-live-weather/releases/latest) at startup (only shows a popup when ATS isn't running so it never interrupts driving) and adds a 1-click download button inside the In-Game Menu, System Tray, and Web Dashboard whenever a new version is published.
- **Single-instance protection:** Double-clicking the `.exe` while it's already running won't launch a conflicting second copy.

---

## Key Realism Features

### Wheel-Safe Mode (ON by Default)
Designed for steering wheel, pedal, and H-pattern shifter rigs:
- While your truck is moving (> ~1 mph), **ATS Live Weather never pops the console open** so your steering and shifting are never interrupted.
- Any live weather change queues silently and applies the moment you stop at a red light, toll booth, weigh station, or truck stop (1-second stop detection).

### 6 Live Weather Profiles & Natural Rain Ramps
Pulls **live US airport observations (METAR/ASOS)** directly from the official **NOAA National Weather Service (`api.weather.gov`)**—with automatic **Open-Meteo** fallback for Canada/Mexico or offline stations—every ~30 km (~19 real-world miles) or 5 minutes, displaying the real nearest **City, State & Airport Station** (e.g., `Sandpoint, ID (KSZT)`) right on your HUD:

| Live Weather | ATS Weather | Default Skybox |
|---|---|---|
| Clear Sky | `0` (Dry) | `1` |
| Partly Cloudy | `0` (Dry) | `0` |
| Overcast | `0` (Dry) | `2` |
| Fog / Mist | `0` (Dry) | `3` |
| Light / Moderate Rain | `1` (Rain) | Gradual natural ramp (`1` on instant) |
| Heavy Storm / Thunderstorm | `1` (Rain) | Gradual natural ramp (`3` on instant) |

- **Gradual (`i`) transitions** (default) skip `g_set_skybox` when ramping into rain so ATS's clouds darken and drizzle builds naturally as you return to highway speed.
- If you drive straight into a rainy destination yard without stopping along the way (especially when walking around at 1:1 time with mods like `TMRealWalk`), press **`Ctrl + Shift + S`** to snap immediately into live rain.
- Every script run writes clean `[ATSLiveWeather]` tags to ATS's console via `exec /home/ats_lw.cfg`.

### Smart "Between Jobs Only" Time Sync & Sleep Compatibility
- **Between Jobs Only (Recommended):** Automatically locks time sync **OFF** while you're hauling an active delivery (`On Delivery`), so truck-stop sleeping (+10 hr rest) and delivery deadlines work 100% normally. Once you drop off your trailer (`Between Jobs`), ATS's clock automatically resyncs to real-world local time for your truck's timezone!
- **World of Trucks (External Contracts) Tip:** Online External Contracts count down in real-world hours instead of in-game hours, so you can sleep at truck stops and press **`Ctrl + Shift + T`** afterward to jump right back to real-world time with zero late-delivery penalty.

---

## Convoy Multiplayer & Dedicated Servers

- **`ats_live_weather_companion.scs` is Convoy-Optional (`mp_mod_optional: true`):**
  - Dedicated server admins can place `ats_live_weather_companion.scs` on the server (and set `mods_optioning: true` in `server_config.sii`) so everyone gets real-world seasonal daylight and boosted storms without blocking players who don't have it installed.
- **Joining a Dedicated Server (`amtrucks_server`):**
  - Because the dedicated server controls global time and weather for all players, set **Time Sync → `Off`** and **Live Control → `OFF (Dry-Run)`** so you keep the live GPS weather/temp/local-time HUD without fighting the server. Server moderators can type `/set_time HH:MM` in Convoy chat to sync the server's clock.
- **Peer-to-Peer Convoy (Hosted Inside ATS):**
  - Only the **Host** should have **Live Control → `ON`** (with **Time Sync → `Off`** and **Wheel-Safe Mode → `ON`**) so the host's live GPS weather syncs across the convoy. Joining clients should set **Live Control → `OFF`**.

---

## Troubleshooting

- **In-Game HUD doesn't show over ATS:** Switch ATS from exclusive Fullscreen to **Borderless Windowed / Windowed** in Options → Graphics.
- **Console doesn't open automatically:** Make sure **Live Control** is **ON**, ATS isn't sitting in the Escape pause menu, and if you run Steam/ATS as **Administrator**, run `ATS-Live-Weather.exe` as **Administrator** too.
- **Using a graphics/weather mod (Weather 4.0 16K, Weather 3.x, Grimes, PNG, JBX):** Leave **8K / 16K Texture Mod Delay** set to **ON** in Web Setup (on by default) so ATS finishes loading heavy skyboxes before closing the console, and either customize skybox numbers or turn **Skybox Control (`g_set_skybox`)** OFF to let your graphics mod pick its own skyboxes naturally.

---

## Building from Source (Developers)

```bash
# Run unit tests
go test -v ./...

# Build standalone Windows 64-bit GUI .exe (no CMD window)
GOOS=windows GOARCH=amd64 go build -ldflags="-H=windowsgui -s -w" -o dist/ATS-Live-Weather.exe .

# Build Linux 64-bit binary
GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/ATS-Live-Weather-linux .

# Generate fresh companion .scs mod for today's date
./dist/ATS-Live-Weather-linux --build-mod dist/ats_live_weather_companion.scs
```
