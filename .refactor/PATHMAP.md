# Path map (old -> new)
db.go -> internal/store/{db,models,friends,channels,messages,sync}.go (openDB->store.Open; DB/Friend/Channel/Message/BlobInfo -> store.*; used DB methods exported)
db_test.go -> internal/store/db_test.go
discovery.go -> internal/tailscale/tailscale.go (CLI wrappers) + internal/node/discover.go (discoverPeerAddr, scanTailnet)
discovery_test.go -> internal/tailscale/serve_test.go
helpers.go -> internal/ids/ids.go (newID->ids.New, randomHex->ids.RandomHex), internal/node/httputil.go; getEnv -> main.go
node.go -> internal/node/{node,calls}.go ; newNode -> node.New
peer.go -> internal/node/{peer,peer_conn,gossip}.go
api.go, blobs.go, ws.go -> internal/node/
main.go (mux, requireKey, wsHub) -> internal/node/routes.go (Mux(dist fs.FS))
version.go -> deleted (unused)
*_test.go (blobs, helpers, peer) -> internal/node/
web/src/api.js,audio.js,settings.js -> web/src/lib/
web/src/components/{Chat,Message,Lightbox}.jsx -> web/src/features/chat/ (+ attachments.js, format.js extracted from Chat.jsx)
web/src/components/CallPanel.jsx -> web/src/features/call/
web/src/components/{Onboarding,KeyGate}.jsx -> web/src/features/onboarding/
web/src/components/Settings.jsx -> web/src/features/settings/ ; Sidebar.jsx -> web/src/features/sidebar/
web/src/components/icons.jsx stays
graphify-out/ -> untracked (now in .gitignore)

## Web component splits (second pass)
CallPanel.jsx -> CallPanel.jsx (WebRTC orchestration) + ParticipantTile.jsx, CallDock.jsx, VolumePopover.jsx, useFloatingWindows.js (tiles/dock gestures), useCallAudio.js (audio graph, speaking, playback volume)
Chat.jsx -> Chat.jsx (composer/send) + ChatHeader.jsx, MessageList.jsx, AttachmentTray.jsx, useChatScroll.js, attachments.js, format.js
Settings.jsx -> Settings.jsx + Toggle.jsx, PeersSection.jsx, useAudioTest.js, styles.js
App.jsx -> App.jsx + state/useMessages.js, state/useTyping.js, lib/collections.js, components/screens.jsx
