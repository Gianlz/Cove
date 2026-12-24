package node

import (
	"encoding/json"

	"cove/internal/store"
)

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
func (m *PeerMgr) gossipMsg(msg store.Message, except string) {
	m.forEachConn(func(c *peerConn) {
		if c.peerID == except || !channelForUser(msg.ChannelID, c.peerID) {
			return
		}
		if c.helloPosition != nil {
			select {
			case c.syncWake <- struct{}{}:
			default:
			}
		} else {
			c.sendJSON(peerMsg{Type: "msg.new", Msg: &msg})
		}
	})
}

func (m *PeerMgr) gossipChannel(ch store.Channel) {
	m.sendChannel(ch, "")
}

func (m *PeerMgr) sendChannel(ch store.Channel, except string) {
	m.forEachConn(func(c *peerConn) {
		if c.peerID != except && channelForUser(ch.ID, c.peerID) {
			c.sendJSON(peerMsg{Type: "channel.new", Channel: &ch})
		}
	})
}

func (m *PeerMgr) gossipCall(chID, action, session string) {
	m.forEachConn(func(c *peerConn) {
		if channelForUser(chID, c.peerID) {
			c.sendJSON(peerMsg{Type: "call.event", ChannelID: chID, Action: action, ID: session})
		}
	})
}

// gossipTyping announces typing to connected members of the channel.
func (m *PeerMgr) gossipTyping(chID string) {
	user := m.node.identity()
	m.forEachConn(func(c *peerConn) {
		if channelForUser(chID, c.peerID) {
			c.sendJSON(peerMsg{Type: "typing", ChannelID: chID, From: user.ID, Name: user.Name})
		}
	})
}

func (m *PeerMgr) sendSignal(toPeerID, from, chID string, data json.RawMessage) {
	m.mu.Lock()
	c := m.conns[toPeerID]
	m.mu.Unlock()
	if c == nil {
		return
	}
	c.sendJSON(peerMsg{Type: "call.signal", ChannelID: chID, From: from, Data: data})
}

// close shuts down every connection and dial loop. Safe to call twice.
func (m *PeerMgr) close() { m.closeOnce.Do(m.doClose) }

func (m *PeerMgr) doClose() {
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
	m.cancel()
	if m.tr != nil {
		m.tr.Close()
	}
}
