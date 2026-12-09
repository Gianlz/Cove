package main

import (
	"testing"
	"time"
)

func TestGossipMessage(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	linkNodes(t, a, b)

	aUI := uiConnect(t, a)
	bUI := uiConnect(t, b)

	aUI.WriteJSON(map[string]any{"type": "message", "channel_id": "c1", "body": "hello tailnet"})

	// sender's own tab gets the echo…
	evt := uiWait(t, aUI, "message")
	msg := evt["message"].(map[string]any)
	if msg["body"] != "hello tailnet" {
		t.Fatalf("echo body: %v", msg["body"])
	}
	// …and the peer's tab gets it live via gossip
	evt = uiWait(t, bUI, "message")
	msg = evt["message"].(map[string]any)
	if msg["body"] != "hello tailnet" || msg["sender_name"] != "alice" {
		t.Fatalf("gossiped message: %+v", msg)
	}
}

func TestBackfillAfterDisconnect(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	linkNodes(t, a, b)

	aUI := uiConnect(t, a)
	bUI := uiConnect(t, b)

	// who dials matters: pause that side's loop so the link stays down
	// while we send, then bring it back up.
	dialer, listener := a, b
	if b.userID < a.userID {
		dialer, listener = b, a
	}
	dialer.peers.stopDialLoop(listener.userID)
	dialer.peers.mu.Lock()
	c := dialer.peers.conns[listener.userID]
	dialer.peers.mu.Unlock()
	if c == nil {
		t.Fatal("no live peer conn to close")
	}
	c.conn.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		dialer.peers.mu.Lock()
		gone := dialer.peers.conns[listener.userID] == nil
		dialer.peers.mu.Unlock()
		if gone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("conn never unregistered")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// send while the link is down: stored locally, gossip goes nowhere
	aUI.WriteJSON(map[string]any{"type": "message", "channel_id": "c1", "body": "while offline"})
	uiWait(t, aUI, "message") // local echo

	// drop the link back in: reconnect + backfill must deliver to b
	dialer.peers.spawnDialLoop(listener.userID)
	waitConnected(t, a, b)
	waitConnected(t, b, a)

	evt := uiWait(t, bUI, "message")
	msg := evt["message"].(map[string]any)
	if msg["body"] != "while offline" {
		t.Fatalf("backfilled message: %+v", msg)
	}
}

func TestDMFiltering(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	c := newTestNode(t, "carol")
	linkNodes(t, a, b)
	linkNodes(t, b, c)

	aUI := uiConnect(t, a)
	bUI := uiConnect(t, b)
	cUI := uiConnect(t, c)

	// alice opens a DM with bob
	code, out := apiObj(t, a, "POST", "/api/dm", map[string]any{"user_id": b.userID})
	if code != 200 {
		t.Fatalf("openDM: %d %v", code, out)
	}
	chID := out["id"].(string)

	aUI.WriteJSON(map[string]any{"type": "message", "channel_id": chID, "body": "psst"})
	evt := uiWait(t, bUI, "message")
	if evt["message"].(map[string]any)["body"] != "psst" {
		t.Fatalf("DM body: %v", evt["message"])
	}

	// carol is relayed the message but must discard it (not in the pair)
	uiNoEvent(t, cUI, "message", 500*time.Millisecond)
	if cur := c.db.getCursor(b.userID); cur == "" {
		t.Fatal("carol's cursor for bob should have advanced past the discarded DM")
	}
	if msgs, _ := c.db.listMessages(chID, "", 10); len(msgs) != 0 {
		t.Fatalf("carol stored a DM she is not part of: %+v", msgs)
	}
}

func TestCallRosterAndSignals(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	linkNodes(t, a, b)

	aUI := uiConnect(t, a)
	bUI := uiConnect(t, b)

	aUI.WriteJSON(map[string]any{"type": "call.join", "channel_id": "c1"})
	evt := uiWait(t, aUI, "call.start")
	if evt["channel_id"] != "c1" {
		t.Fatalf("call.start channel: %v", evt["channel_id"])
	}
	evt = uiWait(t, bUI, "call.peer-joined")
	peer := evt["peer"].(map[string]any)
	if peer["id"] != a.userID {
		t.Fatalf("peer-joined: %+v", peer)
	}

	// alice -> bob signal
	aUI.WriteJSON(map[string]any{"type": "call.signal", "to": b.userID, "data": map[string]string{"sdp": "offer-1"}})
	evt = uiWait(t, bUI, "call.signal")
	if evt["from"] != a.userID {
		t.Fatalf("signal from: %v", evt["from"])
	}
	if got := evt["data"].(map[string]any)["sdp"]; got != "offer-1" {
		t.Fatalf("signal data: %v", evt["data"])
	}

	// bob -> alice signal
	bUI.WriteJSON(map[string]any{"type": "call.signal", "to": a.userID, "data": map[string]string{"sdp": "answer-1"}})
	evt = uiWait(t, aUI, "call.signal")
	if evt["from"] != b.userID || evt["data"].(map[string]any)["sdp"] != "answer-1" {
		t.Fatalf("reverse signal: %v", evt)
	}

	// alice leaves: bob hears about it
	aUI.WriteJSON(map[string]any{"type": "call.leave", "channel_id": "c1"})
	evt = uiWait(t, bUI, "call.peer-left")
	if evt["user_id"] != a.userID {
		t.Fatalf("peer-left: %v", evt["user_id"])
	}
}

func TestChannelSync(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	linkNodes(t, a, b)

	bUI := uiConnect(t, b)

	code, out := apiObj(t, a, "POST", "/api/channels", map[string]any{"name": "design"})
	if code != 200 {
		t.Fatalf("createChannel: %d %v", code, out)
	}
	newID := out["id"].(string)

	// b's tab hears about it live…
	evt := uiWait(t, bUI, "channel.new")
	ch := evt["channel"].(map[string]any)
	if ch["name"] != "design" || ch["id"] != newID {
		t.Fatalf("synced channel: %+v", ch)
	}
	// …and it is queryable on b
	code, list := apiDo(t, b, "GET", "/api/channels", nil)
	if code != 200 {
		t.Fatalf("listChannels: %d", code)
	}
	arr, ok := list.([]any)
	if !ok {
		t.Fatalf("channel list is %T", list)
	}
	for _, raw := range arr {
		if raw.(map[string]any)["id"] == newID {
			return // synced and queryable
		}
	}
	t.Fatalf("new channel missing from b's list: %+v", arr)
}

func TestPeerOfflinePresence(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	aUI := uiConnect(t, a)

	// link by hand: alice dials bob (alice must be the lower id for the loop)
	if a.userID > b.userID {
		a, b = b, a // swap roles so a dials
		aUI = uiConnect(t, a)
	}
	a.db.addFriend(Friend{ID: b.userID, Name: b.userName, Addr: b.addr})
	b.db.addFriend(Friend{ID: a.userID, Name: a.userName, Addr: a.addr})
	a.peers.spawnDialLoop(b.userID)

	evt := uiWait(t, aUI, "peer.online")
	f := evt["friend"].(map[string]any)
	if f["id"] != b.userID {
		t.Fatalf("peer.online: %+v", f)
	}

	// kill the link: alice's tab should hear peer.offline
	a.peers.mu.Lock()
	c := a.peers.conns[b.userID]
	a.peers.mu.Unlock()
	a.peers.stopDialLoop(b.userID) // stay down
	c.conn.Close()

	evt = uiWait(t, aUI, "peer.offline")
	if evt["friend"].(map[string]any)["id"] != b.userID {
		t.Fatalf("peer.offline: %v", evt["friend"])
	}
}
