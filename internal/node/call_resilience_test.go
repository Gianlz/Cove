package node

import (
	"fmt"
	"testing"
)

// closeLink kills the live link from->to, the way a network blip would.
func closeLink(t *testing.T, from, to *testNode) {
	t.Helper()
	from.peers.mu.Lock()
	c := from.peers.conns[to.userID]
	from.peers.mu.Unlock()
	if c == nil {
		t.Fatalf("no live link %s -> %s to close", from.userName, to.userName)
	}
	c.close()
}

// After a link blip the nodes reconnect, and both users are still in the
// call. Each node must learn again that the other is in the call, otherwise
// the call UI keeps showing the peer as gone and tears down its WebRTC link.
func TestCallRosterRestoredAfterLinkBlip(t *testing.T) {
	a, b := newTestNode(t, "alice"), newTestNode(t, "bob")
	linkNodes(t, a, b)
	aUI, bUI := uiConnect(t, a), uiConnect(t, b)

	aUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
	uiWait(t, aUI, "call.start")
	uiWait(t, bUI, "call.peer-joined")
	bUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
	uiWait(t, bUI, "call.start")
	uiWait(t, aUI, "call.peer-joined")

	closeLink(t, a, b)
	uiWait(t, aUI, "call.peer-left")
	uiWait(t, bUI, "call.peer-left")
	waitConnected(t, a, b)
	waitConnected(t, b, a)

	uiWait(t, aUI, "call.peer-joined") // bob is still in the call
	uiWait(t, bUI, "call.peer-joined") // alice is still in the call
}

// After a link blip both users are still in the call, so a WebRTC signal sent
// from one to the other must still be delivered.
func TestCallSignalsFlowAfterLinkBlip(t *testing.T) {
	a, b := newTestNode(t, "alice"), newTestNode(t, "bob")
	linkNodes(t, a, b)
	aUI, bUI := uiConnect(t, a), uiConnect(t, b)

	aUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
	uiWait(t, aUI, "call.start")
	uiWait(t, bUI, "call.peer-joined")
	bUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
	uiWait(t, bUI, "call.start")
	uiWait(t, aUI, "call.peer-joined")

	closeLink(t, a, b)
	uiWait(t, aUI, "call.peer-left")
	uiWait(t, bUI, "call.peer-left")
	waitConnected(t, a, b)
	waitConnected(t, b, a)

	// the UI only signals peers in its roster, so wait for bob to reappear
	uiWait(t, aUI, "call.peer-joined")
	aUI.WriteJSON(map[string]any{"type": "call.signal", "to": b.userID, "data": map[string]string{"sdp": "offer-after-blip"}})
	evt := uiWait(t, bUI, "call.signal")
	if evt["from"] != a.userID {
		t.Fatalf("signal from: %v", evt["from"])
	}
}

// ICE trickles one signal per candidate, so a call opens with a burst of
// signals. They must arrive complete and in order, and the burst must not
// take the peer link (and with it the call) down.
func TestCallSignalBurstIsOrderedAndKeepsLink(t *testing.T) {
	for _, burst := range []int{24, 48, 64} {
		t.Run(fmt.Sprintf("burst_%d", burst), func(t *testing.T) {
			a, b := newTestNode(t, "alice"), newTestNode(t, "bob")
			linkNodes(t, a, b)
			aUI, bUI := uiConnect(t, a), uiConnect(t, b)

			aUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
			uiWait(t, aUI, "call.start")
			uiWait(t, bUI, "call.peer-joined")
			bUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
			uiWait(t, bUI, "call.start")
			uiWait(t, aUI, "call.peer-joined")

			for i := 0; i < burst; i++ {
				aUI.WriteJSON(map[string]any{"type": "call.signal", "to": b.userID, "data": map[string]int{"seq": i}})
			}
			for i := 0; i < burst; i++ {
				evt := uiWait(t, bUI, "call.signal")
				if got := int(evt["data"].(map[string]any)["seq"].(float64)); got != i {
					t.Fatalf("signal %d arrived as %d: lost or reordered", i, got)
				}
			}

			a.peers.mu.Lock()
			alive := a.peers.conns[b.userID] != nil
			a.peers.mu.Unlock()
			if !alive {
				t.Fatal("signal burst took the peer link down")
			}
		})
	}
}
