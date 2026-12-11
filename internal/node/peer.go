package node

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"cove/internal/logging"
	"cove/internal/store"
	"cove/internal/tailscale"
	"cove/internal/telemetry"

	"github.com/gorilla/websocket"
)

const peerProtocolVersion = 1

var peerUpgrader = websocket.Upgrader{ReadBufferSize: 1 << 20}

// peerMsg is the single envelope for everything exchanged on /peer; unused
// fields stay zero per message type.
type peerMsg struct {
	Type      string          `json:"type"`
	V         int             `json:"v,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Announce  string          `json:"announce,omitempty"`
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
	node    *Node
	mu      sync.Mutex
	conns   map[string]*peerConn     // peer user id -> live connection
	loops   map[string]chan struct{} // peer user id -> dial-loop stop chan
	stopped chan struct{}            // whole-manager stop (tests/shutdown)

	// dialBase is the initial reconnect backoff; tests shrink it.
	dialBase time.Duration
}

func newPeerMgr(n *Node) *PeerMgr {
	return &PeerMgr{
		node:     n,
		conns:    map[string]*peerConn{},
		loops:    map[string]chan struct{}{},
		stopped:  make(chan struct{}),
		dialBase: time.Second,
	}
}

// start marks all friends offline (flags are stale across runs) and spawns a
// dial loop for every friend whose user id is higher than mine — the
// deterministic dialer rule: only one side ever initiates.
func (m *PeerMgr) start() {
	userID := m.node.identity().ID
	friends, err := m.node.db.ListFriends()
	if err != nil {
		slog.Error("list friends failed", "component", "peer", "err", err)
		return
	}
	for _, f := range friends {
		m.node.db.SetFriendOnline(f.ID, false)
		if userID != "" && userID < f.ID {
			m.spawnDialLoop(f.ID)
		}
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
		// re-read the address every attempt: manual adds can change it
		f, err := m.node.db.FriendByID(peerID)
		if err != nil || f == nil || f.Addr == "" {
			select {
			case <-stop:
				return
			case <-m.stopped:
				return
			case <-time.After(backoff):
			}
			continue
		}
		c, _, err := m.dialOnce(f.Addr, peerID)
		if err == nil {
			m.register(c, false)
			backoff = m.dialBase
			continue
		}
		telemetry.PeerHandshakes.WithLabelValues("out", "error").Inc()
		slog.Warn("peer dial failed", "component", "peer", "peer_id", peerID, "addr", f.Addr, "err", err, "retry_in", backoff.String())
		select {
		case <-stop:
			return
		case <-m.stopped:
			return
		case <-time.After(backoff):
		}
		if backoff < 15*time.Second {
			backoff *= 2
		}
	}
}

// dialOnce opens a peer connection and performs the hello handshake. The
// cursor we send is our sync position for *them* (known: peerID). Callers
// that don't keep the conn (discovery probes) close it themselves.
func (m *PeerMgr) dialOnce(addr, peerID string) (*peerConn, *peerMsg, error) {
	user := m.node.identity()
	if user.ID == "" {
		return nil, nil, &peerErr{"set a username first"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.DefaultDialer.DialContext(ctx, "ws://"+addr+"/peer", nil)
	if err != nil {
		return nil, nil, err
	}
	hello := peerMsg{
		Type:     "hello",
		V:        peerProtocolVersion,
		ID:       user.ID,
		Name:     user.Name,
		Announce: m.node.announce,
		Cursor:   m.node.db.GetCursor(peerID),
		Position: m.node.db.SyncPosition(peerID),
		Channels: channelList(m.node.db, peerID),
	}
	if err := ws.WriteJSON(hello); err != nil {
		ws.Close()
		return nil, nil, err
	}
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	var theirHello peerMsg
	if err := ws.ReadJSON(&theirHello); err != nil {
		ws.Close()
		return nil, nil, err
	}
	ws.SetReadDeadline(time.Time{})
	if theirHello.Type != "hello" || theirHello.V != peerProtocolVersion || theirHello.ID == "" ||
		theirHello.ID == user.ID || (peerID != "" && theirHello.ID != peerID) {
		ws.Close()
		return nil, nil, errBadPeer
	}
	c := m.newConn(ws, &theirHello)
	c.addr = addr
	return c, &theirHello, nil
}

var errBadPeer = &peerErr{"not a cove node (bad handshake)"}

type peerErr struct{ msg string }

func (e *peerErr) Error() string { return e.msg }

// servePeer accepts an inbound peer connection; the first frame must be a
// hello, answered with our own (carrying our cursor for them — only now do we
// know who is calling). Unknown senders are auto-added as friends: the
// tailnet is the trust boundary.
func (m *PeerMgr) servePeer(w http.ResponseWriter, r *http.Request) {
	ws, err := peerUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	var hello peerMsg
	if err := ws.ReadJSON(&hello); err != nil {
		ws.Close()
		return
	}
	ws.SetReadDeadline(time.Time{})
	user := m.node.identity()
	if hello.Type != "hello" || hello.V != peerProtocolVersion || hello.ID == "" ||
		user.ID == "" || hello.ID == user.ID || m.node.db.MetaGet("removed_peer:"+hello.ID) != "" {
		telemetry.PeerHandshakes.WithLabelValues("in", "rejected").Inc()
		logging.Audit("peer.handshake", logging.Denied, "remote", logging.Host(r.RemoteAddr), "reason", "bad_handshake")
		ws.Close()
		return
	}
	out := peerMsg{
		Type:     "hello",
		V:        peerProtocolVersion,
		ID:       user.ID,
		Name:     user.Name,
		Announce: m.node.announce,
		Cursor:   m.node.db.GetCursor(hello.ID),
		Position: m.node.db.SyncPosition(hello.ID),
		Channels: channelList(m.node.db, hello.ID),
	}
	if err := ws.WriteJSON(out); err != nil {
		ws.Close()
		return
	}
	c := m.newConn(ws, &hello)
	if host, port, err := net.SplitHostPort(c.announce); err == nil {
		if remote, _, err := net.SplitHostPort(r.RemoteAddr); err == nil &&
			(host == "localhost" || net.ParseIP(host).IsLoopback()) && !net.ParseIP(remote).IsLoopback() {
			c.announce = net.JoinHostPort(remote, port)
		}
	}
	m.register(c, false)
}

func (m *PeerMgr) newConn(ws *websocket.Conn, hello *peerMsg) *peerConn {
	return &peerConn{
		mgr:           m,
		conn:          ws,
		peerID:        hello.ID,
		peerName:      hello.Name,
		announce:      hello.Announce,
		helloCursor:   hello.Cursor, // where *their* backfill to us starts
		helloPosition: hello.Position,
		helloChannels: hello.Channels,
		send:          make(chan []byte, 64),
		syncWake:      make(chan struct{}, 1),
		done:          make(chan struct{}),
	}
}

// register takes ownership of a freshly handshaked conn: replaces any older
// conn for the same peer, persists identity/addr, flips presence, and starts
// the pumps plus the backfill stream addressed to their cursor.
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

func (m *PeerMgr) register(c *peerConn, manual bool) bool {
	n := m.node
	peerID := c.peerID
	m.mu.Lock()
	if n.db.MetaGet("removed_peer:"+peerID) != "" {
		if !manual || n.db.MetaSet("removed_peer:"+peerID, "") != nil {
			m.mu.Unlock()
			c.close()
			return false
		}
	}
	select {
	case <-m.stopped:
		m.mu.Unlock()
		c.close()
		return false
	default:
	}
	if m.conns[peerID] != nil {
		m.mu.Unlock()
		c.close()
		return true
	}
	f, err := n.db.FriendByID(peerID)
	if err != nil {
		slog.Error("friend lookup failed", "component", "peer", "peer_id", peerID, "err", err)
		m.mu.Unlock()
		c.close()
		return false
	}
	newFriend := f == nil
	if f == nil {
		f = &store.Friend{ID: peerID, Name: c.peerName, Addr: c.announce}
	}
	if c.peerName != "" {
		f.Name = c.peerName
	}
	if f.Name == "" {
		f.Name = "peer"
	}
	if c.addr != "" {
		f.Addr = c.addr
	} else if f.Addr == "" {
		f.Addr = c.announce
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
	m.conns[peerID] = c
	telemetry.PeersConnected.Set(float64(len(m.conns)))
	telemetry.PeerHandshakes.WithLabelValues(map[bool]string{true: "out", false: "in"}[c.addr != ""], "ok").Inc()
	slog.Info("peer connected", "component", "peer", "peer_id", peerID, "name", f.Name, "addr", f.Addr, "new_friend", newFriend)
	if newFriend {
		logging.Audit("friend.added", logging.OK, "target", peerID, "via", map[bool]string{true: "manual", false: "handshake"}[manual], "addr", f.Addr)
	}
	f.Online = true
	f.Tailnet = tailscale.OnlineAddr(f.Addr, tailscale.OnlineHosts())
	if newFriend {
		n.hub.broadcastUI(map[string]any{"type": "friend.added", "friend": f})
	}
	n.hub.broadcastUI(map[string]any{"type": "peer.online", "friend": f})
	m.mu.Unlock()

	// A peer can learn a channel from either a live event or the hello snapshot.
	for _, ch := range c.helloChannels {
		m.receiveChannel(ch, peerID)
	}

	if n.identity().ID < peerID {
		m.spawnDialLoop(peerID)
	}

	go c.writePump()
	go c.readPump()
	if c.helloPosition != nil {
		go c.syncMessages(*c.helloPosition)
	} else {
		go c.backfill(c.helloCursor)
	}
	n.mu.Lock()
	if chID := n.callRoom; chID != "" && channelForUser(chID, peerID) {
		c.sendJSON(peerMsg{Type: "call.event", ChannelID: chID, Action: "join"})
	}
	n.mu.Unlock()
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
			n.peerCallEvent(msg.ChannelID, c.peerID, msg.Action)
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
