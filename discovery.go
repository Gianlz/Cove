package main

import (
	"encoding/json"
	"log"
	"os/exec"
	"strings"
)

// tsPeerInfo mirrors the fields of `tailscale status --json` we care about.
type tsPeerInfo struct {
	DNSName      string   `json:"DNSName"`
	HostName     string   `json:"HostName"`
	Online       bool     `json:"Online"`
	TailscaleIPs []string `json:"TailscaleIPs"`
}

type tsStatus struct {
	Self tsPeerInfo            `json:"Self"`
	Peer map[string]tsPeerInfo `json:"Peer"`
}

const discoverPort = "8080"

func tailscaleStatus() (*tsStatus, error) {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return nil, err
	}
	var st tsStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// tailscaleSelfDNS returns this node's tailnet DNS name (trailing dot
// trimmed), "" when tailscale isn't available.
func tailscaleSelfDNS() (string, error) {
	st, err := tailscaleStatus()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(st.Self.DNSName, "."), nil
}

// tailscalePeers returns the online peer devices on this tailnet. Self is
// excluded.
func tailscalePeers() ([]tsPeerInfo, error) {
	st, err := tailscaleStatus()
	if err != nil {
		return nil, err
	}
	return parseTailscalePeers(st), nil
}

func parseTailscalePeers(st *tsStatus) []tsPeerInfo {
	selfDNS := strings.TrimSuffix(st.Self.DNSName, ".")
	var peers []tsPeerInfo
	for _, p := range st.Peer {
		if !p.Online {
			continue
		}
		host := strings.TrimSuffix(p.DNSName, ".")
		if host == "" && len(p.TailscaleIPs) > 0 {
			host = p.TailscaleIPs[0]
		}
		if host == "" || host == selfDNS {
			continue
		}
		peers = append(peers, tsPeerInfo{DNSName: host, HostName: p.HostName, TailscaleIPs: p.TailscaleIPs})
	}
	return peers
}

// discoverPeerAddr turns a manual "add friend" input into host:port.
func discoverPeerAddr(input string) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return ""
	}
	if strings.Contains(input, ":") {
		return input
	}
	return input + ":" + discoverPort
}

// scanTailnet scans the tailnet and probes every online device for a cove
// node. Probing = full hello handshake; anyone who answers is added as a
// friend (their side auto-adds us the same way). Returns the friends found.
func (n *Node) scanTailnet() ([]Friend, error) {
	peers, err := tailscalePeers()
	if err != nil {
		return nil, err
	}
	added := []Friend{}
	for _, p := range peers {
		addr := p.DNSName + ":" + discoverPort
		c, hello, err := n.peers.dialOnce(addr, "")
		if err != nil {
			log.Printf("discover %s: %v", addr, err)
			continue
		}
		c.close() // probes are throwaway; the dial loop or their dial keeps us linked
		f, err := n.db.friendByID(hello.ID)
		if err != nil || f == nil {
			name := hello.Name
			if name == "" {
				name = p.HostName
			}
			if name == "" {
				name = "peer"
			}
			f = &Friend{ID: hello.ID, Name: name, Addr: addr}
			n.db.addFriend(*f)
			n.hub.broadcastUI(map[string]any{"type": "friend.added", "friend": f})
			added = append(added, *f)
		} else {
			added = append(added, *f)
		}
		if n.userID != "" && n.userID < f.ID {
			n.peers.spawnDialLoop(f.ID)
		}
	}
	return added, nil
}
