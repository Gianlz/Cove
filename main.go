package main

import (
	"crypto/tls"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/node"
	"cove/internal/store"
	"cove/internal/telemetry"
	"cove/internal/uicert"
	"cove/internal/update"
)

//go:embed all:web/dist
var distFS embed.FS

func main() {
	// `cove --version` is also how a downloaded update proves what it is
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(update.Version)
		return
	}
	// update first: if a newer release exists this replaces the binary and
	// restarts into it, otherwise it returns immediately
	update.Run()

	addr := getEnv("COVE_ADDR", "127.0.0.1:8080")     // browser UI (TCP, loopback by default)
	peerAddr := getEnv("COVE_PEER_ADDR", "[::]:8080") // friends (QUIC/UDP over IPv6)
	dataDir := os.Getenv("COVE_DATA")
	if dataDir == "" {
		dataDir = defaultDataDir()
	}
	instance, _ := os.Hostname()
	if instance == "" {
		instance = "cove"
	}

	// Structured logging (COVE_LOG_LEVEL/FORMAT/FILE). The startup banner
	// below stays on plain stderr: it prints the UI key.
	logCfg := logging.FromEnv(os.Getenv)
	logCfg.Instance = instance
	closeLog, err := logging.Setup(logCfg, os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer closeLog()

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		logging.Fatal("create data dir", err, "dir", dataDir)
	}
	blobsDir := filepath.Join(dataDir, "blobs")
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		logging.Fatal("create data dir", err, "dir", blobsDir)
	}

	db, err := store.Open(filepath.Join(dataDir, "cove.db"))
	if err != nil {
		logging.Fatal("open database", err, "dir", dataDir)
	}
	defer db.Close()

	n, err := node.New(db, blobsDir)
	if err != nil {
		logging.Fatal("create node", err)
	}
	n.SetAutoIntroduce(os.Getenv("COVE_AUTO_INTRODUCE") != "0")

	uiKey, err := db.MetaGetOrSet("ui_key", ids.RandomHex(24))
	if err != nil {
		logging.Fatal("load ui key", err)
	}
	n.SetUIKey(uiKey)
	useTLS := os.Getenv("COVE_UI_TLS") != "0" // HTTPS unless COVE_UI_TLS=0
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
	if err := n.StartP2P(peerAddr); err != nil {
		logging.Fatal("peer listener", err, "addr", peerAddr)
	}
	n.Start()

	log.Printf("cove node: UI on %s, peers on udp %s (data: %s)", addr, peerAddr, dataDir)
	log.Printf("  fingerprint: %s", n.Fingerprint())
	if addrs := n.SelfAddrs(); len(addrs) > 0 {
		log.Printf("  reachable at: %s", strings.Join(addrs, ", "))
	} else {
		log.Printf("  WARNING: no global IPv6 address found — friends cannot reach you (IPv6 is required)")
	}
	log.Printf("  UI key:   %s", uiKey)
	uiURL := uiBaseURL(listener.Addr().(*net.TCPAddr), useTLS) + "/?key=" + uiKey
	log.Printf("  open:     %s", uiURL)
	slog.Info("node started", "addr", addr, "peer_addr", peerAddr, "data_dir", dataDir, "log_level", logCfg.Level.String(),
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
		n.Shutdown()
		closeLog()
		os.Exit(0)
	}()
	var served net.Listener = listener
	if useTLS {
		dns, ips := uicert.Names(listener.Addr().(*net.TCPAddr).IP)
		cert, err := uicert.Load(dataDir, dns, ips)
		if err != nil {
			logging.Fatal("ui certificate", err)
		}
		served = tls.NewListener(listener, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		log.Printf("  UI is HTTPS with a self-signed certificate: accept the browser warning once per device")
	}
	// the listener already accepts connections; the browser's first request
	// waits in the backlog until http.Serve below picks it up
	if shouldOpenBrowser(runtime.GOOS, os.Getenv) {
		if err := openBrowser(runtime.GOOS, uiURL); err != nil {
			log.Printf("  could not open your browser (%v): open the URL above yourself", err)
		}
	}
	if err := http.Serve(served, n.Mux(dist)); err != nil {
		logging.Fatal("http server stopped", err)
	}
}

// defaultDataDir picks where identity, UI key, friends and messages live.
// A ./data folder with a database in the launch directory keeps being used
// (existing installs and launch.sh); otherwise a fixed per-user folder, so
// starting cove from a different directory never creates a fresh identity.
func defaultDataDir() string {
	cfg, err := os.UserConfigDir()
	if err != nil {
		cfg = ""
	}
	return pickDataDir(".", cfg)
}

func pickDataDir(cwd, userConfigDir string) string {
	legacy := filepath.Join(cwd, "data")
	if _, err := os.Stat(filepath.Join(legacy, "cove.db")); err == nil || userConfigDir == "" {
		return legacy
	}
	return filepath.Join(userConfigDir, "cove")
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func uiBaseURL(listener *net.TCPAddr, useTLS bool) string {
	host := listener.IP.String()
	if listener.IP.IsUnspecified() {
		host = "127.0.0.1"
	}
	scheme := "http://"
	if useTLS {
		scheme = "https://"
	}
	return scheme + net.JoinHostPort(host, strconv.Itoa(listener.Port))
}
