# AUDIT (preliminary, Phase 3 partial)
Tools run: gofmt, go vet (clean), staticcheck (2 findings). Not yet run: knip/eslint/prettier for web, manual read of peer.go/db.go/Chat.jsx/CallPanel.jsx.

## A. Safe cleanup
- version.go:12,14 buildStamp/buildVersion unused (leftover from auto-update removal, commit 0d4ff86). Only external reference would be `-ldflags -X main.buildStamp`; no build script uses it. Remove after repo-wide grep.
- version.go: not gofmt-formatted (missing trailing newline).
- graphify-out/ (29 files) is tracked in git although tooling output; no source references. Candidate for `git rm --cached` + .gitignore. Needs your OK (repo content, not code).
- Flat `package main` with 15 files at repo root (api, blobs, db, discovery, helpers, main, node, peer, ws, version).
- web: no linter/formatter/type checker configured; CallPanel.jsx (832 lines) and Chat.jsx (538) are the large files.

## B. Bugs/risks (report only)
- None confirmed yet; pending manual read of peer.go (auth/key handling), ws.go, blobs.go.

## C. Needs a decision
- Go layout: moving to cmd/ + internal/ needs `main.go` kept beside `web/` for `//go:embed all:web/dist`.
