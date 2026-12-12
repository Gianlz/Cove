# cove

A small Discord-like chat app for your friends: text channels, DMs, images,
and voice/video calls with screen sharing. Serverless — every friend runs
the same Go binary as a peer node, and the nodes talk to each other directly
over IPv6 (QUIC, mutually authenticated, with UDP hole punching). No accounts,
no central server, no VPN. One SQLite file per node; one React SPA embedded in the binary.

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

The log prints your fingerprint, your global IPv6 addresses, your **UI key**,
and a ready-to-open URL:

```
cove node: UI on 127.0.0.1:8080, peers on udp [::]:8080 (data: ./data)
  fingerprint: 4q7z…
  reachable at: [2001:db8:1::42]:8080
  UI key:   8f2c…
  open:     http://127.0.0.1:8080/?key=8f2c…
```

Open that URL once. The app stores the key in the browser and strips it from
the address bar. The key gates the UI, API, and WebSocket. The UI listens on
loopback only (`COVE_ADDR`), which also gives you microphone and camera access.

- Microphone and camera need a secure context: `http://127.0.0.1` / `localhost`
  qualify, other addresses do not. To open the UI from another device or by
  hostname, set `COVE_ADDR=:8080` to listen beyond loopback. The UI is served over
  HTTPS by default with an auto-generated self-signed certificate stored in
  the data dir (accept the browser warning once per device); `COVE_UI_TLS=0`
  switches to plain http. The UI is gated by
  the UI key either way.
- First run asks for a username (stored locally), then you link friends (see
  *Networking* below).
- Data (SQLite db + `blobs/`, your identity and UI key) lives in a fixed per-user
  folder (`~/.config/cove`, `~/Library/Application Support/cove`, or
  `%AppData%\cove`), so it does not matter where you start Cove from. A `./data`
  folder that already holds a database in the launch directory keeps being
  used. Set `COVE_DATA` to choose another place.
- Env vars: `COVE_ADDR` (UI, default `127.0.0.1:8080`), `COVE_PEER_ADDR`
  (friends, QUIC/UDP, default `[::]:8080`), `COVE_DATA` (see above),
  `COVE_UI_TLS=0` (plain http UI instead of HTTPS), `COVE_AUTO_INTRODUCE=0` (don't
  introduce your friends to each other).

## Updates

The binary keeps itself current. On start it checks the latest GitHub release;
if it is newer, Cove downloads it, verifies its SHA-256 against the release's
`SHA256SUMS`, replaces the old file and starts the new version (a couple of
seconds, once per release). There is nothing to configure. If you are offline,
GitHub is unreachable, or the install folder is not writable, Cove just starts
the version you have. Builds that are not an exact release tag (`./build.sh` on
an untagged or modified tree) never update themselves. `cove --version` prints
the version.

To publish a release (tag first, so the build knows its version):

```sh
git tag -a vX.Y.Z -m "Cove vX.Y.Z" && git push origin main vX.Y.Z
./build.sh all      # embeds the tag, writes release/SHA256SUMS
gh release create vX.Y.Z release/cove-* release/cove.exe release/SHA256SUMS --title "Cove vX.Y.Z" --notes "..."
```

Updates trust HTTPS to github.com and the checksum file, so keep 2FA on the
GitHub account that owns the repository.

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
Each node only sees its own logs; nothing is sent to friends.

## Networking: direct IPv6 P2P

**Requirements:** a global IPv6 address on every node (check the startup log;
most home ISPs provide one even behind IPv4 CGNAT) and outbound UDP. There is
no IPv4 fallback and no relay: a friend without IPv6 cannot connect.

1. **One link is enough.** In *Settings → Friends*, copy your invite code and
   send it to a friend. When they paste it, they connect to you and you do
   nothing: you accept them automatically, and they are introduced to all of
   your friends (and your friends to them), so the group becomes one mesh.
   The code holds your user id, key fingerprint, current IPv6 addresses, and a
   secret invite token.
2. **Authentication.** Every node has an ed25519 identity and every link is
   QUIC + mutual TLS 1.3. The joiner pins your key from the code; you pin
   theirs when they present your invite token. A caller with neither a pinned
   key nor the token is dropped before anything is processed, and a friend
   cannot claim another friend's user id. Removing a friend un-pins them.
3. **Treat the invite code like a key to the group.** Anyone holding it can
   join, and the new person is introduced to everyone. If it leaks, use
   *New code* (revokes the old one; friends stay connected). Set
   `COVE_AUTO_INTRODUCE=0` to stop introducing your friends to each other.
4. **Firewalls.** Node traffic uses one UDP socket (default port 8080). Once
   two friends know each other, both sides punch toward each other, which
   stateful home-router IPv6 firewalls accept without opening ports. The
   *first* contact is different: you have to reach someone who has never heard
   of you, and they cannot punch toward you yet. If their router drops
   unsolicited inbound UDP, the join stalls: allow inbound UDP on the Cove
   port, or have them paste your code too (then both sides punch).
5. **Address changes.** When your IPv6 prefix changes, Cove tells connected
   friends, and they relay it to each other. If you were offline during a
   change and no mutual friend was online, paste a fresh code.

Upgrading from the Tailscale version: your history and friends list stay, but
friends show *re-link needed* until you exchange codes again. Tailscale is no
longer used or needed.

## How data moves

- **Messages/channels** sync peer-to-peer and catch up after a disconnect.
  Message timestamps determine the display order. DMs sync directly between
  their two participants.
- **Typing indicators** are ephemeral pulses gossiped between peers — never
  stored, and they fade a few seconds after typing stops.
- **Images/files** are stored on the node that sent them
  (`data/blobs/<id>`); your node fetches friends' attachments for the browser
  over the encrypted peer link (resumable). If the sender is offline the app shows
  that; if they deleted the file it says so. Caps: 25 MB images, 2 GB files.
- **Calls** are mesh WebRTC (audio-first, 2–5 people): one peer connection
  per participant, signaling through your own node. No STUN needed — peers
  have global IPv6 addresses. Screen sharing, green talking rings, and
  floating/resizable video tiles (Hyprland-style) included.

## Systemd (optional)

`~/.config/systemd/user/cove.service`:

```ini
[Unit]
Description=cove chat node
After=network-online.target
Wants=network-online.target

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
internal/p2p/            node identity, pinned mutual-TLS over QUIC, IPv6 address discovery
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
