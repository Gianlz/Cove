package node

import (
	"log/slog"
	"net"
	"strings"

	"cove/internal/store"
	"cove/internal/tailscale"
)

const discoverPort = "8080"

// discoverPeerAddr turns a manual "add friend" input into host:port.
func discoverPeerAddr(input string) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return ""
	}
	if _, _, err := net.SplitHostPort(input); err == nil {
		return input
	}
	return net.JoinHostPort(strings.Trim(strings.TrimSuffix(input, "."), "[]"), discoverPort)
}

// scanTailnet scans the tailnet and probes every online device for a cove
// node. A successful handshake links the two nodes.
func (n *Node) scanTailnet() ([]store.Friend, error) {
	peers, err := tailscale.Peers()
	if err != nil {
		return nil, err
	}
	added := []store.Friend{}
	for _, p := range peers {
		addr := net.JoinHostPort(p.DNSName, discoverPort)
		c, _, err := n.peers.dialOnce(addr, "")
		if err != nil {
			slog.Debug("discover probe failed", "component", "discover", "addr", addr, "err", err)
			continue
		}
		if !n.peers.register(c, false) {
			continue
		}
		if f, err := n.db.FriendByID(c.peerID); err == nil && f != nil {
			added = append(added, *f)
		}
	}
	return added, nil
}
