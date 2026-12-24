package node

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"cove/internal/logging"
	"cove/internal/p2p"
	"cove/internal/store"
	"cove/internal/telemetry"
)

const peerProtocolVersion = 2

// peerMsg is the single envelope for everything exchanged on the control
// stream; unused fields stay zero per message type.
type peerMsg struct {
	Type      string          `json:"type"`
	V         int             `json:"v,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Pubkey    string          `json:"pubkey,omitempty"`
	Invite    string          `json:"invite,omitempty"` // hello: the callee's invite token
	Addrs     []string        `json:"addrs,omitempty"`
	Seq       int64           `json:"seq,omitempty"`
	Card      *Card           `json:"card,omitempty"`
	Cursor    string          `json:"cursor,omitempty"`
	Position  *int64          `json:"position,omitempty"`
	Channels  []store.Channel `json:"channels,omitempty"`
	Msg       *store.Message  `json:"msg,omitempty"`
	Msgs      []store.Message `json:"msgs,omitempty"`
	Channel   *store.Channel  `json:"channel,omitempty"`
	ChannelID string          `json:"channel_id,omitempty"`
	Action    string          `json:"action,omitempty"`
	From      string          `json:"from,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

type PeerMgr struct {
	node      *Node
	tr        *p2p.Transport // nil until Node.StartP2P
	mu        sync.Mutex
	conns     map[string]*peerConn     // peer user id -> live connection
	loops     map[string]chan struct{} // peer user id -> dial-loop stop chan
	stopped   chan struct{}            // whole-manager stop (tests/shutdown)
	closeOnce sync.Once
	ctx       context.Context
	cancel    context.CancelFunc

	// dialBase is the initial reconnect backoff; tests shrink it.
	dialBase time.Duration
	// punchEvery is how often the non-dialing side punches toward a friend.
	punchEvery time.Duration
}

func newPeerMgr(n *Node) *PeerMgr {
	ctx, cancel := context.WithCancel(context.Background())
	return &PeerMgr{
		node:       n,
		conns:      map[string]*peerConn{},
		loops:      map[string]chan struct{}{},
		stopped:    make(chan struct{}),
		ctx:        ctx,
		cancel:     cancel,
		dialBase:   time.Second,
		punchEvery: 2 * time.Second,
	}
}

// start marks all friends offline (flags are stale across runs) and spawns a
// connection loop for every linked friend. The lower user id dials; the
// higher one punches, so exactly one side ever initiates.
func (m *PeerMgr) start() {
	friends, err := m.node.db.ListFriends()
	if err != nil {
		slog.Error("list friends failed", "component", "peer", "err", err)
		return
	}
	for _, f := range friends {
		m.node.db.SetFriendOnline(f.ID, false)
		if f.Pubkey != "" {
			m.spawnDialLoop(f.ID)
		}
	}
	if m.tr != nil {
		go m.acceptLoop()
	}
}

func (m *PeerMgr) spawnDialLoop(peerID string) {
	m.mu.Lock()
	select {
	case <-m.stopped:
		m.mu.Unlock()
		return
	default:
	}
	if _, running := m.loops[peerID]; running {
		m.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	m.loops[peerID] = stop
	m.mu.Unlock()
	go m.dialLoop(peerID, stop)
}

func (m *PeerMgr) stopDialLoop(peerID string) {
	m.mu.Lock()
	if stop, ok := m.loops[peerID]; ok {
		delete(m.loops, peerID)
		close(stop)
	}
	m.mu.Unlock()
}

// removeFriend drops a friend everywhere: loops, live conn, DB.
func (m *PeerMgr) removeFriend(peerID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.node.db.ForgetFriend(peerID); err != nil {
		return err
	}
	if stop, ok := m.loops[peerID]; ok {
		delete(m.loops, peerID)
		close(stop)
	}
	c := m.conns[peerID]
	delete(m.conns, peerID)
	telemetry.PeersConnected.Set(float64(len(m.conns)))
	if c != nil {
		c.close()
	}
	m.node.dropPeerCalls(peerID)
	m.node.hub.broadcastUI(map[string]any{"type": "friend.removed", "id": peerID})
	return nil
}

func (m *PeerMgr) wait(stop <-chan struct{}, d time.Duration) bool {
	select {
	case <-stop:
		return false
	case <-m.stopped:
		return false
	case <-time.After(d):
		return true
	}
}

// dialLoop keeps one friend connected. Lower id: dial with backoff. Higher
// id: send punch datagrams so the dialer's packets are admitted by our
// stateful firewall, and wait for the inbound connection.
func (m *PeerMgr) dialLoop(peerID string, stop <-chan struct{}) {
	backoff := m.dialBase
	for {
		select {
		case <-stop:
			return
		case <-m.stopped:
			return
		default:
		}
		m.mu.Lock()
		live := m.conns[peerID] != nil
		m.mu.Unlock()
		if live {
			time.Sleep(500 * time.Millisecond)
			backoff = m.dialBase
			continue
		}
		// re-read every attempt: gossip updates the address set
		f, err := m.node.db.FriendByID(peerID)
		if err != nil || f == nil || f.Pubkey == "" || len(f.Addrs) == 0 || m.tr == nil {
			telemetry.PunchAttempts.WithLabelValues("no_addrs").Inc()
			if !m.wait(stop, backoff) {
				return
			}
			continue
		}
		// the lower id dials; a joiner holding an invite dials too (the other
		// side doesn't know us yet, so it can't dial or punch toward us)
		if m.node.identity().ID > peerID && m.node.db.MetaGet("invite_for:"+peerID) == "" {
			telemetry.PunchAttempts.WithLabelValues("punch_sent").Add(float64(m.tr.Punch(f.Addrs)))
			if !m.wait(stop, m.punchEvery) {
				return
			}
			continue
		}
		c, err := m.dialOnce(*f)
		if err == nil {
			telemetry.PunchAttempts.WithLabelValues("dial_ok").Inc()
			m.register(c)
			backoff = m.dialBase
			continue
		}
		telemetry.PunchAttempts.WithLabelValues("dial_failed").Inc()
		telemetry.PeerHandshakes.WithLabelValues("out", "error").Inc()
		slog.Warn("peer dial failed", "component", "peer", "peer_id", peerID, "addrs", len(f.Addrs), "err", err, "retry_in", backoff.String())
		if !m.wait(stop, backoff) {
			return
		}
		if backoff < 15*time.Second {
			backoff *= 2
		}
	}
}

// helloFor builds our hello for a known peer: sync cursors addressed to them.
func (m *PeerMgr) helloFor(peerID string) peerMsg {
	user := m.node.identity()
	return peerMsg{
		Type:     "hello",
		V:        peerProtocolVersion,
		ID:       user.ID,
		Name:     user.Name,
		Addrs:    m.node.selfAddrs(),
		Seq:      m.node.selfSeq.Load(),
		Invite:   m.node.db.MetaGet("invite_for:" + peerID),
		Cursor:   m.node.db.GetCursor(peerID),
		Position: m.node.db.SyncPosition(peerID),
		Channels: channelList(m.node.db, peerID),
	}
}

func readHello(c *p2p.Conn) (*peerMsg, error) {
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	raw, err := c.ReadFrame()
	if err != nil {
		return nil, err
	}
	var h peerMsg
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, err
	}
	if h.Type != "hello" || h.V != peerProtocolVersion || h.ID == "" {
		return nil, errBadPeer
	}
	return &h, nil
}

func writeHello(c *p2p.Conn, h peerMsg) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return c.WriteFrame(b)
}

// dialOnce connects to a linked friend and performs the hello handshake. The
// TLS layer already proved the remote holds the pinned key; the hello must
// then claim exactly that friend's user id.
func (m *PeerMgr) dialOnce(f store.Friend) (*peerConn, error) {
	user := m.node.identity()
	if user.ID == "" {
		return nil, &peerErr{"set a username first"}
	}
	if m.tr == nil {
		return nil, &peerErr{"p2p transport not running"}
	}
	ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
	defer cancel()
	pc, err := m.tr.Dial(ctx, f.Addrs, f.Pubkey)
	if err != nil {
		return nil, err
	}
	if err := writeHello(pc, m.helloFor(f.ID)); err != nil {
		pc.Close()
		return nil, err
	}
	their, err := readHello(pc)
	if err != nil {
		pc.Close()
		return nil, err
	}
	if their.ID != f.ID || their.ID == user.ID {
		pc.Close()
		return nil, errBadPeer
	}
	return m.newConn(pc, their, true), nil
}

var errBadPeer = &peerErr{"not the expected cove node (bad handshake)"}

type peerErr struct{ msg string }

func (e *peerErr) Error() string { return e.msg }

// acceptLoop serves inbound peer links. Only pinned friends get past TLS.
func (m *PeerMgr) acceptLoop() {
	for {
		pc, err := m.tr.Accept(m.ctx)
		if err != nil {
			if m.ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			select {
			case <-m.stopped:
				return
			case <-time.After(100 * time.Millisecond):
			}
			continue
		}
		go m.serveConn(pc)
	}
}

// serveConn completes an inbound handshake: the pinned fingerprint identifies
// the friend, and the hello must agree with it (no spoofed user ids).
func (m *PeerMgr) serveConn(pc *p2p.Conn) {
	n := m.node
	reject := func(reason string) {
		telemetry.PeerHandshakes.WithLabelValues("in", "rejected").Inc()
		logging.Audit("peer.handshake", logging.Denied, "remote", pc.RemoteAddr().Addr().String(), "reason", reason)
		pc.Close()
	}
	pc.LimitFrame(256 << 10) // pre-auth: keep the hello small
	hello, err := readHello(pc)
	if err != nil {
		reject("bad_handshake")
		return
	}
	user := n.identity()
	if user.ID == "" || hello.ID == user.ID {
		reject("bad_handshake")
		return
	}
	f, err := n.db.FriendByPubkey(pc.Fingerprint)
	if err != nil {
		reject("internal")
		return
	}
	if f == nil {
		// Unknown key: admitted only with this node's invite token, which
		// pins the caller as a new friend.
		tok := n.inviteToken()
		if tok == "" || subtle.ConstantTimeCompare([]byte(hello.Invite), []byte(tok)) != 1 {
			reject("not_pinned")
			return
		}
		card := Card{ID: hello.ID, Name: hello.Name, Pubkey: pc.Fingerprint, Addrs: hello.Addrs, Seq: hello.Seq}
		if f, err = n.addContactVia(card, "invite"); err != nil || f == nil {
			reject("invite_refused")
			return
		}
	}
	if hello.ID != f.ID || n.db.MetaGet("removed_peer:"+hello.ID) != "" {
		reject("id_mismatch")
		return
	}
	pc.LimitFrame(0)
	if err := writeHello(pc, m.helloFor(f.ID)); err != nil {
		pc.Close()
		return
	}
	m.register(m.newConn(pc, hello, false))
}

func (m *PeerMgr) newConn(pc *p2p.Conn, hello *peerMsg, outbound bool) *peerConn {
	return &peerConn{
		mgr:           m,
		conn:          pc,
		peerID:        hello.ID,
		peerName:      hello.Name,
		outbound:      outbound,
		helloCursor:   hello.Cursor, // where *their* backfill to us starts
		helloPosition: hello.Position,
		helloChannels: hello.Channels,
		helloAddrs:    hello.Addrs,
		helloSeq:      hello.Seq,
		send:          make(chan []byte, 64),
		syncWake:      make(chan struct{}, 1),
		done:          make(chan struct{}),
	}
}

// channelList is the hello payload's channel snapshot (errors -> empty).
func channelList(db *store.DB, peerID string) []store.Channel {
	chs, err := db.ListChannels()
	if err != nil {
		return nil
	}
	visible := chs[:0]
	for _, ch := range chs {
		if ch.ID != "" && channelForUser(ch.ID, peerID) {
			visible = append(visible, ch)
		}
	}
	return visible
}

// register takes ownership of a freshly handshaked conn: replaces any older
// conn for the same peer, records their addresses, flips presence, and starts
// the pumps plus the backfill stream addressed to their cursor.
func (m *PeerMgr) register(c *peerConn) bool {
	n := m.node
	peerID := c.peerID
	m.mu.Lock()
	if n.db.MetaGet("removed_peer:"+peerID) != "" {
		m.mu.Unlock()
		c.close()
		return false
	}
	select {
	case <-m.stopped:
		m.mu.Unlock()
		c.close()
		return false
	default:
	}
	if old := m.conns[peerID]; old != nil {
		// A second link in the same direction means the friend dialed again
		// (or we did), so the old one is stale, e.g. their process was killed
		// and we have not hit the idle timeout yet: the new link wins, and
		// their call state is dropped (they re-announce it right after).
		// Opposite directions mean both sides dialed at once: both ends keep
		// the one dialed by the lower user id, so they always agree.
		lowerDials := n.identity().ID < peerID
		switch {
		case c.outbound == old.outbound:
			delete(m.conns, peerID)
			old.close()
			n.holdPeerCalls(peerID)
		case c.outbound == lowerDials:
			delete(m.conns, peerID)
			old.close()
		default:
			m.mu.Unlock()
			c.close()
			return true
		}
	}
	f, err := n.db.FriendByID(peerID)
	if err != nil || f == nil {
		slog.Error("friend lookup failed", "component", "peer", "peer_id", peerID, "err", err)
		m.mu.Unlock()
		c.close()
		return false
	}
	if c.peerName != "" {
		f.Name = c.peerName
	}
	if err = n.db.AddFriend(*f); err == nil {
		err = n.db.SetFriendOnline(peerID, true)
	}
	if err != nil {
		slog.Error("record friend failed", "component", "peer", "peer_id", peerID, "err", err)
		m.mu.Unlock()
		c.close()
		return false
	}
	n.db.SetFriendAddrs(peerID, n.sanitizeAddrs(c.helloAddrs), c.helloSeq)
	if fresh, _ := n.db.FriendByID(peerID); fresh != nil {
		f = fresh
	}
	m.conns[peerID] = c
	if c.outbound {
		// they accepted us (and pinned our key): the invite token has done its job
		n.db.MetaSet("invite_for:"+peerID, "")
	}
	telemetry.PeersConnected.Set(float64(len(m.conns)))
	telemetry.PeerHandshakes.WithLabelValues(map[bool]string{true: "out", false: "in"}[c.outbound], "ok").Inc()
	slog.Info("peer connected", "component", "peer", "peer_id", peerID, "name", f.Name, "remote", c.conn.RemoteAddr().String())
	f.Online = true
	n.hub.broadcastUI(map[string]any{"type": "peer.online", "friend": f})
	m.mu.Unlock()

	// A peer can learn a channel from either a live event or the hello snapshot.
	for _, ch := range c.helloChannels {
		m.receiveChannel(ch, peerID)
	}

	m.spawnDialLoop(peerID)

	go c.writePump()
	go c.readPump()
	go c.acceptStreams()
	if c.helloPosition != nil {
		go c.syncMessages(*c.helloPosition)
	} else {
		go c.backfill(c.helloCursor)
	}
	n.mu.Lock()
	if chID := n.callRoom; chID != "" && channelForUser(chID, peerID) {
		c.sendJSON(peerMsg{Type: "call.event", ChannelID: chID, Action: "join", ID: n.callSession})
	}
	n.mu.Unlock()
	m.introduce(peerID)
	return true
}

// ---- peer connection ----

func (m *PeerMgr) handlePeerMsg(c *peerConn, msg *peerMsg) {
	n := m.node
	switch msg.Type {
	case "sync.batch":
		var cursor string
		for _, m := range msg.Msgs {
			if err := n.deliverMessage(m, c.peerID); err != nil {
				c.close()
				return
			}
			cursor = max(cursor, m.ID)
		}
		if msg.Position != nil {
			if err := n.db.SaveSyncPosition(c.peerID, *msg.Position); err != nil {
				c.close()
			}
		} else if cursor != "" {
			n.db.SetCursor(c.peerID, cursor)
		}
	case "msg.new":
		if msg.Msg != nil {
			if err := n.deliverMessage(*msg.Msg, c.peerID); err != nil {
				c.close()
				return
			}
			n.db.SetCursor(c.peerID, msg.Msg.ID)
		}
	case "channel.new":
		if msg.Channel != nil {
			m.receiveChannel(*msg.Channel, c.peerID)
		}
	case "call.event", "call.signal":
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.conns[c.peerID] != c {
			return
		}
		if msg.Type == "call.event" {
			n.peerCallEvent(msg.ChannelID, c.peerID, msg.Action, msg.ID)
		} else {
			n.deliverSignal(c.peerID, msg.ChannelID, msg.Data)
		}
	case "typing":
		if !channelForUser(msg.ChannelID, n.identity().ID) || !channelForUser(msg.ChannelID, c.peerID) {
			break
		}
		n.hub.broadcastUI(map[string]any{
			"type": "typing", "channel_id": msg.ChannelID,
			"user_id": c.peerID, "user_name": c.peerName,
		})
	case "addrs":
		m.peerAddrs(c, msg)
	case "friend.addrs":
		m.relayedAddrs(msg)
	case "introduce":
		if msg.Card != nil && n.autoIntroduce && msg.Card.ID != c.peerID {
			n.addContact(*msg.Card, false)
		}
	default:
		// unknown types are ignored — forward compatibility
	}
}

func (m *PeerMgr) receiveChannel(ch store.Channel, from string) {
	if channelForUser(ch.ID, from) && m.node.acceptChannel(ch) && ch.Kind == "text" {
		m.sendChannel(ch, from)
	}
}

// ---- outbound gossip ----

// ---- address gossip and introductions ----

func (m *PeerMgr) sendTo(peerID string, msg peerMsg) {
	m.mu.Lock()
	c := m.conns[peerID]
	m.mu.Unlock()
	if c != nil {
		c.sendJSON(msg)
	}
}

// introduce is what makes one link enough: the newly connected friend is
// sent cards for every friend we have (online or not), and every connected
// friend is sent a card for the newcomer. Friends who are offline learn about
// the newcomer the next time they connect to us (they receive all cards then).
func (m *PeerMgr) introduce(newPeer string) {
	n := m.node
	if !n.autoIntroduce {
		return
	}
	friends, err := n.db.ListFriends()
	if err != nil {
		return
	}
	var np *Card
	var others []Card
	for _, f := range friends {
		if f.Pubkey == "" {
			continue
		}
		if f.ID == newPeer {
			c := cardOf(f)
			np = &c
		} else {
			others = append(others, cardOf(f))
		}
	}
	if np == nil {
		return
	}
	for i := range others {
		oc := others[i]
		m.sendTo(newPeer, peerMsg{Type: "introduce", Card: &oc})
		m.sendTo(oc.ID, peerMsg{Type: "introduce", Card: np})
	}
}

// peerAddrs handles a friend announcing its own new address set and relays
// it so mutual friends can still find it after a prefix change.
func (m *PeerMgr) peerAddrs(c *peerConn, msg *peerMsg) {
	n := m.node
	addrs := n.sanitizeAddrs(msg.Addrs)
	changed, err := n.db.SetFriendAddrs(c.peerID, addrs, msg.Seq)
	if err != nil || !changed || !n.autoIntroduce {
		return
	}
	f, _ := n.db.FriendByID(c.peerID)
	if f == nil || f.Pubkey == "" {
		return
	}
	relay := peerMsg{Type: "friend.addrs", ID: f.ID, Pubkey: f.Pubkey, Addrs: addrs, Seq: msg.Seq}
	m.forEachConn(func(o *peerConn) {
		if o.peerID != c.peerID {
			o.sendJSON(relay)
		}
	})
}

// relayedAddrs applies a mutual friend's report of someone else's addresses.
// Addresses carry no trust (the pinned key does), but must match the key we
// have on file for that friend.
func (m *PeerMgr) relayedAddrs(msg *peerMsg) {
	n := m.node
	if msg.ID == "" || msg.ID == n.identity().ID {
		return
	}
	f, err := n.db.FriendByID(msg.ID)
	if err != nil || f == nil || f.Pubkey == "" || f.Pubkey != msg.Pubkey {
		return
	}
	n.db.SetFriendAddrs(msg.ID, n.sanitizeAddrs(msg.Addrs), msg.Seq)
}

// announceAddrs tells every connected friend our (changed) address set.
func (m *PeerMgr) announceAddrs() {
	n := m.node
	msg := peerMsg{Type: "addrs", Addrs: n.selfAddrs(), Seq: n.selfSeq.Load()}
	m.forEachConn(func(c *peerConn) { c.sendJSON(msg) })
}
