package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

//go:embed all:web/dist
var distFS embed.FS

type ctxKey int

const ctxUser ctxKey = 0

type App struct {
	db         *DB
	hub        *Hub
	croc       *CrocManager
	uploadsDir string
	limiter    *simpleRateLimiter
	invite     string
}

func withUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxUser, u)
}

func userIDOf(r *http.Request) int64 {
	return r.Context().Value(ctxUser).(*User).ID
}

func userOf(r *http.Request) *User {
	return r.Context().Value(ctxUser).(*User)
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	addr := getEnv("COVE_ADDR", ":8080")
	dataDir := getEnv("COVE_DATA", "./data")
	crocBin := getEnv("COVE_CROC_BIN", "croc")
	uploadsDir := filepath.Join(dataDir, "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		log.Fatal(err)
	}

	db, err := openDB(filepath.Join(dataDir, "cove.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	for _, name := range []string{"general", "random", "gaming"} {
		if err := db.seedChannel(name); err != nil {
			log.Fatal(err)
		}
	}
	// transfers left pending by a previous run can never complete
	if err := db.expirePendingTransfers(); err != nil {
		log.Fatal(err)
	}

	invite := os.Getenv("COVE_INVITE")
	if invite == "" {
		invite, err = db.metaGetOrSet("invite", randomHex(6))
	} else {
		invite, err = db.metaSet("invite", invite)
	}
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("invite code: %s", invite)

	app := &App{db: db, uploadsDir: uploadsDir, limiter: newRateLimiter(10, time.Minute), invite: invite}
	app.hub = newHub(db)
	app.croc = newCrocManager(crocBin, uploadsDir, app.hub.broadcastTransfer)
	app.hub.croc = app.croc
	if !app.croc.available() {
		log.Printf("warning: croc binary %q not found — file transfers will be marked failed", crocBin)
	}

	mux := newMux(app)

	log.Printf("cove listening on %s (data: %s)", addr, dataDir)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func newMux(app *App) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/register", app.register)
	mux.HandleFunc("POST /api/login", app.login)
	mux.HandleFunc("GET /api/me", app.requireAuth(app.me))
	mux.HandleFunc("GET /api/users", app.requireAuth(app.listUsers))
	mux.HandleFunc("GET /api/channels", app.requireAuth(app.listChannels))
	mux.HandleFunc("POST /api/channels", app.requireAuth(app.createChannel))
	mux.HandleFunc("GET /api/channels/{id}/messages", app.requireAuth(app.history))
	mux.HandleFunc("POST /api/dm", app.requireAuth(app.startDM))
	mux.HandleFunc("POST /api/upload", app.requireAuth(app.upload))
	mux.HandleFunc("GET /uploads/", app.serveUpload)
	mux.HandleFunc("/ws", app.ws)

	dist, err := fs.Sub(distFS, "web/dist")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/", http.FileServer(http.FS(dist)))
	return mux
}
