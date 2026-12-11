package node

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"cove/internal/store"
	"cove/internal/tailscale"
	"cove/internal/telemetry"
)

type peerConn struct {
	mgr           *PeerMgr
	conn          *websocket.Conn
	peerID        string
	peerName      string
	addr          string // dial address (dialer side only)
	announce      string // address they announced in hello
	helloCursor   string // their cursor for us: backfill start
	helloPosition *int64
	helloChannels []store.Channel
	send          chan []byte
	syncWake      chan struct{}
	done          chan struct{}
	once          sync.Once
}

func (c *peerConn) sendJSON(v peerMsg) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case c.send <- b:
	case <-c.done:
	default:
		if v.Type != "typing" {
			slog.Warn("closing slow peer", "component", "peer", "peer_id", c.peerID)
			telemetry.SyncErrors.WithLabelValues("push").Inc()
			c.close()
		}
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
	telemetry.PeersConnected.Set(float64(len(m.conns)))
	slog.Info("peer disconnected", "component", "peer", "peer_id", c.peerID)
	c.close()
	m.node.db.SetFriendOnline(c.peerID, false)
	if f, err := m.node.db.FriendByID(c.peerID); err == nil && f != nil {
		f.Tailnet = tailscale.OnlineAddr(f.Addr, tailscale.OnlineHosts())
		m.node.hub.broadcastUI(map[string]any{"type": "peer.offline", "friend": f})
	}
	m.node.dropPeerCalls(c.peerID)
	m.mu.Unlock()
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

// backfill is the UUID-based sync path for peers without insertion positions.
func (c *peerConn) backfill(startCursor string) {
	const batch = 200
	cursor := startCursor
	for {
		select {
		case <-c.done:
			return
		default:
		}
		msgs, err := c.mgr.node.db.MessagesAfter(cursor, batch)
		if err != nil {
			slog.Error("backfill failed", "component", "peer", "peer_id", c.peerID, "err", err)
			telemetry.SyncErrors.WithLabelValues("backfill").Inc()
			return
		}
		if len(msgs) == 0 {
			return
		}
		cursor = msgs[len(msgs)-1].ID
		if !c.sendBatch(msgs, nil) {
			return
		}
		if len(msgs) < batch {
			return
		}
	}
}

func (c *peerConn) syncMessages(position int64) {
	const batch = 200
	for {
		msgs, next, err := c.mgr.node.db.MessagesSince(position, batch)
		if err != nil {
			slog.Error("sync failed", "component", "peer", "peer_id", c.peerID, "err", err)
			telemetry.SyncErrors.WithLabelValues("push").Inc()
			c.close()
			return
		}
		if len(msgs) > 0 {
			if !c.sendBatch(msgs, &next) {
				return
			}
			position = next
		}
		if len(msgs) < batch {
			select {
			case <-c.syncWake:
			case <-c.done:
				return
			}
		}
	}
}

func (c *peerConn) sendBatch(msgs []store.Message, position *int64) bool {
	visible := msgs[:0]
	for _, msg := range msgs {
		if channelForUser(msg.ChannelID, c.peerID) {
			visible = append(visible, msg)
		}
	}
	if len(visible) == 0 && position == nil {
		return true
	}
	data, err := json.Marshal(peerMsg{Type: "sync.batch", Msgs: visible, Position: position})
	if err != nil {
		return false
	}
	select {
	case c.send <- data:
		return true
	case <-c.done:
		return false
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
