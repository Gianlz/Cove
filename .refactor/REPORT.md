# REPORT
Branch `refactor/clean-rewrite` (worktree ../cove-clean-rewrite), base 0d4ff86 + your uncommitted web edits imported as commit 3347e15 (patch sha256 b26f35a5…). ../cove working tree untouched.

## Equivalence evidence (.refactor/judge.sh <old-binary>)
- Go: same 30 test names pass (per-test list diffed), go vet + staticcheck clean, gofmt clean, `go test -race` ok. Coverage 63.4% -> node 62.7 / store 68.2 / tailscale 29.1 (per package).
- Black-box e2e (.refactor/harness): two real nodes on loopback, ~157-line normalized transcript covering every route (auth/no-auth, status codes, headers, bodies), WS events, friend link, channels, messages, typing, attachments (image/text/html through the peer proxy), DMs, calls+signals, friend removal. Identical for new+new, OLD+new, new+OLD (wire-compatible with the pre-refactor binary).
- Web: vite build ok. File moves + prettier: dist js/css byte-identical to the pre-move build. Chat helper extraction: unminified bundles differ only by inlined constant values and a module comment.
- Dependencies: go.mod/go.sum/package*.json unchanged. Cross-compiles for windows and darwin-arm64 build.
- Test edits (git diff -M 0d4ff86 HEAD -- '*_test.go'): only package lines, imports, renamed identifiers (exported DB methods, ids.New, store.*), Mux(fstest.MapFS{}) for mux(), and two local variable renames (ids->idList, newID->newCh). No assertion or expected value changed.
- Secrets scan of full git history: no private keys or key-like literals found. WIP snapshot re-verified unchanged (sha256 b26f35a5...). ./build.sh succeeds from the worktree.
## Low confidence / not covered
- UI judge (.refactor/ui/ui-judge.mjs): headless Chromium with fake mic/camera driving two real nodes; 45 normalized DOM snapshots (key gate, onboarding state, messaging, typing, image/file attachments, lightbox, DM, settings interactions, long history/unread bar, calls with mute/camera/screen share, window drag/resize/maximize, volume popover, dock drag, friend removal). Old binary (original frontend) vs refactored frontend: identical. Deterministic across 3 repeated runs of the old build.
- ESLint (no-undef, no-unused-vars, rules-of-hooks; config outside the repo) caught one missing import mid-refactor (IconArrowDown) that the UI judge had not yet covered, then a scenario was added for it.
- Not covered by the UI judge: boot-error screen, first-run onboarding form, key-gate wrong-key path, drag-and-drop/paste of files, upload failure/retry, reconnect after socket loss, camera-off path with a real peer, >2 participants calls.
- Not exercised by harness: tailscale-present paths (PATH had no tailscale), peer backfill/reconnect after offline (covered by existing Go tests only), uploads >25MB.
## Before -> after
- Go: 15 root files -> main.go + 4 internal packages (27 files incl. tests). Tracked files 68 -> 59 (graphify-out removed, version.go removed). Lint: gofmt 1 -> 0, staticcheck 2 -> 0.
## Component splits (done)
CallPanel 864 -> 434 lines (+5 files), Chat 580 -> 323 (+5), Settings 298 -> 153 (+4), App 501 -> ~410 (+4). Hooks keep the same effect semantics; JSX was moved verbatim into prop-driven components.
## Skipped
- CallPanel WebRTC core (createPeer/receiveSignal/toggles, ~430 lines) left as one orchestrator: its refs and state are mutually dependent; splitting needs multi-peer call tests. Onboarding/Settings peer-add UI duplication not merged. Unused icon exports left.
## Next
- B findings in AUDIT.md can be fixed one per commit with tests on request. Decide whether to keep .refactor/ in the repo.
