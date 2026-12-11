# Baseline (commit 0d4ff86, branch refactor/clean-rewrite)
Worktree: ../cove-clean-rewrite. User's uncommitted WIP in ../cove/web (CallPanel/Chat/icons) is NOT included.
- go build ./...: ok
- go vet ./...: clean
- go test -count=1 -cover: ok, 63.4% statements
- gofmt -l: version.go (unformatted)
- web: npm ci ok (0 vulns), vite build ok (28 modules; js 286.92kB, css 31.09kB)
- No JS tests, linter, or type checker configured.
- go.sum sha256: 4f9907078fa0ff871f3b6dbcff6ef041cd5d0b87f3a66c9dda24fb6908dfd1ff
- web/package-lock.json sha256: 3f7a4f61e6435e2dc0b048973c5e959799d2fcff4e3385e3288e885a1b4def52
- Go toolchain: ~/.local/go/bin (go1.27.5), not on PATH by default
