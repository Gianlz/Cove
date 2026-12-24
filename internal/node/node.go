package node

import (
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/p2p"
	"cove/internal/store"
	"cove/internal/telemetry"
)

// Node is one friend's cove instance: local SQLite, blob store, UI hub, and
// the peer manager that keeps it in sync with friends over direct IPv6 links.
type Node struct {
	db       *store.DB
	hub      *Hub
	peers    *PeerMgr
	blobsDir string
	ident    *p2p.Identity
	userID   string // UUIDv7, generated on first run
	userName string
	uiKey    string // local UI token, printed in the startup log

	identityMu sync.RWMutex
	mu         sync.Mutex
	calls      map[string]map[string]callPeer
	callOwner  *UIClient // nil while a dropped call waits to be resumed
	callRoom   string
	// callSession, callDetach, callHolds and callGrace: see calls.go
	callSession string
	callDetach  *time.Timer
	callHolds   map[[2]string]*time.Timer
	callGrace   time.Duration

	sentRefs sync.Map // UI message refs already saved, so a resend is not a duplicate

	// p2p knobs (tests override)
	addrsFn       func() []string // nil = detect global IPv6
	allowLocal    bool            // accept loopback addrs (tests only)
	autoIntroduce bool            // swap contact cards between friends
	selfSeq       atomic.Int64    // version of our advertised address set
}

// New builds a node over an open database and blob directory. The node's
// ed25519 identity is created on first run.
func New(db *store.DB, blobsDir string) (*Node, error) {
	ident, err := p2p.LoadIdentity(db.MetaGet, db.MetaSet)
	if err != nil {
		return nil, err
	}
	n := &Node{
		db:            db,
		blobsDir:      blobsDir,
		ident:         ident,
		userID:        db.MetaGet("user_id"),
		userName:      db.MetaGet("user_name"),
		calls:         map[string]map[string]callPeer{},
		callHolds:     map[[2]string]*time.Timer{},
		callGrace:     defaultCallGrace,
		autoIntroduce: true,
	}
	n.bumpSelfSeq()
	n.hub = newHub(n)
	n.peers = newPeerMgr(n)
	return n, nil
}

// Fingerprint is this node's pinned-key fingerprint.
func (n *Node) Fingerprint() string { return n.ident.Fingerprint }

// SetAutoIntroduce toggles swapping contact cards between friends.
func (n *Node) SetAutoIntroduce(on bool) { n.autoIntroduce = on }

// StartP2P binds the QUIC/UDP peer listener (e.g. "[::]:8080"). Call before
// Start.
func (n *Node) StartP2P(bind string) error {
	tr, err := p2p.Listen(n.ident, bind)
	if err != nil {
		return err
	}
	n.peers.tr = tr
	return nil
}

// Shutdown says goodbye to every connected friend and stops the peer manager,
// so they see this node go offline at once instead of after the QUIC idle
// timeout. Safe to call more than once.
func (n *Node) Shutdown() { n.peers.close() }

// P2PPort is the bound UDP port (0 before StartP2P).
func (n *Node) P2PPort() int {
	if n.peers.tr == nil {
		return 0
	}
	return n.peers.tr.Port()
}

// SelfAddrs exposes the advertised address set (startup banner).
func (n *Node) SelfAddrs() []string { return n.selfAddrs() }

// bumpSelfSeq versions our address set. Friends ignore anything not newer than
// what they have, so it is persisted and never goes back, even if the clock does.
func (n *Node) bumpSelfSeq() {
	last, _ := strconv.ParseInt(n.db.MetaGet("self_seq"), 10, 64)
	seq := max(time.Now().UnixMilli(), last+1, n.selfSeq.Load()+1)
	n.selfSeq.Store(seq)
	if err := n.db.MetaSet("self_seq", strconv.FormatInt(seq, 10)); err != nil {
		slog.Warn("could not save address version", "component", "p2p", "err", err)
	}
}

// watchAddrs re-checks our addresses and gossips changes (prefix rotation,
// new privacy address) to friends.
func (n *Node) watchAddrs(every time.Duration) {
	last := n.selfAddrs()
	telemetry.PeerAddrs.Set(float64(len(last)))
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-n.peers.stopped:
			return
		case <-t.C:
		}
		cur := n.selfAddrs()
		if len(cur) == len(last) {
			same := true
			for i := range cur {
				same = same && cur[i] == last[i]
			}
			if same {
				continue
			}
		}
		last = cur
		n.bumpSelfSeq()
		telemetry.PeerAddrs.Set(float64(len(cur)))
		slog.Info("addresses changed", "component", "p2p", "addrs", len(cur))
		n.peers.announceAddrs()
	}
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

// Start brings up peer connections and the address watcher.
func (n *Node) Start() {
	n.peers.start()
	go n.watchAddrs(30 * time.Second)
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
