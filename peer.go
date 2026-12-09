package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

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
	Channels  []Channel       `json:"channels,omitempty"`
	Msg       *Message        `json:"msg,omitempty"`
	Msgs      []Message       `json:"msgs,omitempty"`
	Channel   *Channel        `json:"channel,omitempty"`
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
// dial loop for every friend whose user id is lower than mine — the
// deterministic dialer rule: only one side ever initiates.
func (m *PeerMgr) start() {
	friends, err := m.node.db.listFriends()
	if err != nil {
		log.Printf("list friends: %v", err)
		return
	}
	for _, f := range friends {
		m.node.db.setFriendOnline(f.ID, false)
		if m.node.userID != "" && m.node.userID < f.ID {
			m.spawnDialLoop(f.ID)
		}
	}
}

func (m *PeerMgr) spawnDialLoop(peerID string) {
	m.mu.Lock()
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
func (m *PeerMgr) removeFriend(peerID string) {
	m.stopDialLoop(peerID)
	m.mu.Lock()
	c := m.conns[peerID]
	delete(m.conns, peerID)
	m.mu.Unlock()
	if c != nil {
		c.close()
	}
	m.node.db.removeFriend(peerID)
	m.node.hub.broadcastUI(map[string]any{"type": "friend.removed", "id": peerID})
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
		f, err := m.node.db.friendByID(peerID)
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
			m.register(c)
			backoff = m.dialBase
			continue
		}
		log.Printf("dial %s: %v", f.Addr, err)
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.DefaultDialer.DialContext(ctx, "ws://"+addr+"/peer", nil)
	if err != nil {
		return nil, nil, err
	}
	hello := peerMsg{
		Type:     "hello",
		V:        peerProtocolVersion,
		ID:       m.node.userID,
		Name:     m.node.userName,
		Announce: m.node.announce,
		Cursor:   m.node.db.getCursor(peerID),
		Channels: channelList(m.node.db),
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
	if theirHello.Type != "hello" || theirHello.V != peerProtocolVersion || theirHello.ID == "" {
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
	if hello.Type != "hello" || hello.V != peerProtocolVersion || hello.ID == "" {
		log.Printf("peer from %s: bad handshake", r.RemoteAddr)
		ws.Close()
		return
	}
	out := peerMsg{
		Type:     "hello",
		V:        peerProtocolVersion,
		ID:       m.node.userID,
		Name:     m.node.userName,
		Announce: m.node.announce,
		Cursor:   m.node.db.getCursor(hello.ID),
		Channels: channelList(m.node.db),
	}
	if err := ws.WriteJSON(out); err != nil {
		ws.Close()
		return
	}
	c := m.newConn(ws, &hello)
	m.register(c)
}

func (m *PeerMgr) newConn(ws *websocket.Conn, hello *peerMsg) *peerConn {
	return &peerConn{
		mgr:           m,
		conn:          ws,
		peerID:        hello.ID,
		peerName:      hello.Name,
		announce:      hello.Announce,
		helloCursor:   hello.Cursor, // where *their* backfill to us starts
		helloChannels: hello.Channels,
		send:          make(chan []byte, 64),
		done:          make(chan struct{}),
	}
}

// register takes ownership of a freshly handshaked conn: replaces any older
// conn for the same peer, persists identity/addr, flips presence, and starts
// the pumps plus the backfill stream addressed to their cursor.
// channelList is the hello payload's channel snapshot (errors -> empty).
func channelList(db *DB) []Channel {
	chs, err := db.listChannels()
	if err != nil {
		return nil
	}
	return chs
}

func (m *PeerMgr) register(c *peerConn) {
	n := m.node
	peerID := c.peerID

	// ingest channels the peer has that we missed while disconnected
	for _, ch := range c.helloChannels {
		n.db.insertChannel(ch)
	}

	f, err := n.db.friendByID(peerID)
	if err != nil {
		log.Printf("friend lookup: %v", err)
	}
	if f == nil {
		f = &Friend{ID: peerID, Name: c.peerName, Addr: c.announce}
		if f.Name == "" {
			f.Name = "peer"
		}
		n.db.addFriend(*f)
		n.hub.broadcastUI(map[string]any{"type": "friend.added", "friend": f})
	} else {
		if c.peerName != "" && c.peerName != f.Name {
			f.Name = c.peerName
		}
		if c.announce != "" {
			f.Addr = c.announce
		}
		n.db.addFriend(*f)
	}

	m.mu.Lock()
	if old, ok := m.conns[peerID]; ok && old != c {
		old.close()
	}
	m.conns[peerID] = c
	m.mu.Unlock()

	n.db.setFriendOnline(peerID, true)
	n.hub.broadcastUI(map[string]any{"type": "peer.online", "friend": f})

	if n.userID != "" && n.userID < peerID {
		m.spawnDialLoop(peerID)
	}

	go c.writePump()
	go c.readPump()
	go c.backfill(c.helloCursor)
}

// ---- peer connection ----

type peerConn struct {
	mgr           *PeerMgr
	conn          *websocket.Conn
	peerID        string
	peerName      string
	addr          string // dial address (dialer side only)
	announce      string // address they announced in hello
	helloCursor   string // their cursor for us: backfill start
	helloChannels []Channel
	send          chan []byte
	done          chan struct{}
	once          sync.Once
}

func (c *peerConn) sendJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case c.send <- b:
	case <-c.done:
	default:
		log.Printf("dropping message for slow peer %s", c.peerID)
	}
}

func (c *peerConn) close() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
	})
}

// unregister cleans up after a conn dies. Safe to call from both pumps: only
// the first caller (the one still owning the map slot) does the cleanup.
func (m *PeerMgr) unregister(c *peerConn) {
	m.mu.Lock()
	if m.conns[c.peerID] != c {
		m.mu.Unlock()
		c.close()
		return
	}
	delete(m.conns, c.peerID)
	m.mu.Unlock()

	c.close()
	m.node.db.setFriendOnline(c.peerID, false)
	if f, err := m.node.db.friendByID(c.peerID); err == nil && f != nil {
		m.node.hub.broadcastUI(map[string]any{"type": "peer.offline", "friend": f})
	}
	m.node.dropPeerCalls(c.peerID)
}

func (c *peerConn) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		c.mgr.unregister(c)
	}()
	for {
		select {
		case msg, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

// backfill streams every message newer than their hello cursor, in id order,
// in batches. The receiver dedupes; the cursor advances even for discarded
// messages, so this converges.
func (c *peerConn) backfill(startCursor string) {
	const batch = 200
	cursor := startCursor
	for {
		select {
		case <-c.done:
			return
		default:
		}
		msgs, err := c.mgr.node.db.messagesAfter(cursor, batch)
		if err != nil {
			log.Printf("backfill from %s: %v", c.peerID, err)
			return
		}
		if len(msgs) == 0 {
			return
		}
		c.sendJSON(peerMsg{Type: "sync.batch", Msgs: msgs})
		cursor = msgs[len(msgs)-1].ID
		if len(msgs) < batch {
			return
		}
	}
}

func (c *peerConn) readPump() {
	defer c.mgr.unregister(c)
	c.conn.SetReadLimit(8 << 20) // batches of 200 messages
	c.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		return nil
	})
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg peerMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		c.mgr.handlePeerMsg(c, &msg)
	}
}

func (m *PeerMgr) handlePeerMsg(c *peerConn, msg *peerMsg) {
	n := m.node
	switch msg.Type {
	case "sync.batch":
		for i := range msg.Msgs {
			n.deliverMessage(msg.Msgs[i], c.peerID)
		}
	case "msg.new":
		if msg.Msg != nil {
			n.deliverMessage(*msg.Msg, c.peerID)
		}
	case "channel.new":
		if msg.Channel != nil {
			n.db.insertChannel(*msg.Channel)
			n.hub.broadcastUI(map[string]any{"type": "channel.new", "channel": msg.Channel})
		}
	case "call.event":
		n.peerCallEvent(msg.ChannelID, c.peerID, msg.Action)
	case "call.signal":
		n.hub.broadcastUI(map[string]any{"type": "call.signal", "from": msg.From, "data": msg.Data})
	default:
		// unknown types are ignored — forward compatibility
	}
}

// ---- outbound gossip ----

func (m *PeerMgr) forEachConn(fn func(*peerConn)) {
	m.mu.Lock()
	conns := make([]*peerConn, 0, len(m.conns))
	for _, c := range m.conns {
		conns = append(conns, c)
	}
	m.mu.Unlock()
	for _, c := range conns {
		fn(c)
	}
}

// gossipMsg sends a newly inserted message to all peers except `except`
// (the peer it arrived from — they already have it).
func (m *PeerMgr) gossipMsg(msg Message, except string) {
	m.forEachConn(func(c *peerConn) {
		if c.peerID != except {
			c.sendJSON(peerMsg{Type: "msg.new", Msg: &msg})
		}
	})
}

func (m *PeerMgr) gossipChannel(ch Channel) {
	m.forEachConn(func(c *peerConn) {
		c.sendJSON(peerMsg{Type: "channel.new", Channel: &ch})
	})
}

func (m *PeerMgr) gossipCall(chID, action string) {
	m.forEachConn(func(c *peerConn) {
		c.sendJSON(peerMsg{Type: "call.event", ChannelID: chID, Action: action})
	})
}

func (m *PeerMgr) sendSignal(toPeerID string, from string, data json.RawMessage) {
	m.mu.Lock()
	c := m.conns[toPeerID]
	m.mu.Unlock()
	if c == nil {
		return
	}
	c.sendJSON(peerMsg{Type: "call.signal", From: from, Data: data})
}

// close shuts down every connection and dial loop. Call once (tests).
func (m *PeerMgr) close() {
	close(m.stopped)
	m.mu.Lock()
	loops := m.loops
	m.loops = map[string]chan struct{}{}
	conns := m.conns
	m.conns = map[string]*peerConn{}
	m.mu.Unlock()
	for _, stop := range loops {
		close(stop)
	}
	for _, c := range conns {
		c.close()
	}
}
