# cove

A small Discord-like chat app for your friends: text channels, DMs, images,
and voice/video calls with screen sharing. Serverless — every friend runs
the same Go binary as a peer node, and the nodes talk to each other over a
[Tailscale](https://tailscale.com) tailnet. No accounts, no invite codes, no
central server. One SQLite file per node; one React SPA embedded in the binary.

## Build

Requires Go 1.27.5+ and Node 20.19+ or 22.12+ (Node only for the frontend build).

```sh
./build.sh          # host binary in release/ (also: linux | windows | macos | all)
```

Or manually:

```sh
cd web && npm install && npm run build && cd ..
go build -o release/cove .
```

## Run

```sh
./release/cove
```

The log prints your announce address, your **UI key**, and a ready-to-open
URL:

```
cove node listening on :8080 (data: ./data)
  announce: my-laptop.tailnet-1234.ts.net:8080
  UI key:   8f2c…
  open:     http://127.0.0.1:8080/?key=8f2c…
```

Open that URL once. The app stores the key in the browser and strips it from
the address bar. The key gates the UI, API, and WebSocket. Paste it into the
app if you open it on a different browser or device.

- Open the UI on `127.0.0.1` for local microphone and camera access. For
  access from another tailnet device, configure HTTPS on the Cove host with
  `tailscale serve --bg 8080`. On subsequent launches, Cove prints the
  HTTPS URL when Serve points to its listener.
- First run asks for a username (stored locally), then links friends.
- Data lives in `./data` (SQLite db + `blobs/`). Set `COVE_DATA` to move it.
- Env vars: `COVE_ADDR` (default `:8080`), `COVE_DATA` (default `./data`),
  `COVE_ANNOUNCE` (default: your tailnet DNS name, else `127.0.0.1:<port>`).

## Logs, metrics and audit

Every request, peer event and security-relevant action is logged as structured
`slog` records. The startup banner (UI key line) stays plain stderr and is never
written to the log file.

| Variable | Default | Effect |
| --- | --- | --- |
| `COVE_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `COVE_LOG_FORMAT` | `text` | stderr format: `text` or `json` |
| `COVE_LOG_FILE` | unset | also write rotated JSON logs to this file |
| `COVE_LOG_MAX_SIZE_MB` / `_MAX_BACKUPS` / `_MAX_AGE_DAYS` | 50 / 5 / 14 | rotation |
| `COVE_METRICS_ADDR` | unset | serve Prometheus `/metrics` + `/healthz` on this address (use loopback, e.g. `127.0.0.1:9464`) |

Audit events carry `audit=true`, an `event` (`auth.failed`, `friend.added`,
`message.sent`, `upload`, ...) and a `result` (`ok`, `denied`, `error`). Keys,
message bodies and file names are never logged; blob ids are logged by route, not path.

### Dashboards (Grafana, Loki, Prometheus, Alloy — native binaries, no containers)

```sh
deploy/observability/observability.sh install   # downloads pinned, checksum-verified releases into .bin/
COVE_LOG_FILE=$PWD/data/logs/cove.log COVE_METRICS_ADDR=127.0.0.1:9464 ./release/cove-linux-amd64
deploy/observability/observability.sh start     # Grafana on http://127.0.0.1:3000 (password in deploy/observability/.env)
deploy/observability/observability.sh status | stop | logs <service>
```

Dashboards **Cove / Overview**, **Cove / Logs** and **Cove / Audit** plus alert
rules are provisioned automatically. Everything listens on loopback only.
`observability.sh systemd-install` writes optional `systemd --user` units.
Each node only sees its own logs; nothing crosses the tailnet.

## Tailscale: the network, identity, and security boundary

1. Install tailscale on every machine and join the same tailnet.
2. Make sure the ACL allows traffic between friends (e.g. `*:*` within your
   tailnet group, or at least TCP 8080).
3. Start cove. That's it.

cove announces its tailnet DNS name and probes every online tailnet device
for another cove node (`tailscale status --json`). Friends found this way are
added automatically — on first run (Scan button) and on every startup. The
manual "add friend by address" field is the fallback for tailnets where the
CLI isn't installed. Removing a friend keeps your existing history. To
reconnect with that friend, add their address again.

Once two nodes have each other's address, the node with the lower user id
dials the other; reconnection is automatic with backoff. Messages, channels,
call invitations, and WebRTC signaling sync between nodes.

## How data moves

- **Messages/channels** sync peer-to-peer and catch up after a disconnect.
  Message timestamps determine the display order. DMs sync directly between
  their two participants.
- **Typing indicators** are ephemeral pulses gossiped between peers — never
  stored, and they fade a few seconds after typing stops.
- **Images/files** are stored on the node that sent them
  (`data/blobs/<id>`); the recipient's Cove node fetches linked friends'
  attachments for the browser. If the sender's node is offline, the blob is unavailable
  until it comes back. Caps: 25 MB images, 2 GB files.
- **Calls** are mesh WebRTC (audio-first, 2–5 people): one peer connection
  per participant, signaling through your own node. No STUN needed — the
  tailnet provides the routes. Screen sharing, green talking rings, and
  floating/resizable video tiles (Hyprland-style) included.

## Systemd (optional)

`~/.config/systemd/user/cove.service`:

```ini
[Unit]
Description=cove chat node
After=network.target tailscaled.service

[Service]
ExecStart=%h/Documents/cove/release/cove
Environment=COVE_DATA=%h/Documents/cove/data
Restart=on-failure

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload && systemctl --user enable --now cove
```

## Development

```sh
./release/cove &          # node on :8080
cd web && npm run dev   # vite on :5173, proxies /api /blobs /ws to :8080
```

After building the frontend, run `go test -race ./...` to check sync, DM
filtering, and call signaling with in-process peers.

## Layout

```
main.go                  startup wiring: env, embedded UI, listener
internal/node/           node core: HTTP API, UI websocket, peer sync, calls, blobs
internal/store/          SQLite persistence and the shared models
internal/tailscale/      tailscale CLI wrappers (status, peers, serve URL)
internal/ids/            UUIDv7 and random-hex id helpers
web/src/
  App.jsx                app shell: boot, websocket, routing between views
  state/                 useMessages, useTyping (app-level state hooks)
  lib/                   api, audio, settings, collections (non-UI modules)
  components/            icons, boot screens
  features/chat/         Chat, ChatHeader, MessageList, Message, AttachmentTray, Lightbox
  features/call/         CallPanel (WebRTC mesh), ParticipantTile, CallDock, VolumePopover,
                         useCallAudio, useFloatingWindows
  features/settings/     Settings, PeersSection, Toggle, useAudioTest
  features/onboarding/   Onboarding, KeyGate
  features/sidebar/      Sidebar
```
