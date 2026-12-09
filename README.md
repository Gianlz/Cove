# cove

A small Discord-like chat app for your friends: text channels, DMs, images,
voice/video calls, and big-file handoff via [croc](https://getcroc.com).
One Go binary, one SQLite file, one React SPA embedded in the binary.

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

- The **invite code** is printed to the log on first start (or set
  `COVE_INVITE=yourcode`). Friends need it to register.
- Data lives in `./data` (SQLite db + `uploads/`). Set `COVE_DATA` to move it.
- Env vars: `COVE_ADDR` (default `:8080`), `COVE_DATA` (default `./data`),
  `COVE_CROC_BIN` (default `croc`), `COVE_INVITE`.

`croc` must be installed on the server for file transfers (optional —
everything else works without it; file messages just get marked failed).

## HTTPS (required for calls)

Browsers only allow microphone/camera on HTTPS. Easiest: a Cloudflare
quick tunnel — no account, no config:

```sh
cloudflared tunnel --url http://localhost:8080
# → https://<random>.trycloudflare.com  — share this URL with friends
```

For a stable URL, use a named tunnel (see
`cloudflared tunnel --help`), pointing the hostname at `http://localhost:8080`.

## Systemd (optional)

`~/.config/systemd/user/cove.service`:

```ini
[Unit]
Description=cove chat server
After=network.target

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

## Friends: receiving files

File messages show a croc code. Friends run, in a terminal:

```sh
croc <code>
```

(install croc: `curl -L https://getcroc.com/cli/install.sh | bash`).
Codes expire 6 hours after the file is sent; the file is also always
downloadable from the message itself.

## Development

```sh
./cove &            # backend on :8080
cd web && npm run dev   # vite on :5173, proxies /api /uploads /ws to :8080
```

Tests: `go test ./...` (includes a real croc send/receive round-trip;
skipped automatically if croc isn't installed).