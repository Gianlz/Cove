# PLAN (executed)
Layout chosen per user ("full reorganization, keep it working"): conventional Go layout, main.go stays at repo root for //go:embed and `go build -o cove .`.
Go: internal/{ids,tailscale,store,node}. node/peers/hub stay in one package (Node<->Hub<->PeerMgr are mutually referencing; splitting would need interfaces = logic change).
Web: lib/ + features/<name>/ + components/icons.jsx.
Order: judge+harness -> gofmt -> dead code -> gitignore -> ids/tailscale -> store -> node -> file splits -> web moves -> prettier -> chat helper extraction.
Not done (low-confidence, no JS tests): splitting CallPanel.jsx (864 lines, one component with ~20 refs) and the Chat component body into hooks/subcomponents.
