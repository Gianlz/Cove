package node

import (
	"testing"
	"time"
)

// connTo returns n's registered link to other (nil if none).
func connTo(n, other *testNode) *peerConn {
	n.peers.mu.Lock()
	defer n.peers.mu.Unlock()
	return n.peers.conns[other.userID]
}

// A friend whose process was killed leaves a half-dead link on our side: we
// only notice after the QUIC idle timeout. When the friend restarts and dials
// again, the new link must replace the stale one right away. Otherwise they
// stay offline (and out of calls) until the stale link times out.
func TestRestartedFriendReplacesStaleLink(t *testing.T) {
	a, b := newTestNode(t, "alice"), newTestNode(t, "bob")
	linkNodes(t, a, b)

	// lo is the side that always dials; hi accepts. The dialer restarts.
	lo, hi := a, b
	if hi.userID < lo.userID {
		lo, hi = hi, lo
	}
	staleAtHi := connTo(hi, lo)
	if staleAtHi == nil {
		t.Fatal("no link to start with")
	}

	// "Restart" the dialer: it forgets its old link without closing it, so
	// hi still holds the old one, as it would after a killed process.
	lo.peers.mu.Lock()
	delete(lo.peers.conns, hi.userID)
	lo.peers.mu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if c := connTo(hi, lo); c != nil && c != staleAtHi {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the acceptor kept the stale link and rejected the restarted friend's new one")
}

// Quitting the process must tell every friend goodbye, so they see us offline
// at once instead of after the QUIC idle timeout. Shutdown is idempotent
// because the test cleanup stops the peer manager again.
func TestShutdownSaysGoodbye(t *testing.T) {
	a, b := newTestNode(t, "alice"), newTestNode(t, "bob")
	linkNodes(t, a, b)
	bUI := uiConnect(t, b)
	uiWait(t, bUI, "call.rosters") // the node adds the socket to its hub right before this event

	a.Shutdown()
	a.Shutdown()

	evt := uiWait(t, bUI, "peer.offline")
	if f := evt["friend"].(map[string]any); f["id"] != a.userID {
		t.Fatalf("peer.offline for %v, want %s", f["id"], a.userID)
	}
}

// A friend in the call whose link is replaced must stay in our roster and be
// reachable by signals over the new one.
func TestRestartedFriendRejoinsCall(t *testing.T) {
	a, b := newTestNode(t, "alice"), newTestNode(t, "bob")
	linkNodes(t, a, b)
	aUI, bUI := uiConnect(t, a), uiConnect(t, b)

	aUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
	uiWait(t, aUI, "call.start")
	uiWait(t, bUI, "call.peer-joined")
	bUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
	uiWait(t, bUI, "call.start")
	uiWait(t, aUI, "call.peer-joined")

	lo, hi, loUI, hiUI := a, b, aUI, bUI
	if hi.userID < lo.userID {
		lo, hi, loUI, hiUI = hi, lo, hiUI, loUI
	}
	stale := connTo(hi, lo)
	lo.peers.mu.Lock()
	delete(lo.peers.conns, hi.userID)
	lo.peers.mu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for connTo(lo, hi) == nil || connTo(hi, lo) == stale || connTo(hi, lo) == nil {
		if time.Now().After(deadline) {
			t.Fatal("the link was never replaced")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(2 * hi.callGrace) // the re-announce must have cancelled the hold

	loUI.WriteJSON(map[string]any{"type": "call.signal", "to": hi.userID, "data": map[string]string{"sdp": "offer-after-restart"}})
	if evt := uiWait(t, hiUI, "call.signal"); evt["from"] != lo.userID {
		t.Fatalf("signal from: %v", evt["from"])
	}
}
