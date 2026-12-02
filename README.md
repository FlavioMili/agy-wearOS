<p align="center">
  <img src="plugin/assets/logo.svg" width="68" height="68" alt="agy-watch logo" />
</p>

<h1 align="center">agy-watch</h1>

<p align="center">
  <strong>Presence-aware Wear OS (Pixel Watch) triage, live conversation reader, and voice-prompt companion for Google Antigravity (<code>agy</code>).</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.23+" />
  <img src="https://img.shields.io/badge/Kotlin-2.0-7F52FF?logo=kotlin&logoColor=white" alt="Kotlin 2.0" />
  <img src="https://img.shields.io/badge/Wear%20OS-ProtoLayout%201.4.2-4285F4?logo=wearos&logoColor=white" alt="Wear OS ProtoLayout 1.4.2" />
  <img src="https://img.shields.io/badge/Zero%20Go%20Deps-stdlib%20only-34A853" alt="Zero External Go Dependencies" />
</p>

---

## Visual Overview

### Pixel Watch / Wear OS Experience
![Wear OS Tile, 2-Line Triage Card, and Inbox with Voice Prompt](docs/assets/wear-showcase.svg)

### Android Companion (Gemini-Style UI)
![Android Companion Conversation Reader and Floating Approval Card](docs/assets/mobile-showcase.svg)

---

## Core Behavior

| Presence State | Behavior |
| :--- | :--- |
| **At your desk** (`idle < 15s`, unlocked) | Silently mirrors active session counts and transcripts to your watch Tile and emits `{}` (or `--active-decision ask` on Antigravity Desktop) so your normal local flow stays in charge. **Zero wrist buzzes.** |
| **Away from desk** (`idle >= 15s` or screen locked) | Intercepts mutating `PreToolUse` hooks, pushes a 2-line triage card (`toolCall.name` + compact command/file summary) with distinct `VibrationEffect` haptics and direct **Allow / Deny** notification buttons, and waits up to `290s`. Approving attaches scoped `permissionOverrides` so `agy` executes immediately. |
| **Fail-closed safety** | On timeout (`290s`), malformed stdin, or daemon disconnect, `agy-watch hook pre-tool` **always** emits exactly one valid JSON object: `{"decision":"deny","reason":"Watch approval timed out"}`. |

---

## Architecture

```mermaid
flowchart LR
    AGY["Antigravity App & CLI (agy)"] -- "stdin JSON\nSessionStart / PreToolUse / Stop" --> HOOK["agy-watch hook"]
    AGY -. "transcript.jsonl" .-> WATCHER["internal/transcript\nLive Brain Watcher"]
    HOOK -- "OS idle / lock check" --> PRES["internal/presence\n(Linux · macOS · Windows)"]
    HOOK -- "HTTP POST\n127.0.0.1:8765" --> DAEMON["agy-watch serve\n(HTTP + WebSocket Hub)"]
    WATCHER --> DAEMON
    DAEMON -- "stdout JSON\n{} | allow + permissionOverrides | deny" --> AGY
    DAEMON <-- "WebSocket (Bearer Token + 15s Ping)\nTailscale / LAN" --> MOBILE[":mobile Android Companion\n(OkHttp Foreground Service)"]
    MOBILE -- "Wear DataClient\n/agent_state" --> WEAR[":wear Pixel Watch App\n(Compose + ProtoLayout 1.4.2 Tile)"]
    WEAR -- "Wear MessageClient\n/decision · /prompt (RemoteInput)" --> MOBILE
```

### Highlights

- **Zero external Go dependencies (`daemon/`):** Pure Go 1.23+ standard library — includes a custom RFC 6455 WebSocket server/client (`internal/ws`) and a pure-Go ISO/IEC 18004 QR code encoder (`internal/qr`, verified bit-for-bit against `libqrencode`).
- **Cross-platform OS presence (`internal/presence/`):** Native idle & lock-screen detection for **Linux** (`loginctl`, GNOME Mutter D-Bus, `xprintidle`, `xssstate`), **macOS** (`IOHIDSystem` + `CGSSessionScreenIsLocked`), and **Windows** (`GetLastInputInfo` + `OpenInputDesktop`), with zero cgo.
- **Live Antigravity App & CLI sync (`internal/transcript/`):** Streams recent conversations and active tool telemetry (`lastToolName`) from `~/.gemini/antigravity/brain`, `antigravity-cli`, and `antigravity-ide`.
- **Wear OS Voice & Keyboard prompts:** Native Wear OS `RemoteInput` lets you dictate or type prompts on your wrist and dispatch them through your phone to `agy -p`.
- **Direct Watch Notification Actions:** Approve or deny directly from the Pixel Watch notification without even opening the app.

---

## Repository Structure

```text
agy-watch/
├── daemon/                     # Go 1.23+ single-binary CLI & daemon (`agy-watch`)
│   ├── cmd/agy-watch/          # Subcommands: serve, pair, install-hooks, hook
│   └── internal/
│       ├── auth/               # 256-bit bearer token storage & Tailscale/LAN IP detection
│       ├── hooks/              # Safe ~/.gemini/config/hooks.json merger & fail-closed runner
│       ├── presence/           # Cross-platform idle/lock detectors (Linux, macOS, Windows)
│       ├── protocol/           # Shared camelCase wire DTOs & scoped permissionOverrides
│       ├── qr/                 # Pure-Go ISO/IEC 18004 QR encoder & UTF-8 terminal renderer
│       ├── server/             # Loopback hook HTTP API + authenticated WebSocket hub
│       ├── transcript/         # Live Antigravity App / CLI / IDE transcript watcher
│       └── ws/                 # Pure-Go RFC 6455 WebSocket server & test client
├── android/                    # Kotlin + Gradle Kotlin DSL (minSdk 30, R8 release builds)
│   ├── shared/                 # `:shared` kotlinx.serialization DTOs matching Go wire schema
│   ├── mobile/                 # `:mobile` Gemini-style companion, GmsBarcodeScanning QR, Foreground Service
│   └── wear/                   # `:wear` ScalingLazyColumn inbox, 2-line triage, RemoteInput, ProtoLayout 1.4.2 Tile
├── plugin/                     # Optional Antigravity plugin bundle (`plugin.json` + `hooks.json`)
├── docs/assets/                # README UI showcase graphics
└── Makefile                    # Root build, test, and hook installation targets
```

---

## Quickstart

### 1. Build, Test & Install the Daemon

```bash
make build-daemon
make test
make install-bin   # Installs ./bin/agy-watch to ~/.local/bin/agy-watch
```

### 2. Install Antigravity Hooks

Merge the `"agy-watch"` hook entry safely into `~/.gemini/config/hooks.json`:

```bash
make install-hooks
```

Or link the optional plugin bundle:

```bash
mkdir -p ~/.gemini/config/plugins
ln -s "$(pwd)/plugin" ~/.gemini/config/plugins/agy-watch
```

### 3. Build & Install the Android + Wear OS Apps

Both `:mobile` and `:wear` share `applicationId = "dev.agywatch"` and R8-minified release builds signed with the same keystore so Google Play Services `DataClient` (`/agent_state`) and `MessageClient` (`/decision`, `/prompt`) pair automatically:

```bash
cd android
./gradlew :shared:testDebugUnitTest :mobile:assembleRelease :wear:assembleRelease
```

Install `android/mobile/build/outputs/apk/release/mobile-release.apk` on your Android phone and `android/wear/build/outputs/apk/release/wear-release.apk` on your Pixel Watch, then add the **Antigravity Status** Tile on your watch.

---

## Tailscale & LAN Pairing

Hook callbacks on `127.0.0.1:8765` are strictly loopback-only. Use `--ws-addr` to expose **only** the bearer-authenticated `/ws` relay over Tailscale or trusted LAN.

### Tailscale (Recommended)

```bash
# Print QR code (auto-detects your 100.x.y.z Tailscale IP)
agy-watch pair --port 8766

# Start local hook API + Tailscale WebSocket relay
agy-watch serve --addr 127.0.0.1:8765 --ws-addr 100.x.y.z:8766
```

Open **agy-watch** on your phone, tap **Scan Pairing QR**, and point your camera at the terminal QR code.

### Local Wi-Fi (LAN)

```bash
agy-watch pair --host <YOUR_LAN_IP> --port 8766
agy-watch serve --addr 127.0.0.1:8765 --ws-addr 0.0.0.0:8766
```

### USB Debugging (`adb reverse`)

```bash
adb reverse tcp:8765 tcp:8765
agy-watch pair --host 127.0.0.1 --port 8765
agy-watch serve
```

---

## License

Licensed under the **[PolyForm Noncommercial License 1.0.0](LICENSE)** (`PolyForm-Noncommercial-1.0.0`).

- **Personal, hobby, and educational use:** Free to clone, build, modify, and use.
- **Commercial or organizational use:** Companies and commercial organizations must contact the author for a separate commercial license.
