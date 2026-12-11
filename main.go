package main

import (
	"embed"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/node"
	"cove/internal/store"
	"cove/internal/tailscale"
	"cove/internal/telemetry"
)

//go:embed all:web/dist
var distFS embed.FS

func main() {
	addr := getEnv("COVE_ADDR", ":8080")
	dataDir := getEnv("COVE_DATA", "./data")
	announce := os.Getenv("COVE_ANNOUNCE")
	if announce == "" {
		announce = defaultAnnounce(addr)
	}

	// Structured logging (COVE_LOG_LEVEL/FORMAT/FILE). The startup banner
	// below stays on plain stderr: it prints the UI key.
	logCfg := logging.FromEnv(os.Getenv)
	logCfg.Instance = announce
	closeLog, err := logging.Setup(logCfg, os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer closeLog()

	blobsDir := filepath.Join(dataDir, "blobs")
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		logging.Fatal("create data dir", err, "dir", blobsDir)
	}

	db, err := store.Open(filepath.Join(dataDir, "cove.db"))
	if err != nil {
		logging.Fatal("open database", err, "dir", dataDir)
	}
	defer db.Close()

	n := node.New(db, blobsDir, announce)

	uiKey, err := db.MetaGetOrSet("ui_key", ids.RandomHex(24))
	if err != nil {
		logging.Fatal("load ui key", err)
	}
	n.SetUIKey(uiKey)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		logging.Fatal("listen", err, "addr", addr)
	}
	if maddr := os.Getenv("COVE_METRICS_ADDR"); maddr != "" {
		stop, err := telemetry.Serve(maddr)
		if err != nil {
			logging.Fatal("metrics listener", err, "addr", maddr)
		}
		defer stop()
	}
	n.Start()

	log.Printf("cove node listening on %s (data: %s)", addr, dataDir)
	log.Printf("  announce: %s", announce)
	log.Printf("  UI key:   %s", uiKey)
	log.Printf("  open:     %s/?key=%s", uiBaseURL(listener.Addr().(*net.TCPAddr)), uiKey)
	slog.Info("node started", "addr", addr, "data_dir", dataDir, "log_level", logCfg.Level.String(),
		"log_file", logCfg.File, "metrics_addr", os.Getenv("COVE_METRICS_ADDR"))
	dist, err := fs.Sub(distFS, "web/dist")
	if err != nil {
		logging.Fatal("embedded ui", err)
	}

	// flush logs and exit cleanly on SIGINT/SIGTERM
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		s := <-sig
		slog.Info("shutting down", "signal", s.String())
		closeLog()
		os.Exit(0)
	}()
	if err := http.Serve(listener, n.Mux(dist)); err != nil {
		logging.Fatal("http server stopped", err)
	}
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
