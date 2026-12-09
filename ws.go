package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var uiUpgrader = websocket.Upgrader{ReadBufferSize: 64 << 10}

// uiEvent is the single shape accepted from browser clients; unused fields
// stay zero per event type.
type uiEvent struct {
	Type      string          `json:"type"`
	ChannelID string          `json:"channel_id"`
	Body      string          `json:"body"`
	Blob      *BlobInfo       `json:"blob"`
	To        string          `json:"to"`
	Data      json.RawMessage `json:"data"`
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
func (h *Hub) broadcastUI(v any) {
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
		c.sendJSON(b)
	}
}

type UIClient struct {
	hub  *Hub
	conn *websocket.Conn
	send chan []byte
}

func (c *UIClient) sendJSON(b []byte) {
	select {
	case c.send <- b:
	default:
		// slow tab: drop rather than block the hub
		log.Printf("dropping message for slow UI client")
	}
}

func (n *Node) ws(w http.ResponseWriter, r *http.Request) {
	conn, err := uiUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &UIClient{hub: n.hub, conn: conn, send: make(chan []byte, 64)}
	n.hub.add(c)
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
		}
	}
}

func (c *UIClient) readPump() {
	defer c.conn.Close()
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
	select {
	case c.send <- b:
	default:
	}
}

func (n *Node) handleUIEvent(c *UIClient, evt *uiEvent) {
	switch evt.Type {
	case "message":
		n.uiMessage(c, evt)
	case "call.join":
		n.uiJoinCall(c, evt)
	case "call.leave":
		n.leaveCall(evt.ChannelID)
	case "call.signal":
		n.peers.sendSignal(evt.To, n.userID, evt.Data)
	default:
		c.sendEvent(map[string]any{"type": "error", "message": "unknown event type"})
	}
}

func (n *Node) uiMessage(c *UIClient, evt *uiEvent) {
	body := strings.TrimSpace(evt.Body)
	if body == "" && evt.Blob == nil {
		return
	}
	if len(body) > maxBodyLen {
		c.sendEvent(map[string]any{"type": "error", "message": "message too long"})
		return
	}
	if n.userID == "" {
		c.sendEvent(map[string]any{"type": "error", "message": "set a username first"})
		return
	}
	// DM channels: only the pair may post
	if a, b, ok := dmPair(evt.ChannelID); ok && a != n.userID && b != n.userID {
		c.sendEvent(map[string]any{"type": "error", "message": "not a member of this DM"})
		return
	}

	kind := "text"
	var blob *BlobInfo
	if evt.Blob != nil {
		// the blob must already exist on this node (uploaded via /api/upload)
		if !n.blobExists(evt.Blob.ID, evt.Blob.Name) {
			c.sendEvent(map[string]any{"type": "error", "message": "blob not found — upload again"})
			return
		}
		blob = &BlobInfo{
			ID:     evt.Blob.ID,
			Name:   evt.Blob.Name,
			Size:   evt.Blob.Size,
			MIME:   evt.Blob.MIME,
			Origin: n.announce,
		}
		if strings.HasPrefix(blob.MIME, "image/") {
			kind = "image"
		} else {
			kind = "file"
		}
	}

	m := Message{
		ID:         newID(),
		ChannelID:  evt.ChannelID,
		SenderID:   n.userID,
		SenderName: n.userName,
		Kind:       kind,
		Body:       body,
		CreatedAt:  time.Now().UnixMilli(),
		Blob:       blob,
	}
	n.deliverMessage(m, "")
}

func (n *Node) uiJoinCall(c *UIClient, evt *uiEvent) {
	if n.userID == "" {
		return
	}
	roster := n.joinCall(evt.ChannelID)
	c.sendEvent(map[string]any{"type": "call.start", "channel_id": evt.ChannelID, "peers": roster})
}
