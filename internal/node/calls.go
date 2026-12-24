package node

import (
	"encoding/json"
	"time"

	"cove/internal/logging"
	"cove/internal/store"
	"cove/internal/telemetry"
)

// ---- calls (roster is gossiped; media is UI-to-UI WebRTC) ----

// defaultCallGrace is how long a call survives a dropped connection (a friend's
// link, or our own UI socket) before the participant is removed. Media is
// direct between browsers and usually keeps flowing through such a blip.
const defaultCallGrace = 12 * time.Second

// callPeer is one friend in a call roster. Session names their browser's call
// instance: a new value means they rejoined with fresh WebRTC state.
type callPeer struct {
	store.Friend
	Session string `json:"session,omitempty"`
}

func (n *Node) sendCallRosters(c *UIClient) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.hub.add(c)
	c.sendEvent(map[string]any{"type": "call.rosters", "rooms": n.calls})
}

// joinCall puts this UI socket in a call. resume means the browser never left
// its call (only the socket dropped), so friends must not see a leave/join.
func (n *Node) joinCall(c *UIClient, chID, session string, resume bool) {
	n.mu.Lock()
	if resume {
		switch {
		case n.callRoom == chID && n.callSession == session:
			n.stopCallDetach()
			n.callOwner = c
			n.sendCallStart(c, chID)
		case n.callRoom != "":
			c.sendEvent(map[string]any{"type": "call.ended"})
		default:
			// we no longer hold that call: the browser has to start over
			c.sendEvent(map[string]any{"type": "call.expired", "channel_id": chID})
		}
		n.mu.Unlock()
		return
	}
	if n.callOwner != nil {
		n.mu.Unlock()
		c.sendEvent(map[string]any{"type": "error", "message": "leave your current call before joining another"})
		return
	}
	old := ""
	if n.callRoom != "" { // a dropped call still waiting out its grace period
		old = n.endCall()
	}
	n.callOwner, n.callRoom, n.callSession = c, chID, session
	telemetry.CallEvents.WithLabelValues("join").Inc()
	logging.Audit("call.joined", logging.OK, "actor", n.identity().ID, "target", chID)
	n.updateCallGauge()
	n.sendCallStart(c, chID)
	n.mu.Unlock()
	if old != "" {
		n.peers.gossipCall(old, "leave", "")
	}
	n.peers.gossipCall(chID, "join", session)
}

// sendCallStart requires n.mu.
func (n *Node) sendCallStart(c *UIClient, chID string) {
	roster := make([]callPeer, 0, len(n.calls[chID]))
	for _, p := range n.calls[chID] {
		roster = append(roster, p)
	}
	c.sendEvent(map[string]any{"type": "call.start", "channel_id": chID, "peers": roster})
}

func (n *Node) leaveCall(c *UIClient, chID string) {
	n.mu.Lock()
	if n.callOwner != c || (chID != "" && chID != n.callRoom) {
		n.mu.Unlock()
		return
	}
	chID = n.endCall()
	n.mu.Unlock()
	n.peers.gossipCall(chID, "leave", "")
}

// detachCall keeps the call of a dropped UI socket for the grace period, so
// the browser can reconnect and resume it.
func (n *Node) detachCall(c *UIClient) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.callOwner != c {
		return
	}
	n.callOwner = nil
	var t *time.Timer
	t = time.AfterFunc(n.callGrace, func() {
		n.mu.Lock()
		if n.callDetach != t {
			n.mu.Unlock()
			return
		}
		chID := n.endCall()
		n.mu.Unlock()
		n.peers.gossipCall(chID, "leave", "")
	})
	n.callDetach = t
}

// endCall clears our own call and returns its room; requires n.mu.
func (n *Node) endCall() string {
	n.stopCallDetach()
	chID := n.callRoom
	n.callOwner, n.callRoom, n.callSession = nil, "", ""
	telemetry.CallEvents.WithLabelValues("leave").Inc()
	logging.Audit("call.left", logging.OK, "actor", n.identity().ID, "target", chID)
	n.updateCallGauge()
	return chID
}

// stopCallDetach requires n.mu.
func (n *Node) stopCallDetach() {
	if n.callDetach != nil {
		n.callDetach.Stop()
		n.callDetach = nil
	}
}

func (n *Node) canSendSignal(c *UIClient, to, chID string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	_, joined := n.calls[n.callRoom][to]
	return n.callOwner == c && joined && (chID == "" || chID == n.callRoom)
}

func (n *Node) deliverSignal(from, chID string, data json.RawMessage) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, joined := n.calls[n.callRoom][from]; n.callOwner != nil && joined && (chID == "" || chID == n.callRoom) {
		n.callOwner.sendEvent(map[string]any{
			"type": "call.signal", "channel_id": n.callRoom, "from": from, "data": data,
		})
	}
}

func (n *Node) peerCallEvent(chID, peerID, action, session string) {
	if chID == "" || !channelForUser(chID, n.identity().ID) || !channelForUser(chID, peerID) {
		return
	}
	if action == "join" {
		f, err := n.db.FriendByID(peerID)
		if err != nil || f == nil {
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		n.releaseHold(chID, peerID)
		if n.calls[chID] == nil {
			n.calls[chID] = map[string]callPeer{}
		}
		if old, joined := n.calls[chID][peerID]; !joined || old.Session != session {
			p := callPeer{Friend: *f, Session: session}
			n.calls[chID][peerID] = p
			n.updateCallGauge()
			n.hub.broadcastUI(map[string]any{"type": "call.peer-joined", "channel_id": chID, "peer": p})
		}
	} else if action == "leave" {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.removeCallPeer(chID, peerID)
	}
}

// removeCallPeer requires n.mu.
func (n *Node) removeCallPeer(chID, peerID string) {
	n.releaseHold(chID, peerID)
	if _, joined := n.calls[chID][peerID]; !joined {
		return
	}
	delete(n.calls[chID], peerID)
	if len(n.calls[chID]) == 0 {
		delete(n.calls, chID)
	}
	n.updateCallGauge()
	n.hub.broadcastUI(map[string]any{"type": "call.peer-left", "channel_id": chID, "user_id": peerID})
}

// updateCallGauge publishes the participant count; requires n.mu.
func (n *Node) updateCallGauge() {
	total := 0
	for _, room := range n.calls {
		total += len(room)
	}
	if n.callRoom != "" {
		total++
	}
	telemetry.CallParticipants.Set(float64(total))
}

func (n *Node) dropPeerCalls(peerID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for chID := range n.calls {
		n.removeCallPeer(chID, peerID)
	}
}

// holdPeerCalls keeps a friend whose link dropped in their call rosters for
// the grace period; re-announcing the call after reconnecting cancels it.
func (n *Node) holdPeerCalls(peerID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for chID, room := range n.calls {
		key := [2]string{chID, peerID}
		if _, joined := room[peerID]; !joined || n.callHolds[key] != nil {
			continue
		}
		var t *time.Timer
		t = time.AfterFunc(n.callGrace, func() {
			n.mu.Lock()
			defer n.mu.Unlock()
			if n.callHolds[key] == t {
				n.removeCallPeer(key[0], key[1])
			}
		})
		n.callHolds[key] = t
	}
}

// releaseHold requires n.mu.
func (n *Node) releaseHold(chID, peerID string) {
	key := [2]string{chID, peerID}
	if t := n.callHolds[key]; t != nil {
		t.Stop()
		delete(n.callHolds, key)
	}
}
