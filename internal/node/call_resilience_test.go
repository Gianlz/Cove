package node

import (
	"fmt"
	"testing"
	"time"

	"github.com/gorilla/websocket"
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

// startCall puts both nodes' UIs in the same call.
func startCall(t *testing.T) (a, b *testNode, aUI, bUI *websocket.Conn) {
	t.Helper()
	a, b = newTestNode(t, "alice"), newTestNode(t, "bob")
	linkNodes(t, a, b)
	aUI, bUI = uiConnect(t, a), uiConnect(t, b)
	aUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1", "session": "a1"})
	uiWait(t, aUI, "call.start")
	uiWait(t, bUI, "call.peer-joined")
	bUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1", "session": "b1"})
	uiWait(t, bUI, "call.start")
	uiWait(t, aUI, "call.peer-joined")
	return a, b, aUI, bUI
}

// A link blip shorter than the grace period must not remove anyone, or the
// call UI tears down WebRTC links that are still carrying audio.
func TestCallSurvivesLinkBlip(t *testing.T) {
	a, b, aUI, bUI := startCall(t)
	closeLink(t, a, b)
	waitConnected(t, a, b)
	waitConnected(t, b, a)
	time.Sleep(2 * a.callGrace)

	// the next call event each UI sees is this signal: no leave before it
	aUI.WriteJSON(map[string]any{"type": "call.signal", "to": b.userID, "data": map[string]string{"sdp": "after-blip"}})
	for {
		var evt map[string]any
		if err := bUI.ReadJSON(&evt); err != nil {
			t.Fatal(err)
		}
		if evt["type"] == "call.peer-left" {
			t.Fatal("peer removed by a short blip")
		}
		if evt["type"] == "call.signal" {
			break
		}
	}
}

// A friend who stays gone is removed once the grace period ends.
func TestCallDropsFriendAfterGrace(t *testing.T) {
	_, b, aUI, _ := startCall(t)
	b.Shutdown()
	uiWait(t, aUI, "call.peer-left")
}

func TestCallResumeAfterUIDrop(t *testing.T) {
	a, _, aUI, bUI := startCall(t)
	aUI.Close()
	again := uiConnect(t, a)
	again.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1", "session": "a1", "resume": true})
	if got := uiWait(t, again, "call.start")["peers"].([]any); len(got) != 1 {
		t.Fatalf("resumed roster: %v", got)
	}
	time.Sleep(2 * a.callGrace)
	uiNoEvent(t, bUI, "call.peer-left", 300*time.Millisecond)
}

func TestCallLeftWhenUINeverReturns(t *testing.T) {
	a, _, aUI, bUI := startCall(t)
	aUI.Close()
	uiWait(t, bUI, "call.peer-left")
	again := uiConnect(t, a)
	again.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1", "session": "a1", "resume": true})
	uiWait(t, again, "call.expired")
}

// A new session means fresh WebRTC state, so friends must be told even though
// the user never left their roster.
func TestCallNewSessionReannounced(t *testing.T) {
	a, _, aUI, bUI := startCall(t)
	aUI.Close()
	again := uiConnect(t, a)
	again.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1", "session": "a2"})
	for {
		evt := uiWait(t, bUI, "call.peer-joined")
		if evt["peer"].(map[string]any)["session"] == "a2" {
			return
		}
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
