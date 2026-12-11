# AUDIT
Tools: gofmt, go vet, staticcheck (clean at the end), go test -race, knip, prettier. Manual read: main, node, api, ws, blobs, discovery, most of peer.go. NOT deeply read: CallPanel.jsx, Chat.jsx internals, Settings/Onboarding.

## A. Safe cleanup — done
- version.go dead (buildStamp/buildVersion) removed. gofmt applied. graphify-out/ untracked; .gitignore fixed (two entries were merged on one line). Go split into internal/{ids,tailscale,store,node}; files split by concern. Web grouped by feature, prettier applied, Chat helpers extracted.
## A. Safe cleanup — left alone
- knip: unused exports IconPower, IconCopy, IconCheck (icons.jsx), DEFAULTS (lib/settings.js). Left: icons.jsx holds your WIP edits.
- store.DB.removeFriend is only called from its test (peers use forgetFriend).
- CallPanel.jsx (864 lines) is one component with ~20 refs; Chat.jsx component body ~500 lines. Splitting into hooks/subcomponents without JS tests or browser smoke was judged unsafe.
- Fresh clone: `go build` fails until `web/dist` exists (go:embed) — .gitignore has `!web/dist/.gitkeep` but no .gitkeep is tracked.
## Secrets: none found in git history (no PRIVATE KEY, no key-like literals; update.key/updates/ never committed).
## B. Bugs / risks (reported, NOT fixed)
Evidence for #1: e2e transcript shows node B listing alice as a friend after only A dialed it. Evidence for #2: store.Friend.Addr is set from the peer-supplied hello.Announce (peer.go register).
1. (medium) /peer, /blobs/*, /attachments/* are keyless by design; any host that can reach :8080 can link as a friend (websocket handshake) and read blobs whose 32-hex id it knows. Relies fully on tailnet ACLs / loopback binding. Default COVE_ADDR ":8080" binds all interfaces.
2. (medium) servePeerAttachment fetches http://<friend.Addr>/blobs/<id> where Addr is announced by the peer itself (hello.Announce). A malicious friend could point it at an internal host (SSRF to /blobs/<hex> paths only, GET).
3. (low) UI key compared with `!=` (not constant-time) and accepted via ?key= (lands in URLs/logs/history); the WS only accepts the query key.
4. (low) listFriends runs `tailscale status --json` on every request (no cache/timeout).
5. (low) upload: ParseMultipartForm spools up to 2GB to temp files before the size check by type; an image over 25MB is stored fully before rejection.
6. (low) /api/channels/{id}/messages for an unknown non-DM id returns 200 [] (no 404).
## C. Needs a decision
- Node/Hub/PeerMgr cycle: finer Go packages need interfaces or callbacks (logic change).
- Add JS tests / browser e2e before refactoring CallPanel/Chat further; consider eslint.
- COVE_ADDR default bind (":8080" vs loopback) — behavior change.
