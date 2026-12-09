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

var upgrader = websocket.Upgrader{ReadBufferSize: 4096}

// ---- event payloads (server -> client) ----

type messageEvent struct {
	Type    string  `json:"type"`
	Message Message `json:"message"`
}

type callStateEvent struct {
	Type      string  `json:"type"`
	ChannelID int64   `json:"channel_id"`
	UserIDs   []int64 `json:"user_ids"`
}

type peerUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type callStartEvent struct {
	Type      string     `json:"type"`
	ChannelID int64      `json:"channel_id"`
	Peers     []peerUser `json:"peers"`
}

type callPeerJoinedEvent struct {
	Type      string   `json:"type"`
	ChannelID int64    `json:"channel_id"`
	Peer      peerUser `json:"peer"`
}

type callPeerLeftEvent struct {
	Type      string `json:"type"`
	ChannelID int64  `json:"channel_id"`
	UserID    int64  `json:"user_id"`
}

type callSignalEvent struct {
	Type string          `json:"type"`
	From int64           `json:"from"`
	Data json.RawMessage `json:"data"`
}

type transferEvent struct {
	Type     string `json:"type"`
	UploadID string `json:"upload_id"`
	Status   string `json:"status"`
}

type errorEvent struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// clientEvent is the single shape accepted from clients; unused fields stay zero.
type clientEvent struct {
	Type      string          `json:"type"`
	ChannelID int64           `json:"channel_id"`
	Body      string          `json:"body"`
	UploadID  string          `json:"upload_id"`
	To        int64           `json:"to"`
	Data      json.RawMessage `json:"data"`
}

// ---- hub ----

type Hub struct {
	db      *DB
	croc    *CrocManager // set by main after construction (croc needs hub callbacks)
	mu      sync.Mutex
	clients map[int64][]*Client      // userID -> connections
	calls   map[int64]map[int64]bool // channelID -> userID -> in call
}

func newHub(db *DB) *Hub {
	return &Hub{db: db, clients: map[int64][]*Client{}, calls: map[int64]map[int64]bool{}}
}

func (h *Hub) add(c *Client) {
	h.mu.Lock()
	h.clients[c.user.ID] = append(h.clients[c.user.ID], c)
	h.mu.Unlock()
}

func (h *Hub) remove(c *Client) {
	h.mu.Lock()
	list := h.clients[c.user.ID]
	for i, cl := range list {
		if cl == c {
			h.clients[c.user.ID] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(h.clients[c.user.ID]) == 0 {
		delete(h.clients, c.user.ID)
	}
	h.mu.Unlock()
	// drop from any call we were in
	if c.inCall != 0 {
		h.leaveCall(c)
	}
}

func (h *Hub) sendToUser(userID int64, v any) {
	h.mu.Lock()
	list := h.clients[userID]
	h.mu.Unlock()
	for _, c := range list {
		c.sendJSON(v)
	}
}

func (h *Hub) broadcastAll(v any) {
	h.mu.Lock()
	var all []*Client
	for _, list := range h.clients {
		all = append(all, list...)
	}
	h.mu.Unlock()
	for _, c := range all {
		c.sendJSON(v)
	}
}

// broadcastToChannel sends to every client for text channels, or only the
// two members for DMs.
func (h *Hub) broadcastToChannel(ch Channel, v any) {
	if ch.Kind == "text" {
		h.broadcastAll(v)
		return
	}
	ids, err := h.db.channelMemberIDs(ch.ID)
	if err != nil {
		log.Printf("dm members: %v", err)
		return
	}
	for _, id := range ids {
		h.sendToUser(id, v)
	}
}

func (h *Hub) broadcastCallState(chID int64) {
	ch, err := h.db.channelByID(chID)
	if err != nil || ch == nil {
		return
	}
	h.mu.Lock()
	ids := make([]int64, 0, len(h.calls[chID]))
	for uid := range h.calls[chID] {
		ids = append(ids, uid)
	}
	h.mu.Unlock()
	h.broadcastToChannel(*ch, callStateEvent{Type: "call.state", ChannelID: chID, UserIDs: ids})
}

// broadcastTransfer notifies the channel that owns an upload's message that
// its croc transfer changed status.
func (h *Hub) broadcastTransfer(uploadID, status string) {
	if err := h.db.setTransferStatus(uploadID, status); err != nil {
		log.Printf("transfer status: %v", err)
		return
	}
	var chID int64
	err := h.db.QueryRow(`SELECT channel_id FROM messages WHERE upload_id=? LIMIT 1`, uploadID).Scan(&chID)
	if err != nil {
		return
	}
	ch, err := h.db.channelByID(chID)
	if err != nil || ch == nil {
		return
	}
	h.broadcastToChannel(*ch, transferEvent{Type: "transfer", UploadID: uploadID, Status: status})
}

func (h *Hub) joinCall(c *Client, chID int64) {
	h.mu.Lock()
	if c.inCall != 0 {
		h.removeCallLocked(c)
	}
	if h.calls[chID] == nil {
		h.calls[chID] = map[int64]bool{}
	}
	peers := make([]peerUser, 0, len(h.calls[chID]))
	for uid := range h.calls[chID] {
		if uid == c.user.ID {
			continue
		}
		if u, err := h.db.userByID(uid); err == nil && u != nil {
			peers = append(peers, peerUser{u.ID, u.Username})
		}
	}
	h.calls[chID][c.user.ID] = true
	c.inCall = chID
	h.mu.Unlock()

	c.sendJSON(callStartEvent{Type: "call.start", ChannelID: chID, Peers: peers})
	for _, p := range peers {
		h.sendToUser(p.ID, callPeerJoinedEvent{Type: "call.peer-joined", ChannelID: chID, Peer: peerUser{c.user.ID, c.user.Username}})
	}
	h.broadcastCallState(chID)
}

func (h *Hub) leaveCall(c *Client) {
	h.mu.Lock()
	chID := c.inCall
	if chID == 0 {
		h.mu.Unlock()
		return
	}
	delete(h.calls[chID], c.user.ID)
	if len(h.calls[chID]) == 0 {
		delete(h.calls, chID)
	}
	remaining := make([]int64, 0, len(h.calls[chID]))
	for uid := range h.calls[chID] {
		remaining = append(remaining, uid)
	}
	c.inCall = 0
	h.mu.Unlock()

	for _, uid := range remaining {
		h.sendToUser(uid, callPeerLeftEvent{Type: "call.peer-left", ChannelID: chID, UserID: c.user.ID})
	}
	h.broadcastCallState(chID)
}

func (h *Hub) removeCallLocked(c *Client) {
	chID := c.inCall
	if chID == 0 {
		return
	}
	delete(h.calls[chID], c.user.ID)
	if len(h.calls[chID]) == 0 {
		delete(h.calls, chID)
	}
	c.inCall = 0
}

// ---- client ----

type Client struct {
	hub    *Hub
	conn   *websocket.Conn
	user   User
	send   chan []byte
	inCall int64 // guarded by hub.mu
}

func (c *Client) sendJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case c.send <- b:
	default:
		// slow client: drop rather than block the hub
		log.Printf("dropping message for slow client %s", c.user.Username)
	}
}

func (a *App) ws(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	u, err := a.db.sessionUser(token)
	if err != nil || u == nil {
		httpError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &Client{hub: a.hub, conn: conn, user: *u, send: make(chan []byte, 64)}
	a.hub.add(c)
	go c.writePump()
	c.readPump()
}

func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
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

func (c *Client) readPump() {
	defer func() {
		c.hub.remove(c)
		close(c.send)
		c.conn.Close()
	}()
	c.conn.SetReadLimit(64 << 10)
	c.conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(70 * time.Second))
		return nil
	})

	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		c.hub.handleEvent(c, data)
	}
}

func (h *Hub) handleEvent(c *Client, data []byte) {
	var evt clientEvent
	if err := json.Unmarshal(data, &evt); err != nil {
		c.sendJSON(errorEvent{Type: "error", Message: "bad JSON"})
		return
	}
	switch evt.Type {
	case "message":
		h.handleMessage(c, &evt)
	case "call.join":
		h.handleCallJoin(c, &evt)
	case "call.leave":
		h.leaveCall(c)
	case "call.signal":
		h.handleSignal(c, &evt)
	default:
		c.sendJSON(errorEvent{Type: "error", Message: "unknown event type"})
	}
}

func (h *Hub) handleMessage(c *Client, evt *clientEvent) {
	body := strings.TrimSpace(evt.Body)
	if body == "" && evt.UploadID == "" {
		return
	}
	if len(body) > maxBodyLen {
		c.sendJSON(errorEvent{Type: "error", Message: "message too long"})
		return
	}
	ch, err := h.db.channelByID(evt.ChannelID)
	if err != nil || ch == nil {
		c.sendJSON(errorEvent{Type: "error", Message: "channel not found"})
		return
	}
	if ch.Kind == "dm" {
		ok, err := h.db.isChannelMember(ch.ID, c.user.ID)
		if err != nil || !ok {
			c.sendJSON(errorEvent{Type: "error", Message: "not a member of this DM"})
			return
		}
	}

	kind := "text"
	var upInfo *UploadInfo
	var storedName string
	if evt.UploadID != "" {
		up, stored, err := h.db.uploadByID(evt.UploadID)
		if err != nil || up == nil {
			c.sendJSON(errorEvent{Type: "error", Message: "upload not found"})
			return
		}
		owner, err := h.db.uploadOwner(up.ID)
		if err != nil || owner != c.user.ID {
			c.sendJSON(errorEvent{Type: "error", Message: "you can only send your own uploads"})
			return
		}
		upInfo = up
		storedName = stored
		if strings.HasPrefix(up.MIME, "image/") {
			kind = "image"
		} else {
			kind = "file"
		}
	}

	msg, err := h.db.insertMessage(ch.ID, c.user.ID, kind, body, evt.UploadID)
	if err != nil {
		log.Printf("insert message: %v", err)
		c.sendJSON(errorEvent{Type: "error", Message: "could not save message"})
		return
	}

	if kind == "file" {
		code := randomHex(5) // 10 hex chars; croc wants >6
		if err := h.db.insertTransfer(upInfo.ID, code); err != nil {
			log.Printf("insert transfer: %v", err)
		}
		if err := h.croc.Start(*upInfo, storedName, code); err != nil {
			log.Printf("croc start: %v", err)
			h.db.setTransferStatus(upInfo.ID, "failed")
		}
		msg, _ = h.db.messageByID(msg.ID) // reload with transfer info
	}

	h.broadcastToChannel(*ch, messageEvent{Type: "message", Message: msg})
}

func (h *Hub) handleCallJoin(c *Client, evt *clientEvent) {
	ch, err := h.db.channelByID(evt.ChannelID)
	if err != nil || ch == nil {
		c.sendJSON(errorEvent{Type: "error", Message: "channel not found"})
		return
	}
	if ch.Kind == "dm" {
		ok, err := h.db.isChannelMember(ch.ID, c.user.ID)
		if err != nil || !ok {
			return
		}
	}
	h.joinCall(c, ch.ID)
}

func (h *Hub) handleSignal(c *Client, evt *clientEvent) {
	h.mu.Lock()
	inCall := c.inCall
	allowed := inCall != 0 && h.calls[inCall][evt.To]
	h.mu.Unlock()
	if !allowed {
		return
	}
	h.sendToUser(evt.To, callSignalEvent{Type: "call.signal", From: c.user.ID, Data: evt.Data})
}
