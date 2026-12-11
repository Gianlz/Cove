package node

import (
	"encoding/json"

	"cove/internal/logging"
	"cove/internal/store"
	"cove/internal/telemetry"
)

// ---- calls (roster is gossiped; media is UI-to-UI WebRTC) ----

func (n *Node) sendCallRosters(c *UIClient) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.hub.add(c)
	c.sendEvent(map[string]any{"type": "call.rosters", "rooms": n.calls})
}

func (n *Node) joinCall(c *UIClient, chID string) {
	n.mu.Lock()
	if n.callOwner != nil {
		n.mu.Unlock()
		c.sendEvent(map[string]any{"type": "error", "message": "leave your current call before joining another"})
		return
	}
	n.callOwner, n.callRoom = c, chID
	telemetry.CallEvents.WithLabelValues("join").Inc()
	logging.Audit("call.joined", logging.OK, "actor", n.identity().ID, "target", chID)
	n.updateCallGauge()
	roster := make([]store.Friend, 0, len(n.calls[chID]))
	for _, f := range n.calls[chID] {
		roster = append(roster, f)
	}
	c.sendEvent(map[string]any{"type": "call.start", "channel_id": chID, "peers": roster})
	n.mu.Unlock()
	n.peers.gossipCall(chID, "join")
}

func (n *Node) leaveCall(c *UIClient, chID string) {
	n.mu.Lock()
	if n.callOwner != c || (chID != "" && chID != n.callRoom) {
		n.mu.Unlock()
		return
	}
	chID = n.callRoom
	n.callOwner, n.callRoom = nil, ""
	telemetry.CallEvents.WithLabelValues("leave").Inc()
	logging.Audit("call.left", logging.OK, "actor", n.identity().ID, "target", chID)
	n.updateCallGauge()
	n.mu.Unlock()
	n.peers.gossipCall(chID, "leave")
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

func (n *Node) peerCallEvent(chID, peerID, action string) {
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
		if n.calls[chID] == nil {
			n.calls[chID] = map[string]store.Friend{}
		}
		if _, joined := n.calls[chID][peerID]; !joined {
			n.calls[chID][peerID] = *f
			n.updateCallGauge()
			n.hub.broadcastUI(map[string]any{"type": "call.peer-joined", "channel_id": chID, "peer": f})
		}
	} else if action == "leave" {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.removeCallPeer(chID, peerID)
	}
}

// removeCallPeer requires n.mu.
func (n *Node) removeCallPeer(chID, peerID string) {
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
	if n.callOwner != nil {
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
