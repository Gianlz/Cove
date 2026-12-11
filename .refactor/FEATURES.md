# Feature contract (what must keep working)
- Binary `cove` (`go build -o cove .`), env: COVE_ADDR (:8080), COVE_DATA (./data), COVE_ANNOUNCE. Startup log lines (announce, UI key, open URL) unchanged.
- Keyless: GET /peer (ws, peer protocol v1), GET /blobs/{id}, GET /attachments/{message}/{blob}, static SPA at /.
- Key-gated (X-Cove-Key header or ?key=): /api/me, /api/identity, /api/friends (GET/POST/DELETE {id}), /api/discover, /api/channels (GET/POST), /api/channels/{id}/messages, /api/dm, /api/upload, /ws (query key only).
- WS UI events: message, typing, call.join, call.leave, call.signal -> message, channel.new, typing, call.*, friend.removed, error.
- Data: SQLite schema in internal/store (tables meta, friends, cursors, sync_positions, channels, messages), blobs dir, JSON wire keys unchanged.
- Fragile spots checked: go:embed all:web/dist (main.go stays beside web/), JSON tags on store models (untouched), tailscale CLI via PATH, Tailwind class scanning (moves kept class names), vite entry /src/main.jsx.
