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
- No JS tests; UI behavior is proven only by byte-identical bundles (moves, formatting) and the near-identical unminified diff. No real-browser smoke test was run.
- Not exercised by harness: tailscale-present paths (PATH had no tailscale), peer backfill/reconnect after offline (covered by existing Go tests only), uploads >25MB.
## Before -> after
- Go: 15 root files -> main.go + 4 internal packages (27 files incl. tests). Tracked files 68 -> 59 (graphify-out removed, version.go removed). Lint: gofmt 1 -> 0, staticcheck 2 -> 0.
## Skipped
- CallPanel.jsx / Chat component splitting (see AUDIT). Unused icon exports left (your WIP area).
## Next
- B findings in AUDIT.md can be fixed one per commit with tests on request. Decide whether to keep .refactor/ in the repo.
