// Package tailscale wraps the tailscale CLI: tailnet status, peer devices,
// and the HTTPS URL `tailscale serve` exposes for the local UI.
package tailscale

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// PeerInfo mirrors the fields of `tailscale status --json` we care about.
type PeerInfo struct {
	DNSName      string   `json:"DNSName"`
	HostName     string   `json:"HostName"`
	Online       bool     `json:"Online"`
	TailscaleIPs []string `json:"TailscaleIPs"`
}

type status struct {
	Self PeerInfo            `json:"Self"`
	Peer map[string]PeerInfo `json:"Peer"`
}

func fetchStatus() (*status, error) {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return nil, err
	}
	var st status
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// SelfDNS returns this node's tailnet DNS name (trailing dot
// trimmed), "" when tailscale isn't available.
func SelfDNS() (string, error) {
	st, err := fetchStatus()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(st.Self.DNSName, "."), nil
}

type serveStatus struct {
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

func ServeURL(listener *net.TCPAddr) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "tailscale", "serve", "status", "--json").Output()
	if err != nil {
		return ""
	}
	var status serveStatus
	if err := json.Unmarshal(raw, &status); err != nil {
		return ""
	}
	return status.uiURL(listener)
}

func (s serveStatus) uiURL(listener *net.TCPAddr) string {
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

// Peers returns the online peer devices on this tailnet. Self is
// excluded.
func Peers() ([]PeerInfo, error) {
	st, err := fetchStatus()
	if err != nil {
		return nil, err
	}
	return parsePeers(st), nil
}

func parsePeers(st *status) []PeerInfo {
	selfDNS := strings.TrimSuffix(st.Self.DNSName, ".")
	var peers []PeerInfo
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
		peers = append(peers, PeerInfo{DNSName: host, HostName: p.HostName, TailscaleIPs: p.TailscaleIPs})
	}
	return peers
}

// OnlineHosts returns the set of hostnames and IPs of devices
// currently online on the tailnet, for presence checks. nil when the
// tailscale CLI isn't available.
func OnlineHosts() map[string]bool {
	st, err := fetchStatus()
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

// OnlineAddr reports whether a friend's announce address belongs to a
// device currently online on the tailnet.
func OnlineAddr(addr string, hosts map[string]bool) bool {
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
