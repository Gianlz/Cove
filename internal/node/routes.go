package node

import (
	"io/fs"
	"net/http"

	"cove/internal/logging"
	"cove/internal/telemetry"
)

// Mux builds the HTTP handler: peer/blob endpoints, the key-gated API, the
// UI socket, and the SPA served from dist.
func (n *Node) Mux(dist fs.FS) *http.ServeMux {
	mux := http.NewServeMux()
	// every route goes through Instrument: request id, metrics, access log
	handle := func(pattern string, h http.Handler) { mux.Handle(pattern, telemetry.Instrument(pattern, h)) }
	handleFunc := func(pattern string, h http.HandlerFunc) { handle(pattern, h) }

	// keyless but loopback-only (the local browser's <img>/<a> can't send the key);
	// friends never reach these: peers talk QUIC, not HTTP
	handleFunc("GET /blobs/", n.serveBlob)
	handleFunc("GET /attachments/{message}/{blob}", n.servePeerAttachment)

	// key-gated API + UI socket
	handleFunc("GET /api/me", n.requireKey(n.me))
	handleFunc("POST /api/identity", n.requireKey(n.setIdentity))
	handleFunc("GET /api/friends", n.requireKey(n.listFriends))
	handleFunc("GET /api/contact", n.requireKey(n.myContact))
	handleFunc("POST /api/contact/rotate", n.requireKey(n.rotateContact))
	handleFunc("POST /api/friends", n.requireKey(n.addFriendByCode))
	handleFunc("DELETE /api/friends/{id}", n.requireKey(n.removeFriend))
	handleFunc("GET /api/channels", n.requireKey(n.listChannels))
	handleFunc("POST /api/channels", n.requireKey(n.createChannel))
	handleFunc("GET /api/channels/{id}/messages", n.requireKey(n.history))
	handleFunc("POST /api/dm", n.requireKey(n.startDM))
	handleFunc("POST /api/upload", n.requireKey(n.upload))
	handleFunc("/ws", n.wsHub)

	// The SPA shell is public (inert without the key-gated API/WS); the app
	// itself stores the key and shows a key prompt when it has none.
	handle("/", http.FileServer(http.FS(dist)))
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
			authFailed(r, "api")
			httpError(w, http.StatusUnauthorized, "invalid or missing UI key")
			return
		}
		next(w, r)
	}
}

func (n *Node) wsHub(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key != n.uiKey {
		authFailed(r, "ws")
		httpError(w, http.StatusUnauthorized, "invalid or missing UI key")
		return
	}
	n.ws(w, r)
}

// authFailed records a rejected UI-key check (never the key itself).
func authFailed(r *http.Request, endpoint string) {
	telemetry.AuthFailures.WithLabelValues(endpoint).Inc()
	logging.Audit("auth.failed", logging.Denied, "endpoint", endpoint, "route", r.Method+" "+r.URL.Path, "remote", logging.Host(r.RemoteAddr))
}
