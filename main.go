package main

import (
	"embed"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"cove/internal/ids"
	"cove/internal/node"
	"cove/internal/store"
	"cove/internal/tailscale"
)

//go:embed all:web/dist
var distFS embed.FS

func main() {
	addr := getEnv("COVE_ADDR", ":8080")
	dataDir := getEnv("COVE_DATA", "./data")
	blobsDir := filepath.Join(dataDir, "blobs")
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		log.Fatal(err)
	}

	db, err := store.Open(filepath.Join(dataDir, "cove.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	announce := os.Getenv("COVE_ANNOUNCE")
	if announce == "" {
		announce = defaultAnnounce(addr)
	}
	n := node.New(db, blobsDir, announce)

	uiKey, err := db.MetaGetOrSet("ui_key", ids.RandomHex(24))
	if err != nil {
		log.Fatal(err)
	}
	n.SetUIKey(uiKey)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	n.Start()

	log.Printf("cove node listening on %s (data: %s)", addr, dataDir)
	log.Printf("  announce: %s", announce)
	log.Printf("  UI key:   %s", uiKey)
	log.Printf("  open:     %s/?key=%s", uiBaseURL(listener.Addr().(*net.TCPAddr)), uiKey)
	dist, err := fs.Sub(distFS, "web/dist")
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.Serve(listener, n.Mux(dist)))
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// defaultAnnounce derives the reachable host:port: the tailnet DNS name when
// tailscale is installed, else loopback. The port comes from COVE_ADDR.
func defaultAnnounce(addr string) string {
	port := "8080"
	if _, p, err := net.SplitHostPort(addr); err == nil {
		port = p
	} else if strings.HasPrefix(addr, ":") {
		port = addr[1:]
	}
	if dns, err := tailscale.SelfDNS(); err == nil && dns != "" {
		return dns + ":" + port
	}
	return "127.0.0.1:" + port
}

func uiBaseURL(listener *net.TCPAddr) string {
	if secure := tailscale.ServeURL(listener); secure != "" {
		return secure
	}
	host := listener.IP.String()
	if listener.IP.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(listener.Port))
}
