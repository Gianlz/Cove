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
	node := newNode(db, blobsDir, announce)

	uiKey, err := db.MetaGetOrSet("ui_key", ids.RandomHex(24))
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
	log.Fatal(http.Serve(listener, node.mux()))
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

func (n *Node) mux() *http.ServeMux {
	mux := http.NewServeMux()

	// keyless: tailnet-only endpoints
	mux.HandleFunc("GET /peer", n.peers.servePeer)
	mux.HandleFunc("GET /blobs/", n.serveBlob)
	mux.HandleFunc("GET /attachments/{message}/{blob}", n.servePeerAttachment)

	// key-gated API + UI socket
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
	mux.Handle("/", http.FileServer(http.FS(dist)))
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
