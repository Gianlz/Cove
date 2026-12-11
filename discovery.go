package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"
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

type tsServeStatus struct {
	TCP map[string]struct {
		HTTPS bool
	}
	Web map[string]struct {
		Handlers map[string]struct {
			Proxy string
		}
	}
	AllowFunnel map[string]bool
}

func tailscaleServeURL(listener *net.TCPAddr) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "tailscale", "serve", "status", "--json").Output()
	if err != nil {
		return ""
	}
	var status tsServeStatus
	if err := json.Unmarshal(raw, &status); err != nil {
		return ""
	}
	return status.uiURL(listener)
}

func (s tsServeStatus) uiURL(listener *net.TCPAddr) string {
	best := ""
	for authority, server := range s.Web {
		host, port, err := net.SplitHostPort(authority)
		if err != nil || !s.TCP[port].HTTPS || s.AllowFunnel[authority] {
			continue
		}
		proxy, err := url.Parse(server.Handlers["/"].Proxy)
		if err != nil || proxy.Scheme != "http" || (proxy.Path != "" && proxy.Path != "/") {
			continue
		}
		targetPort := proxy.Port()
		if targetPort == "" {
			targetPort = "80"
		}
		targetHost := proxy.Hostname()
		targetIP := net.ParseIP(targetHost)
		localTarget := targetIP.IsLoopback() || targetHost == "localhost"
		matchesHost := targetIP.Equal(listener.IP) ||
			(listener.IP.IsUnspecified() && localTarget) ||
			(listener.IP.IsLoopback() && targetHost == "localhost")
		if targetPort != strconv.Itoa(listener.Port) || !matchesHost {
			continue
		}
		if port == "443" {
			return "https://" + host
		}
		if best == "" || authority < best {
			best = authority
		}
	}
	if best == "" {
		return ""
	}
	return "https://" + best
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

// tailnetOnlineHosts returns the set of hostnames and IPs of devices
// currently online on the tailnet, for presence checks. nil when the
// tailscale CLI isn't available.
func tailnetOnlineHosts() map[string]bool {
	st, err := tailscaleStatus()
	if err != nil {
		return nil
	}
	hosts := map[string]bool{}
	for _, p := range st.Peer {
		if !p.Online {
			continue
		}
		if h := strings.TrimSuffix(p.DNSName, "."); h != "" {
			hosts[strings.ToLower(h)] = true
		}
		for _, ip := range p.TailscaleIPs {
			hosts[ip] = true
		}
	}
	return hosts
}

// tailnetOnlineAddr reports whether a friend's announce address belongs to a
// device currently online on the tailnet.
func tailnetOnlineAddr(addr string, hosts map[string]bool) bool {
	if len(hosts) == 0 {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	return hosts[strings.ToLower(host)]
}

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
func (n *Node) scanTailnet() ([]Friend, error) {
	peers, err := tailscalePeers()
	if err != nil {
		return nil, err
	}
	added := []Friend{}
	for _, p := range peers {
		addr := net.JoinHostPort(p.DNSName, discoverPort)
		c, _, err := n.peers.dialOnce(addr, "")
		if err != nil {
			log.Printf("discover %s: %v", addr, err)
			continue
		}
		if !n.peers.register(c, false) {
			continue
		}
		if f, err := n.db.friendByID(c.peerID); err == nil && f != nil {
			added = append(added, *f)
		}
	}
	return added, nil
}
