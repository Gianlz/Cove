<h1 align="center">cove.</h1>

<p align="center">
  A small Discord-like chat for your friends: channels, DMs, images, files,<br>
  and voice/video calls with screen sharing. No server, no accounts, no VPN.
</p>

<p align="center">
  <img src="docs/screenshot.png" alt="Cove: channels and direct messages on the left, a conversation with an image on the right" width="860">
</p>

Every friend runs the same single binary. Nodes connect **directly to each
other over IPv6** with an encrypted, mutually authenticated link, so there is
nothing to host and nothing in the middle. Your messages and files stay on
your friends' machines.

## Features

- Text channels and direct messages that sync peer to peer and catch up after a disconnect
- Images and files (up to 25 MB / 2 GB), stored on the sender's machine, resumable
- Images, GIFs, video (MP4, WebM, MOV) and audio play right in the chat; PDF and text files open in a preview
- Voice and video calls for 2–5 people, with screen sharing, talking indicators and floating video tiles
- Typing indicators, paste or drop to attach
- One file to run: the web UI is embedded in the binary
- Updates itself on start
- Works behind IPv4 CGNAT, because it only needs IPv6

## Quick start

1. Download the binary for your system from the
   [latest release](https://github.com/Gianlz/Cove/releases/latest):

   | System | File |
   | --- | --- |
   | Linux (x86-64 / ARM64) | `cove-linux-amd64` / `cove-linux-arm64` |
   | macOS (Apple Silicon / Intel) | `cove-darwin-arm64` / `cove-darwin-amd64` |
   | Windows | `cove.exe` |

   On Linux and macOS make it executable (`chmod +x cove-…`). On macOS, also run
   `xattr -d com.apple.quarantine cove-…` once.

2. Run it:

   ```sh
   ./cove-linux-amd64
   ```

3. Cove opens the UI in your default browser. If it can't (no desktop session,
   or `COVE_OPEN_BROWSER=0`), open the URL it prints yourself (it contains your
   **UI key**):

   ```
   cove node: UI on 127.0.0.1:8080, peers on udp [::]:8080 (data: ~/.config/cove)
     fingerprint: 4q7z…
     reachable at: [2001:db8:1::42]:8080
     UI key:   8f2c…
     open:     https://127.0.0.1:8080/?key=8f2c…
   ```

   The UI is served over HTTPS with a self-signed certificate, so the browser
   warns once: choose *Advanced → Proceed*. This is what lets the browser allow
   your microphone and camera.

4. Pick a username, then add friends (below).

**Requirements:** a global IPv6 address on every machine (the startup log warns
if there is none; most ISPs hand one out even behind CGNAT) and outbound UDP.

## Add your friends

Open **Settings → Friends** and copy your **invite code**. Send it to a friend.
When they paste it, they connect to you and you accept them automatically. They
are also introduced to everyone you already know, so the whole group links up
from a single code.

- Treat the code like a key to the group: anyone who holds it can join.
  If it leaks, press **New code** (the old one stops working, current friends stay).
- Remove a friend at any time; your history stays.
- Do not want introductions? Start Cove with `COVE_AUTO_INTRODUCE=0`.

## Updates

Cove keeps itself current. On start it checks the latest release on GitHub;
if it is newer, it downloads it, verifies the SHA-256 against the release's
`SHA256SUMS`, replaces the old file, and starts the new version. It takes a
couple of seconds, once per release, and there is nothing to configure. If you
are offline or the folder is not writable, Cove just starts the version you
have. Builds from source never update themselves. `cove --version` prints the
version.

### As a Mac app

`./deploy/macos/install.sh` builds Cove from this folder and installs
`/Applications/Cove.app`. Opening it starts Cove, clicking its Dock icon opens
the page again, and quitting it stops Cove. This build is stamped with the
newest release tag, so unlike other source builds it does update itself, to the
first release newer than that tag.

## Configuration

Everything works with no settings. These environment variables exist for when
you want them:

| Variable | Default | Effect |
| --- | --- | --- |
| `COVE_ADDR` | `127.0.0.1:8080` | where the browser UI listens (TCP). Use `:8080` to reach it from other devices |
| `COVE_PEER_ADDR` | `[::]:8080` | where friends connect (QUIC over UDP) |
| `COVE_DATA` | per-user folder | where your data lives (see below) |
| `COVE_UI_TLS` | on | `0` serves the UI over plain http instead of HTTPS |
| `COVE_AUTO_INTRODUCE` | on | `0` stops introducing your friends to each other |
| `COVE_OPEN_BROWSER` | on | `0` stops Cove from opening the UI in your browser on start (it is also skipped on Linux without a desktop session) |

**Your data** (identity, UI key, friends, messages, files) lives in
`~/.config/cove` on Linux, `~/Library/Application Support/cove` on macOS and
`%AppData%\cove` on Windows, no matter where you start Cove from. A `./data`
folder that already holds a database in the launch directory keeps being used.
Back this folder up to keep your identity.

## Troubleshooting

- **A friend never shows as online.** Both of you need a global IPv6 address
  (check the `reachable at:` line). The first time someone joins you, your
  router has to accept inbound UDP on the Cove port, because they cannot punch
  through your firewall yet. If it does not, ask them to paste your code and
  paste theirs back too; after that both sides connect without opening anything.
- **Microphone or camera is blocked.** Use the HTTPS address Cove prints and
  allow the permission for that address in the browser (permissions are per
  address, so `https://127.0.0.1:8080` and `http://…` are separate).
- **The browser asks for the UI key again.** The browser remembers it per
  address. Open the `open:` URL from the startup log once to set it.
- **Port already in use.** Another program holds 8080. Change `COVE_ADDR` and
  `COVE_PEER_ADDR`.

## How it works

```
 browser ──HTTPS──▶ 127.0.0.1:8080   UI, API and WebSocket, gated by the UI key
 your node ◀──QUIC/UDP over IPv6──▶ friends' nodes
```

- **Identity and trust.** Every node has an ed25519 key. Links are QUIC with
  mutual TLS 1.3 and pinned keys: you only talk to friends whose key you hold,
  or to a newcomer who shows your invite token. Anyone else is dropped before
  anything is processed, and a friend cannot claim another friend's user id.
- **Getting through firewalls.** One UDP socket handles listening and
  dialing. Friends send packets to each other at the same time (hole
  punching), which stateful home-router IPv6 firewalls accept without opening
  ports. Friends share address changes with each other, so an IPv6 prefix
  change does not break the group.
- **Data.** Each node keeps its own SQLite file. Messages and channels sync
  between peers, DMs only between their two participants, and files are fetched
  from the sender over the same encrypted link. Typing indicators are never stored.
- **Calls.** Mesh WebRTC, one connection per participant, signaled through
  your own node. No STUN or TURN servers are needed, because peers have global
  IPv6 addresses.

## Build from source

Requires Go 1.27.5+ and Node 20.19+ or 22.12+ (Node only for the web build).

```sh
./build.sh          # host binary in release/  (also: linux | windows | macos | all)
./release/cove
```

For development, run the node and the Vite dev server together (`npm run dev`
proxies the API to the node):

```sh
./release/cove &
cd web && npm run dev      # http://localhost:5173
```

Run the tests with `go test -race ./...`.

### Publishing a release

Tag first, so the build knows its own version (an untagged build never updates):

```sh
git tag -a vX.Y.Z -m "Cove vX.Y.Z" && git push origin main vX.Y.Z
./build.sh all      # embeds the tag and writes release/SHA256SUMS
gh release create vX.Y.Z release/cove-* release/cove.exe release/SHA256SUMS --title "Cove vX.Y.Z" --notes "..."
```

Updates rely on HTTPS to github.com and the checksum file, so keep two-factor
authentication on the GitHub account that owns the repository.

## Logs, metrics and dashboards

Every request, peer event and security-relevant action is logged as structured
`slog` records. The startup banner (with the UI key) goes to stderr only and
is never written to the log file.

| Variable | Default | Effect |
| --- | --- | --- |
| `COVE_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `COVE_LOG_FORMAT` | `text` | stderr format: `text` or `json` |
| `COVE_LOG_FILE` | unset | also write rotated JSON logs to this file |
| `COVE_LOG_MAX_SIZE_MB` / `_MAX_BACKUPS` / `_MAX_AGE_DAYS` | 50 / 5 / 14 | rotation |
| `COVE_METRICS_ADDR` | unset | serve Prometheus `/metrics` and `/healthz` here (keep it on loopback, e.g. `127.0.0.1:9464`) |

Audit events carry `audit=true`, an `event` (`auth.failed`, `friend.added`,
`message.sent`, `upload`, …) and a `result` (`ok`, `denied`, `error`). Keys,
message bodies and file names are never logged.

For dashboards, `./launch.sh` builds Cove and starts a local Grafana, Loki,
Prometheus and Alloy stack (native binaries, no containers) with the **Cove /
Overview**, **Logs** and **Audit** dashboards and alert rules already
provisioned. Everything listens on loopback. See
`deploy/observability/observability.sh` for the individual commands. Each node
only sees its own logs; nothing is sent to friends.

## Run as a service (optional)

`~/.config/systemd/user/cove.service`:

```ini
[Unit]
Description=cove chat node
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=%h/cove/cove-linux-amd64
Restart=on-failure

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload && systemctl --user enable --now cove
```

Self-updates replace the binary in place and restart it with the same process
id, so the service keeps running. Keep the binary in a folder you can write to.

## Project layout

```
main.go                startup: env, embedded UI, listeners, self-update
internal/node/         node core: HTTP API, UI websocket, peer sync, calls, blobs
internal/p2p/          node identity, pinned mutual-TLS over QUIC, IPv6 addresses
internal/store/        SQLite persistence and shared models
internal/update/       self-update from GitHub releases
internal/uicert/       self-signed certificate for the HTTPS UI
internal/logging/      structured logs and the audit stream
internal/telemetry/    Prometheus metrics and HTTP instrumentation
internal/ids/          UUIDv7 and random-hex ids
web/src/               React app: chat, calls, settings, onboarding, sidebar
deploy/observability/  Grafana, Loki, Prometheus, Alloy setup
```
