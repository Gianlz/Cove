package tailscale

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestServeURLMatchesCoveListener(t *testing.T) {
	const config = `{
		"TCP": {"443": {"HTTPS": true}},
		"Web": {"cove.example.ts.net:443": {"Handlers": {
			"/": {"Proxy": "http://127.0.0.1:8080"}
		}}}
	}`
	tests := []struct {
		name   string
		config string
		ip     net.IP
		port   int
		want   string
	}{
		{"default HTTPS", config, net.IPv6zero, 8080, "https://cove.example.ts.net"},
		{"alternate HTTPS port", strings.ReplaceAll(config, "443", "8443"), net.IPv4zero, 8080, "https://cove.example.ts.net:8443"},
		{"different backend port", config, net.IPv6zero, 8081, ""},
		{"different backend interface", config, net.ParseIP("100.95.103.105"), 8080, ""},
		{"HTTP only", strings.Replace(config, "true", "false", 1), net.IPv6zero, 8080, ""},
		{"subpath", strings.Replace(config, `"/"`, `"/other"`, 1), net.IPv6zero, 8080, ""},
		{"public endpoint", strings.TrimSuffix(config, "}") + `,"AllowFunnel":{"cove.example.ts.net:443":true}}`, net.IPv6zero, 8080, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var status serveStatus
			if err := json.Unmarshal([]byte(tt.config), &status); err != nil {
				t.Fatal(err)
			}
			listener := &net.TCPAddr{IP: tt.ip, Port: tt.port}
			if got := status.uiURL(listener); got != tt.want {
				t.Fatalf("Serve URL = %q, want %q", got, tt.want)
			}
		})
	}
}
