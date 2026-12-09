# cove

A small Discord-like chat app for your friends: text channels, DMs, images,
and voice/video calls with screen sharing. Serverless — every friend runs
the same Go binary as a peer node, and the nodes talk to each other over a
[Tailscale](https://tailscale.com) tailnet. No accounts, no invite codes, no
central server. One SQLite file per node; one React SPA embedded in the binary.

## Build

Requires Go 1.24+ and Node 20+ (Node only for the frontend build).

```sh
./build.sh          # builds web/dist, then the ./cove binary
```

Or manually:

```sh
cd web && npm install && npm run build && cd ..
go build -o cove .
```

## Run

```sh
./cove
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
the address bar; from then on just open `http://127.0.0.1:8080`. The key
gates the UI, API, and WebSocket. Paste it into the app if you open it on a
different browser or device.

- **Open the UI on `127.0.0.1` or `localhost`.** Browsers only allow mic and
  camera on secure contexts, and `http://<tailnet-name>` is not one. Calls
  still work: media flows peer-to-peer between browsers; only the UI is
  local.
- First run asks for a username (stored locally), then links friends.
- Data lives in `./data` (SQLite db + `blobs/`). Set `COVE_DATA` to move it.
- Env vars: `COVE_ADDR` (default `:8080`), `COVE_DATA` (default `./data`),
  `COVE_ANNOUNCE` (default: your tailnet DNS name, else `127.0.0.1:<port>`).

## Tailscale: the network, identity, and security boundary

1. Install tailscale on every machine and join the same tailnet.
2. Make sure the ACL allows traffic between friends (e.g. `*:*` within your
   tailnet group, or at least TCP 8080).
3. Start cove. That's it.

cove announces its tailnet DNS name and probes every online tailnet device
for another cove node (`tailscale status --json`). Friends found this way are
added automatically — on first run (Scan button) and on every startup. The
manual "add friend by address" field is the fallback for tailnets where the
CLI isn't installed.

Once two nodes have each other's address, the node with the lower user id
dials the other; reconnection is automatic with backoff. Messages, channels,
call invitations, and WebRTC signaling sync between nodes.

## How data moves

- **Messages/channels** sync peer-to-peer with per-peer cursors and
  backfill; ordering assumes your clocks are NTP-synced.
- **Images/files** are stored on the node that sent them
  (`data/blobs/<id>`); friends fetch the bytes from that node when they view
  the message. If the sender's node is offline, the blob is unavailable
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
ExecStart=%h/Documents/cove/cove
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
./cove &            # node on :8080
cd web && npm run dev   # vite on :5173, proxies /api /blobs /ws to :8080
```

Tests: `go test ./...` (two in-process nodes exercise sync, gossip, DM
filtering, and call signaling).