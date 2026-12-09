package main

import (
	"log"
	"sync"
)

// Node is one friend's cove instance: local SQLite, blob store, UI hub, and
// the peer manager that keeps it in sync with the rest of the tailnet.
type Node struct {
	db       *DB
	hub      *Hub
	peers    *PeerMgr
	blobsDir string
	announce string // host:port this node is reachable at (tailnet)
	userID   string // UUIDv7, generated on first run
	userName string
	uiKey    string // local UI token, printed in the startup log

	mu    sync.Mutex
	calls map[string]map[string]bool // channelID -> userID -> in call
}

func newNode(db *DB, blobsDir, announce string) *Node {
	n := &Node{
		db:       db,
		blobsDir: blobsDir,
		announce: announce,
		userID:   db.metaGet("user_id"),
		userName: db.metaGet("user_name"),
		calls:    map[string]map[string]bool{},
	}
	n.hub = newHub(n)
	n.peers = newPeerMgr(n)
	return n
}

// setIdentityName stores the username picked during onboarding (first run
// generates the user id; the name can be updated later).
func (n *Node) setIdentityName(name string) error {
	if n.userID == "" {
		n.userID = newID()
		if err := n.db.metaSet("user_id", n.userID); err != nil {
			return err
		}
	}
	n.userName = name
	return n.db.metaSet("user_name", name)
}

// ---- messages ----

// deliverMessage handles one message arriving from a peer connection: dedupe,
// DM-pair filtering, cursor advance, UI notify, relay. sourcePeer is the peer
// id the message arrived on ("" for locally created messages). Returns true if
// the message was newly inserted.
func (n *Node) deliverMessage(m Message, sourcePeer string) bool {
	// DM messages for pairs that don't include me are discarded — but the
	// cursor still advances so backfill doesn't rescan them forever.
	if a, b, ok := dmPair(m.ChannelID); ok && a != n.userID && b != n.userID {
		if sourcePeer != "" && m.ID > n.db.getCursor(sourcePeer) {
			n.db.setCursor(sourcePeer, m.ID)
		}
		return false
	}

	inserted, err := n.db.insertMessage(m)
	if err != nil {
		log.Printf("store message %s: %v", m.ID, err)
		return false
	}
	if sourcePeer != "" && m.ID > n.db.getCursor(sourcePeer) {
		n.db.setCursor(sourcePeer, m.ID)
	}
	if !inserted {
		return false
	}

	// Lazily materialize DM channel rows we learned about only via messages
	// (name comes from the friends table; cosmetic anyway).
	if _, _, ok := dmPair(m.ChannelID); ok {
		if ch, _ := n.db.channelByID(m.ChannelID); ch == nil {
			n.db.insertChannel(n.dmChannelFor(m.ChannelID))
		}
	}

	n.hub.broadcastUI(map[string]any{"type": "message", "message": m})
	if inserted {
		// relay-on-insert: peers that didn't send it (and aren't the source)
		// get it live; duplicates elsewhere are absorbed by INSERT OR IGNORE.
		n.peers.gossipMsg(m, sourcePeer)
	}
	return true
}

// dmChannelFor builds the DM channel row for a pair-derived id, naming it
// after the friend who isn't me.
func (n *Node) dmChannelFor(chID string) Channel {
	a, b, _ := dmPair(chID)
	other := a
	if other == n.userID {
		other = b
	}
	name := "direct message"
	if f, err := n.db.friendByID(other); err == nil && f != nil {
		name = f.Name
	}
	return Channel{ID: chID, Name: name, Kind: "dm"}
}

// createChannelRow makes a text channel locally, tells our own other tabs,
// and gossips it to peers.
func (n *Node) createChannelRow(name string) (Channel, error) {
	ch := Channel{ID: newID(), Name: name, Kind: "text"}
	if err := n.db.insertChannel(ch); err != nil {
		return Channel{}, err
	}
	n.hub.broadcastUI(map[string]any{"type": "channel.new", "channel": ch})
	n.peers.gossipChannel(ch)
	return ch, nil
}

// openDM derives (or creates) the DM channel with a friend and gossips it.
func (n *Node) openDM(friendID string) (Channel, error) {
	f, err := n.db.friendByID(friendID)
	if err != nil || f == nil {
		return Channel{}, ErrNotFound
	}
	ch, err := n.db.getOrCreateDM(n.userID, n.userName, f.ID, f.Name)
	if err != nil {
		return Channel{}, err
	}
	n.hub.broadcastUI(map[string]any{"type": "channel.new", "channel": ch})
	// gossip even when the row already existed: it nudges the peer's other
	// tabs; insertChannel dedupes on their side
	n.peers.gossipChannel(ch)
	return ch, nil
}

// ---- calls (roster is gossiped; media is UI-to-UI WebRTC) ----

func (n *Node) joinCall(chID string) []Friend {
	n.mu.Lock()
	if n.calls[chID] == nil {
		n.calls[chID] = map[string]bool{}
	}
	n.calls[chID][n.userID] = true
	roster := make([]Friend, 0, len(n.calls[chID]))
	for uid := range n.calls[chID] {
		if uid == n.userID {
			continue
		}
		if f, err := n.db.friendByID(uid); err == nil && f != nil {
			roster = append(roster, *f)
		}
	}
	n.mu.Unlock()
	n.peers.gossipCall(chID, "join")
	return roster
}

func (n *Node) leaveCall(chID string) {
	n.mu.Lock()
	if n.calls[chID] == nil {
		n.mu.Unlock()
		return
	}
	delete(n.calls[chID], n.userID)
	if len(n.calls[chID]) == 0 {
		delete(n.calls, chID)
	}
	n.mu.Unlock()
	n.peers.gossipCall(chID, "leave")
}

// peerCallEvent applies a gossiped call join/leave from a peer node.
func (n *Node) peerCallEvent(chID, peerID, action string) {
	n.mu.Lock()
	if n.calls[chID] == nil {
		n.calls[chID] = map[string]bool{}
	}
	_, was := n.calls[chID][peerID]
	switch action {
	case "join":
		n.calls[chID][peerID] = true
	case "leave":
		delete(n.calls[chID], peerID)
		if len(n.calls[chID]) == 0 {
			delete(n.calls, chID)
		}
	}
	n.mu.Unlock()

	if action == "join" && !was {
		if f, err := n.db.friendByID(peerID); err == nil && f != nil {
			n.hub.broadcastUI(map[string]any{"type": "call.peer-joined", "channel_id": chID, "peer": f})
		}
	}
	if action == "leave" {
		n.hub.broadcastUI(map[string]any{"type": "call.peer-left", "channel_id": chID, "user_id": peerID})
	}
}

// dropPeerCalls removes a disconnected peer from every call roster.
func (n *Node) dropPeerCalls(peerID string) {
	n.mu.Lock()
	var affected []string
	for chID, members := range n.calls {
		if members[peerID] {
			delete(members, peerID)
			if len(members) == 0 {
				delete(n.calls, chID)
			}
			affected = append(affected, chID)
		}
	}
	n.mu.Unlock()
	for _, chID := range affected {
		n.hub.broadcastUI(map[string]any{"type": "call.peer-left", "channel_id": chID, "user_id": peerID})
	}
}

var ErrNotFound = errNotFound{}

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }
