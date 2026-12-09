package main

import (
	"embed"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	node.peers.start()

	log.Printf("cove node listening on %s (data: %s)", addr, dataDir)
	log.Printf("  announce: %s", announce)
	log.Printf("  UI key:   %s", uiKey)
	log.Printf("  open:     http://%s/?key=%s", uiHost(addr), uiKey)
	log.Fatal(http.ListenAndServe(addr, node.mux()))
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

func uiHost(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	return addr
}

func (n *Node) mux() *http.ServeMux {
	mux := http.NewServeMux()

	// keyless: tailnet-only endpoints
	mux.HandleFunc("GET /peer", n.peers.servePeer)
	mux.HandleFunc("GET /blobs/", n.serveBlob)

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
	mux.Handle("/", n.serveUI(http.FileServer(http.FS(dist))))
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

// serveUI gates the app shell: with a valid ?key= it serves the SPA (the
// frontend stores the key and strips it from the URL); without, it shows a
// short page pointing at the terminal log.
func (n *Node) serveUI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			next.ServeHTTP(w, r) // assets are inert without the key-gated API
			return
		}
		key := r.URL.Query().Get("key")
		if key != n.uiKey {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(noKeyPage))
			return
		}
		next.ServeHTTP(w, r)
	})
}

const noKeyPage = `<!doctype html>
<html><head><meta charset="utf-8"><title>cove</title>
<style>
	body{background:#17181a;color:#e8e8e6;font:14px/1.6 system-ui,sans-serif;
	    display:grid;place-items:center;height:100vh;margin:0}
	main{max-width:34rem;padding:2rem;border:1px solid #2a2c30;border-radius:12px;background:#1e2023}
	code{background:#141517;padding:2px 6px;border-radius:4px}
	h1{font-size:18px;margin:0 0 8px}
</style></head>
<body><main>
<h1>cove node is running</h1>
<p>Open the UI with the key printed in the server's terminal:</p>
<p><code>http://127.0.0.1:8080/?key=…</code></p>
</main></body></html>`

func (n *Node) wsHub(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key != n.uiKey {
		httpError(w, http.StatusUnauthorized, "invalid or missing UI key")
		return
	}
	n.ws(w, r)
}
