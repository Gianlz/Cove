package node

import (
	"log/slog"
	"sync"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/store"
	"cove/internal/telemetry"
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
				slog.Warn("tailnet scan failed", "component", "discover", "err", err)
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
		slog.Error("store message failed", "component", "node", "message_id", m.ID, "err", err)
		telemetry.SyncErrors.WithLabelValues("store").Inc()
		return err
	}
	if !inserted {
		return nil
	}
	origin, event := "local", "message.sent"
	if sourcePeer != "" {
		origin, event = "peer", "message.received"
	}
	telemetry.Messages.WithLabelValues(origin, m.Kind).Inc()
	// metadata only: bodies and file names are user content and never logged
	logging.Audit(event, logging.OK, "actor", m.SenderID, "target", m.ChannelID, "message_id", m.ID,
		"kind", m.Kind, "body_len", len(m.Body), "has_blob", m.Blob != nil)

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
		slog.Error("store channel failed", "component", "node", "channel_id", ch.ID, "err", err)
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
	logging.Audit("dm.opened", logging.OK, "actor", user.ID, "target", ch.ID)
	n.hub.broadcastUI(map[string]any{"type": "channel.new", "channel": view})
	// gossip even when the row already existed: it nudges the peer's other
	// tabs; insertChannel dedupes on their side
	n.peers.gossipChannel(ch)
	return view, nil
}

var ErrNotFound = errNotFound{}

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }
