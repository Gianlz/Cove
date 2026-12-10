# Graph Report - cove  (2026-12-10)

## Corpus Check
- Corpus is ~23,805 words - fits in a single context window. You may not need a graph.

## Summary
- 384 nodes · 1094 edges · 9 communities (8 shown, 1 thin omitted)
- Extraction: 74% EXTRACTED · 26% INFERRED · 0% AMBIGUOUS · INFERRED: 283 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Community Hubs (Navigation)
- React Interface and Calls
- Server Startup and Discovery
- Storage and Message Delivery
- HTTP and WebSocket Handlers
- Integration Tests and Fixtures
- Peer Signaling and Replication
- Frontend Build and Dependencies
- Architecture and Deployment
- Module Metadata

## God Nodes (most connected - your core abstractions)
1. `Node` - 51 edges
2. `CallPanel()` - 32 edges
3. `DB` - 31 edges
4. `PeerMgr` - 26 edges
5. `Svg()` - 24 edges
6. `channelForUser()` - 18 edges
7. `peerConn` - 18 edges
8. `App()` - 18 edges
9. `Channel` - 17 edges
10. `api()` - 17 edges

## Surprising Connections (you probably didn't know these)
- `UI Key` --conceptually_related_to--> `saveKey()`  [INFERRED]
  README.md → web/src/api.js
- `WebRTC Mesh Calls` --conceptually_related_to--> `CallPanel()`  [INFERRED]
  README.md → web/src/components/CallPanel.jsx
- `Tailscale Serve HTTPS` --conceptually_related_to--> `tailscaleServeURL()`  [INFERRED]
  README.md → discovery.go
- `Tailnet Peer Discovery` --conceptually_related_to--> `tailscalePeers()`  [INFERRED]
  README.md → discovery.go
- `In-Process Peer Tests` --conceptually_related_to--> `TestCallRosterAndSignals()`  [INFERRED]
  README.md → peer_test.go

## Import Cycles
- None detected.

## Communities (9 total, 1 thin omitted)

### Community 0 - "React Interface and Calls"
Cohesion: 0.06
Nodes (76): react, api(), clearKey(), getKey(), saveKey(), App(), connect(), EMPTY_DRAFT (+68 more)

### Community 1 - "Server Startup and Discovery"
Cohesion: 0.06
Nodes (22): inlineMIME(), errNotFound, meOut, MeUser, peerErr, tsPeerInfo, tsServeStatus, tsStatus (+14 more)

### Community 2 - "Storage and Message Delivery"
Cohesion: 0.08
Nodes (16): BlobInfo, Channel, channelOut, DB, Friend, Message, dmChannelID(), dmPair() (+8 more)

### Community 3 - "HTTP and WebSocket Handlers"
Cohesion: 0.13
Nodes (10): log500(), Hub, Node, UIClient, uiEvent, httpError(), jsonDecode(), writeJSON() (+2 more)

### Community 4 - "Integration Tests and Fixtures"
Cohesion: 0.16
Nodes (31): testNode, TestCursorsAndFriends(), testDB(), TestDMChannelIDDeterministic(), TestEmptyListsAreNeverNil(), TestInsertMessageBlobRoundTrip(), TestInsertMessageDedupe(), TestMessagesAfterAndListMessages() (+23 more)

### Community 5 - "Peer Signaling and Replication"
Cohesion: 0.17
Nodes (4): peerConn, PeerMgr, peerMsg, channelForUser()

### Community 6 - "Frontend Build and Dependencies"
Cohesion: 0.11
Nodes (21): Vite Development Proxy, react-dom, tailwindcss, @tailwindcss/vite, vite, @vitejs/plugin-react, dependencies, react@^19.3.1 (+13 more)

### Community 7 - "Architecture and Deployment"
Cohesion: 0.10
Nodes (15): build.sh script, Cove, Direct Messages, Embedded React SPA, Peer Node, Screen Sharing, SQLite Storage, Systemd User Service (+7 more)

## Knowledge Gaps
- **8 isolated node(s):** `cove`, `SQLite Storage`, `Direct Messages`, `Screen Sharing`, `Systemd User Service` (+3 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 55 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **1 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `CallPanel()` connect `React Interface and Calls` to `Architecture and Deployment`?**
  _High betweenness centrality (0.300) - this node is a cross-community bridge._
- **Are the 3 inferred relationships involving `CallPanel()` (e.g. with `WebRTC Mesh Calls` and `receiveSignal()`) actually correct?**
  _`CallPanel()` has 3 INFERRED edges - model-reasoned connections that need verification._
- **What connects `cove`, `SQLite Storage`, `Direct Messages` to the rest of the system?**
  _8 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `React Interface and Calls` be split into smaller, more focused modules?**
  _Cohesion score 0.06074561403508772 - nodes in this community are weakly interconnected._
- **Why does `Node` connect `HTTP and WebSocket Handlers` to `Server Startup and Discovery`, `Storage and Message Delivery`, `Integration Tests and Fixtures`, `Peer Signaling and Replication`?**
  _High betweenness centrality (0.295) - this node is a cross-community bridge._
- **Should `Server Startup and Discovery` be split into smaller, more focused modules?**
  _Cohesion score 0.05683563748079877 - nodes in this community are weakly interconnected._
- **Why does `WebRTC Mesh Calls` connect `Architecture and Deployment` to `React Interface and Calls`, `HTTP and WebSocket Handlers`?**
  _High betweenness centrality (0.282) - this node is a cross-community bridge._
## Extraction Notes

- The diagnostic flagged 100 raw edges with an unresolved endpoint and 20 relationships sharing an endpoint pair in the undirected build. The graph may omit some relationships.
- The structural extractor skipped `web/src/styles.css` and found no symbols in `go.mod`, `web/src/main.jsx`, and `web/vite.config.js`. Other files can still reference those paths.
- Structural extraction used 0 model tokens. The agent interface did not report semantic token usage, so the recorded token totals exclude that pass.
- `graphify-out/` is in the Git working tree and appears in `git status`. The directory can be ignored locally or selected outputs can be committed for sharing. [Graphify team workflows](https://docs.graphify.com/guides/team-workflows)
