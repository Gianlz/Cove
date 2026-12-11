package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed all:web/dist
var distFS embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 {
		var err error
		switch os.Args[1] {
		case "release-broker":
			err = runBroker(ctx)
		case "rollback":
			err = rollbackExecutable()
		case "update-helper":
			if len(os.Args) != 4 {
				log.Fatal("invalid update helper arguments")
			}
			err = installer(os.Args[2], os.Args[3])
		default:
			log.Fatal("usage: cove [release-broker | rollback]")
		}
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	addr := getEnv("COVE_ADDR", ":8080")
	dataDir := getEnv("COVE_DATA", "./data")
	blobsDir := filepath.Join(dataDir, "blobs")
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		log.Fatal(err)
	}

	db, err := openDB(filepath.Join(dataDir, "cove.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	announce := os.Getenv("COVE_ANNOUNCE")
	if announce == "" {
		announce = defaultAnnounce(addr)
	}
	node := newNode(db, blobsDir, announce)

	uiKey, err := db.metaGetOrSet("ui_key", randomHex(24))
	if err != nil {
		log.Fatal(err)
	}
	node.uiKey = uiKey
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	node.peers.start()
	if node.identity().ID != "" {
		go func() {
			if _, err := node.scanTailnet(); err != nil {
				log.Printf("discover: %v", err)
			}
		}()
	}

	log.Printf("cove node listening on %s (data: %s)", addr, dataDir)
	log.Printf("  announce: %s", announce)
	log.Printf("  UI key:   %s", uiKey)
	log.Printf("  open:     %s/?key=%s", uiBaseURL(listener.Addr().(*net.TCPAddr)), uiKey)
	node.updater = newUpdater(ctx, node.hub, dataDir)
	defer node.updater.cleanup()
	server := &http.Server{Handler: node.mux()}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	var approval *os.File
	select {
	case <-ctx.Done():
	case approval = <-node.updater.install:
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server stopped: %v", err)
			os.Exit(1)
		}
	}
	stop()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = server.Shutdown(shutdown)
	node.hub.close()
	node.peers.close()
	if approval != nil {
		if err == nil {
			err = db.Close()
		}
		if err == nil {
			_, err = approval.WriteString("1")
		}
		if err != nil {
			log.Printf("update cancelled during shutdown: %v", err)
			approval.Close()
		}
		// Keep the approval pipe open until process exit.
		defer runtime.KeepAlive(approval)
	}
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
	if dns, err := tailscaleSelfDNS(); err == nil && dns != "" {
		return dns + ":" + port
	}
	return "127.0.0.1:" + port
}

func uiBaseURL(listener *net.TCPAddr) string {
	if secure := tailscaleServeURL(listener); secure != "" {
		return secure
	}
	host := listener.IP.String()
	if listener.IP.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(listener.Port))
}

func (n *Node) mux() *http.ServeMux {
	mux := http.NewServeMux()

	// keyless: tailnet-only endpoints
	mux.HandleFunc("GET /peer", n.peers.servePeer)
	mux.HandleFunc("GET /blobs/", n.serveBlob)
	mux.HandleFunc("GET /attachments/{message}/{blob}", n.servePeerAttachment)

	// key-gated API + UI socket
	mux.HandleFunc("GET /api/version", n.requireKey(versionAPI))
	if n.updater != nil {
		for pattern, handler := range map[string]http.HandlerFunc{
			"GET /api/update":           n.updater.snapshot,
			"POST /api/update/download": n.updater.download,
			"POST /api/update/install":  n.updater.installUpdate,
		} {
			mux.HandleFunc(pattern, n.requireKey(func(w http.ResponseWriter, r *http.Request) {
				if !secureUpdateTransport(r) {
					httpError(w, http.StatusForbidden, "Updates require HTTPS or local loopback access")
					return
				}
				if r.Method != http.MethodGet && r.Header.Get("X-Cove-Key") == "" {
					httpError(w, http.StatusForbidden, "An update request requires the UI key header")
					return
				}
				handler(w, r)
			}))
		}
	}
	mux.HandleFunc("GET /api/me", n.requireKey(n.me))
	mux.HandleFunc("POST /api/identity", n.requireKey(n.setIdentity))
	mux.HandleFunc("GET /api/friends", n.requireKey(n.listFriends))
	mux.HandleFunc("POST /api/friends", n.requireKey(n.addFriendByAddr))
	mux.HandleFunc("DELETE /api/friends/{id}", n.requireKey(n.removeFriend))
	mux.HandleFunc("POST /api/discover", n.requireKey(n.discover))
	mux.HandleFunc("GET /api/channels", n.requireKey(n.listChannels))
	mux.HandleFunc("POST /api/channels", n.requireKey(n.createChannel))
	mux.HandleFunc("GET /api/channels/{id}/messages", n.requireKey(n.history))
	mux.HandleFunc("POST /api/dm", n.requireKey(n.startDM))
	mux.HandleFunc("POST /api/upload", n.requireKey(n.upload))
	mux.HandleFunc("/ws", n.wsHub)

	dist, err := fs.Sub(distFS, "web/dist")
	if err != nil {
		log.Fatal(err)
	}
	// The SPA shell is public (inert without the key-gated API/WS); the app
	// itself stores the key and shows a key prompt when it has none.
	files := http.FileServer(http.FS(dist))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
	return mux
}

// requireKey gates API and WS: the local UI key, via header or ?key= query.
func (n *Node) requireKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Cove-Key")
		if key == "" {
			key = r.URL.Query().Get("key")
		}
		if key != n.uiKey {
			httpError(w, http.StatusUnauthorized, "invalid or missing UI key")
			return
		}
		next(w, r)
	}
}

func (n *Node) wsHub(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key != n.uiKey {
		httpError(w, http.StatusUnauthorized, "invalid or missing UI key")
		return
	}
	n.ws(w, r)
}
