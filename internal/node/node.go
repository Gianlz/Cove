package node

import (
	"encoding/json"
	"log"
	"sync"

	"cove/internal/ids"
	"cove/internal/store"
)

// Node is one friend's cove instance: local SQLite, blob store, UI hub, and
// the peer manager that keeps it in sync with the rest of the tailnet.
type Node struct {
	db       *store.DB
	hub      *Hub
	peers    *PeerMgr
	blobsDir string
	announce string // host:port this node is reachable at (tailnet)
	userID   string // UUIDv7, generated on first run
	userName string
	uiKey    string // local UI token, printed in the startup log

	identityMu sync.RWMutex
	mu         sync.Mutex
	calls      map[string]map[string]store.Friend
	callOwner  *UIClient
	callRoom   string
}

// New builds a node over an open database and blob directory.
func New(db *store.DB, blobsDir, announce string) *Node {
	n := &Node{
		db:       db,
		blobsDir: blobsDir,
		announce: announce,
		userID:   db.MetaGet("user_id"),
		userName: db.MetaGet("user_name"),
		calls:    map[string]map[string]store.Friend{},
	}
	n.hub = newHub(n)
	n.peers = newPeerMgr(n)
	return n
}

// setIdentityName stores the username picked during onboarding (first run
// generates the user id; the name can be updated later).
func (n *Node) setIdentityName(name string) error {
	n.identityMu.Lock()
	defer n.identityMu.Unlock()
	id := n.userID
	if id == "" {
		id = ids.New()
	}
	if _, err := n.db.Exec(`INSERT INTO meta(key, value) VALUES('user_id', ?), ('user_name', ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, id, name); err != nil {
		return err
	}
	n.userID, n.userName = id, name
	return nil
}

// SetUIKey sets the local UI token that gates the API and UI socket.
func (n *Node) SetUIKey(key string) { n.uiKey = key }

// Start brings up peer connections and, when an identity exists, scans the
// tailnet for friends in the background.
func (n *Node) Start() {
	n.peers.start()
	if n.identity().ID != "" {
		go func() {
			if _, err := n.scanTailnet(); err != nil {
				log.Printf("discover: %v", err)
			}
		}()
	}
}

func (n *Node) identity() MeUser {
	n.identityMu.RLock()
	defer n.identityMu.RUnlock()
	return MeUser{ID: n.userID, Name: n.userName}
}

// ---- messages ----

// deliverMessage stores one message and announces it if it is new.
func (n *Node) deliverMessage(m store.Message, sourcePeer string) error {
	if !channelForUser(m.ChannelID, n.identity().ID) {
		return nil
	}

	inserted, err := n.db.InsertMessage(m)
	if err != nil {
		log.Printf("store message %s: %v", m.ID, err)
		return err
	}
	if !inserted {
		return nil
	}

	// Lazily materialize DM channel rows we learned about only via messages
	// (name comes from the friends table; cosmetic anyway).
	if _, _, ok := store.DMPair(m.ChannelID); ok {
		if ch, _ := n.db.ChannelByID(m.ChannelID); ch == nil {
			n.acceptChannel(n.dmChannelFor(m.ChannelID))
		}
	}

	n.hub.broadcastUI(map[string]any{"type": "message", "message": m})
	n.peers.gossipMsg(m, sourcePeer)
	return nil
}

// channelForUser reports whether userID can see activity in the channel.
func channelForUser(chID, userID string) bool {
	a, b, dm := store.DMPair(chID)
	return !dm || userID == a || userID == b
}

func (n *Node) channelView(ch store.Channel) (channelOut, bool) {
	out := channelOut{Channel: ch}
	a, b, dm := store.DMPair(ch.ID)
	if !dm {
		return out, ch.Kind == "text"
	}
	userID := n.identity().ID
	if !channelForUser(ch.ID, userID) {
		return out, false
	}
	other := a
	if a == userID {
		other = b
	}
	out.Kind = "dm"
	out.Peer, _ = n.db.FriendByID(other)
	if out.Peer != nil {
		out.Name = out.Peer.Name
	} else {
		out.Peer = &store.Friend{ID: other, Name: ch.Name}
	}
	return out, true
}

func (n *Node) acceptChannel(ch store.Channel) bool {
	view, visible := n.channelView(ch)
	if !visible {
		return false
	}
	if view.Kind == "dm" {
		ch = n.dmChannelFor(ch.ID)
	}
	inserted, err := n.db.StoreChannel(ch)
	if err != nil {
		log.Printf("store channel %s: %v", ch.ID, err)
	}
	if inserted {
		n.hub.broadcastUI(map[string]any{"type": "channel.new", "channel": view})
	}
	return inserted
}

// dmChannelFor builds the DM channel row for a pair-derived id, naming it
// after the friend who isn't me.
func (n *Node) dmChannelFor(chID string) store.Channel {
	a, b, _ := store.DMPair(chID)
	other := a
	if other == n.identity().ID {
		other = b
	}
	name := "direct message"
	if f, err := n.db.FriendByID(other); err == nil && f != nil {
		name = f.Name
	}
	return store.Channel{ID: chID, Name: name, Kind: "dm"}
}

// createChannelRow makes a text channel locally, tells our own other tabs,
// and gossips it to peers.
func (n *Node) createChannelRow(name string) (store.Channel, error) {
	ch := store.Channel{ID: ids.New(), Name: name, Kind: "text"}
	if err := n.db.InsertChannel(ch); err != nil {
		return store.Channel{}, err
	}
	n.hub.broadcastUI(map[string]any{"type": "channel.new", "channel": ch})
	n.peers.gossipChannel(ch)
	return ch, nil
}

// openDM derives (or creates) the DM channel with a friend and gossips it.
func (n *Node) openDM(friendID string) (channelOut, error) {
	f, err := n.db.FriendByID(friendID)
	if err != nil || f == nil {
		return channelOut{}, ErrNotFound
	}
	user := n.identity()
	ch, err := n.db.GetOrCreateDM(user.ID, user.Name, f.ID, f.Name)
	if err != nil {
		return channelOut{}, err
	}
	view := channelOut{Channel: ch, Peer: f}
	n.hub.broadcastUI(map[string]any{"type": "channel.new", "channel": view})
	// gossip even when the row already existed: it nudges the peer's other
	// tabs; insertChannel dedupes on their side
	n.peers.gossipChannel(ch)
	return view, nil
}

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
	n.hub.broadcastUI(map[string]any{"type": "call.peer-left", "channel_id": chID, "user_id": peerID})
}

func (n *Node) dropPeerCalls(peerID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for chID := range n.calls {
		n.removeCallPeer(chID, peerID)
	}
}

var ErrNotFound = errNotFound{}

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }
