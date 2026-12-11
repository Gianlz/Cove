package node

import (
	"io/fs"
	"net/http"
)

// Mux builds the HTTP handler: peer/blob endpoints, the key-gated API, the
// UI socket, and the SPA served from dist.
func (n *Node) Mux(dist fs.FS) *http.ServeMux {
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
