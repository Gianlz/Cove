package node

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/store"
	"cove/internal/telemetry"

	"github.com/gorilla/websocket"
)

var uiUpgrader = websocket.Upgrader{ReadBufferSize: 64 << 10}

// uiEvent is the single shape accepted from browser clients; unused fields
// stay zero per event type.
type uiEvent struct {
	Type      string          `json:"type"`
	ChannelID string          `json:"channel_id"`
	Body      string          `json:"body"`
	Blob      *store.BlobInfo `json:"blob"`
	To        string          `json:"to"`
	Data      json.RawMessage `json:"data"`
	Ref       string          `json:"ref"`     // message: client id, echoed in the reply
	Session   string          `json:"session"` // call.join: the browser's call instance
	Resume    bool            `json:"resume"`  // call.join: reconnecting to a call still running
}

type Hub struct {
	node    *Node
	mu      sync.Mutex
	clients map[*UIClient]bool
}

func newHub(n *Node) *Hub {
	return &Hub{node: n, clients: map[*UIClient]bool{}}
}

func (h *Hub) add(c *UIClient) {
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()
}

func (h *Hub) remove(c *UIClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

// broadcastUI pushes an event to every open browser tab.
func (h *Hub) broadcastUI(v map[string]any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	clients := make([]*UIClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		c.sendJSON(b, v["type"] == "typing")
	}
}

type UIClient struct {
	hub  *Hub
	conn *websocket.Conn
	send chan []byte
	done chan struct{}
}

func (c *UIClient) sendJSON(b []byte, ephemeral bool) {
	select {
	case c.send <- b:
	case <-c.done:
	default:
		if !ephemeral {
			slog.Warn("closing slow UI client", "component", "ws")
			c.conn.Close()
		}
	}
}

func (n *Node) ws(w http.ResponseWriter, r *http.Request) {
	conn, err := uiUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &UIClient{hub: n.hub, conn: conn, send: make(chan []byte, 64), done: make(chan struct{})}
	n.sendCallRosters(c)
	telemetry.UIClients.Inc()
	started := time.Now()
	logging.Audit("ui.connected", logging.OK, "actor", n.identity().ID, "remote", logging.Host(r.RemoteAddr))
	defer func() {
		telemetry.UIClients.Dec()
		logging.Audit("ui.disconnected", logging.OK, "actor", n.identity().ID, "remote", logging.Host(r.RemoteAddr),
			"duration_s", int(time.Since(started).Seconds()))
	}()
	go c.writePump()
	c.readPump()
}

func (c *UIClient) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		c.hub.remove(c)
		c.conn.Close()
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

func (c *UIClient) readPump() {
	defer func() {
		close(c.done)
		c.hub.remove(c)
		c.conn.Close()
		c.hub.node.detachCall(c)
	}()
	c.conn.SetReadLimit(64 << 10)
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
		var evt uiEvent
		if err := json.Unmarshal(data, &evt); err != nil {
			slog.Debug("bad UI frame", "component", "ws", "err", err)
			c.sendEvent(map[string]any{"type": "error", "message": "bad JSON"})
			continue
		}
		c.hub.node.handleUIEvent(c, &evt)
	}
}

func (c *UIClient) sendEvent(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.sendJSON(b, false)
}

func (n *Node) handleUIEvent(c *UIClient, evt *uiEvent) {
	switch evt.Type {
	case "message":
		n.uiMessage(c, evt)
	case "typing":
		n.uiTyping(evt)
	case "call.join":
		n.uiJoinCall(c, evt)
	case "call.leave":
		n.leaveCall(c, evt.ChannelID)
	case "call.signal":
		if n.canSendSignal(c, evt.To, evt.ChannelID) {
			n.peers.sendSignal(evt.To, n.identity().ID, evt.ChannelID, evt.Data)
		}
	default:
		c.sendEvent(map[string]any{"type": "error", "message": "unknown event type"})
	}
}

func (n *Node) uiMessage(c *UIClient, evt *uiEvent) {
	// every reply carries the ref, so the browser knows which message it is about
	ack := func() {
		if evt.Ref != "" {
			c.sendEvent(map[string]any{"type": "message.ack", "ref": evt.Ref})
		}
	}
	fail := func(reason string) {
		c.sendEvent(map[string]any{"type": "error", "message": reason, "ref": evt.Ref})
	}
	body := strings.TrimSpace(evt.Body)
	if body == "" && evt.Blob == nil {
		return
	}
	if utf8.RuneCountInString(body) > maxBodyLen {
		fail("message too long")
		return
	}
	user := n.identity()
	if user.ID == "" {
		fail("set a username first")
		return
	}
	// DM channels: only the pair may post
	if !channelForUser(evt.ChannelID, user.ID) {
		logging.Audit("message.send", logging.Denied, "actor", user.ID, "target", evt.ChannelID, "reason", "not_dm_member")
		fail("not a member of this DM")
		return
	}

	kind := "text"
	var blob *store.BlobInfo
	if evt.Blob != nil {
		// the blob must already exist on this node (uploaded via /api/upload)
		if !n.blobExists(evt.Blob.ID) {
			fail("blob not found — upload again")
			return
		}
		blob = &store.BlobInfo{
			ID:     evt.Blob.ID,
			Name:   evt.Blob.Name,
			Size:   evt.Blob.Size,
			MIME:   evt.Blob.MIME,
			Origin: n.identity().ID,
		}
		if inlineMIME(blob.MIME) {
			kind = "image"
		} else {
			kind = "file"
		}
	}

	m := store.Message{
		ID:         ids.New(),
		ChannelID:  evt.ChannelID,
		SenderID:   user.ID,
		SenderName: user.Name,
		Kind:       kind,
		Body:       body,
		CreatedAt:  time.Now().UnixMilli(),
		Blob:       blob,
	}
	if evt.Ref != "" {
		if _, sent := n.sentRefs.LoadOrStore(evt.Ref, true); sent {
			ack()
			return
		}
	}
	if err := n.deliverMessage(m, ""); err != nil {
		n.sentRefs.Delete(evt.Ref)
		fail("could not save message")
		return
	}
	ack()
}

// uiTyping pings peer nodes only — no local echo (your own tabs never show
// your typing) and no error replies: typing is ephemeral, drop silently.
func (n *Node) uiTyping(evt *uiEvent) {
	user := n.identity()
	if user.ID == "" || evt.ChannelID == "" {
		return
	}
	// DM channels: only the pair may type
	if !channelForUser(evt.ChannelID, user.ID) {
		return
	}
	n.peers.gossipTyping(evt.ChannelID)
}

func (n *Node) uiJoinCall(c *UIClient, evt *uiEvent) {
	user := n.identity()
	if user.ID == "" || evt.ChannelID == "" || !channelForUser(evt.ChannelID, user.ID) {
		return
	}
	n.joinCall(c, evt.ChannelID, evt.Session, evt.Resume)
}
