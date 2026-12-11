package release

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Publication struct {
	Tag       string `json:"tag"`
	ReleaseID int64  `json:"release_id"`
}

type published struct {
	Publication
	Signed []byte `json:"signed"`
}

type Broker struct {
	seen                                map[string]time.Time
	repo, statePath, token, githubToken string
	secret                              []byte
	key                                 ed25519.PublicKey
	latest                              map[string]published
	clients                             map[chan Event]struct{}
	mu                                  sync.Mutex
	publishMu                           sync.Mutex
	client                              *http.Client
	apiOrigin                           string
}

func NewBroker(repo, statePath, token, githubToken string, secret []byte, key ed25519.PublicKey) (*Broker, error) {
	if !ValidRepo(repo) || statePath == "" || len(token) < 32 || len(secret) < 32 || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("invalid broker configuration")
	}
	b := &Broker{repo: repo, statePath: statePath, token: token, githubToken: githubToken, secret: secret, key: key,
		seen: map[string]time.Time{}, latest: map[string]published{}, clients: map[chan Event]struct{}{}, client: GitHubClient(), apiOrigin: "https://api.github.com"}
	data, err := os.ReadFile(statePath)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &b.latest); err != nil || b.latest == nil {
		return nil, errors.New("invalid persisted release state")
	}
	for channel, p := range b.latest {
		m, err := Verify(p.Signed, key, repo)
		if err != nil || m.Tag != p.Tag || m.Channel != channel || p.ReleaseID <= 0 {
			return nil, errors.New("invalid persisted release")
		}
	}
	return b, nil
}

func (b *Broker) Handler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /publish", b.publish)
	mux.HandleFunc("GET /latest/{channel}", b.authorized(b.state))
	mux.HandleFunc("GET /events", b.authorized(func(w http.ResponseWriter, r *http.Request) { b.events(ctx, w, r) }))
	return mux
}

func (b *Broker) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+b.token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func WebhookMAC(secret []byte, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func (b *Broker) publish(w http.ResponseWriter, r *http.Request) {
	body, err := ReadLimited(r.Body, 4096)
	stamp := r.Header.Get("X-Cove-Timestamp")
	unix, stampErr := strconv.ParseInt(stamp, 10, 64)
	deliveryTime := time.Unix(unix, 0)
	age := time.Since(deliveryTime)
	signature := r.Header.Get("X-Cove-Signature")
	if err != nil || stampErr != nil || age > 5*time.Minute || age < -5*time.Minute ||
		!hmac.Equal([]byte(signature), []byte(WebhookMAC(b.secret, stamp, body))) {
		http.Error(w, "invalid webhook authentication", http.StatusUnauthorized)
		return
	}
	var p Publication
	if json.Unmarshal(body, &p) != nil || Channel(p.Tag) == "" || p.ReleaseID <= 0 {
		http.Error(w, "invalid publication", http.StatusBadRequest)
		return
	}

	b.publishMu.Lock()
	defer b.publishMu.Unlock()
	channel := Channel(p.Tag)
	b.mu.Lock()
	previous := b.latest[channel]
	b.mu.Unlock()
	if previous.Publication == p {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if previous.Tag != "" && !Newer(p.Tag[1:], previous.Tag[1:]) {
		http.Error(w, "release already superseded", http.StatusConflict)
		return
	}
	now := time.Now()
	for previousSignature, expires := range b.seen {
		if now.After(expires) {
			delete(b.seen, previousSignature)
		}
	}
	if _, replay := b.seen[signature]; replay {
		http.Error(w, "webhook delivery already attempted", http.StatusConflict)
		return
	}
	b.seen[signature] = deliveryTime.Add(5 * time.Minute)
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	signed, err := b.authoritative(ctx, p)
	if err != nil {
		slog.Warn("release validation failed", "tag", p.Tag, "error", err)
		http.Error(w, "release validation unavailable", http.StatusBadGateway)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	next := make(map[string]published, len(b.latest)+1)
	for key, value := range b.latest {
		next[key] = value
	}
	next[channel] = published{p, signed}
	data, err := json.Marshal(next)
	if err == nil {
		err = saveState(b.statePath, data)
	}
	if err != nil {
		slog.Error("persist release state", "error", err)
		http.Error(w, "could not persist release", http.StatusServiceUnavailable)
		return
	}
	b.latest = next
	event := Event{"update.available", p.Tag[1:], channel, p.ReleaseID}
	for queue := range b.clients {
		select {
		case queue <- event:
		default:
			// The queued event also causes a fresh state read.
		}
	}
	slog.Info("published release notification", "tag", p.Tag, "release_id", p.ReleaseID)
	w.WriteHeader(http.StatusNoContent)
}

func saveState(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".release-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	if runtime.GOOS != "linux" {
		return nil
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (b *Broker) get(ctx context.Context, url string, api bool, limit int64) ([]byte, error) {
	token := ""
	if api {
		token = b.githubToken
	}
	return getGitHub(ctx, b.client, url, token, limit)
}

func getGitHub(ctx context.Context, client *http.Client, url, token string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if req.URL.Host == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned %d (retry-after %q, rate-limit reset %q)", response.StatusCode,
			response.Header.Get("Retry-After"), response.Header.Get("X-RateLimit-Reset"))
	}
	return ReadLimited(response.Body, limit)
}

func (b *Broker) authoritative(ctx context.Context, p Publication) ([]byte, error) {
	base := b.apiOrigin + "/repos/" + b.repo
	data, err := b.get(ctx, base+"/releases/tags/"+p.Tag, true, 1<<20)
	if err != nil {
		return nil, err
	}
	var gh struct {
		ID                int64
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct {
			Name  string
			Size  int64
			URL   string `json:"browser_download_url"`
			State string
		}
	}
	if json.Unmarshal(data, &gh) != nil || gh.ID != p.ReleaseID || gh.Tag != p.Tag || gh.Draft ||
		gh.Prerelease != (Channel(p.Tag) == "prerelease") {
		return nil, errors.New("GitHub release does not match publication")
	}
	assetMatches := func(name string, size int64) bool {
		for _, a := range gh.Assets {
			if a.Name == name && a.Size == size && a.State == "uploaded" && a.URL == AssetURL(b.repo, p.Tag, name) {
				return true
			}
		}
		return false
	}
	signed, err := b.get(ctx, AssetURL(b.repo, p.Tag, SignedFile), false, MaxMetadata)
	if err != nil {
		return nil, err
	}
	m, err := Verify(signed, b.key, b.repo)
	if err != nil || m.Tag != p.Tag || !assetMatches(SignedFile, int64(len(signed))) {
		return nil, errors.New("signed manifest does not match GitHub release")
	}
	for _, a := range m.Artifacts {
		if !assetMatches(a.Filename, a.Size) {
			return nil, fmt.Errorf("GitHub artifact mismatch: %s", a.Filename)
		}
	}
	data, err = b.get(ctx, base+"/commits/"+p.Tag, true, 2<<20)
	if err != nil {
		return nil, err
	}
	var commit struct{ SHA string }
	if json.Unmarshal(data, &commit) != nil || commit.SHA != m.Commit {
		return nil, errors.New("signed commit does not match Git tag")
	}
	return signed, nil
}

func (b *Broker) state(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	p, ok := b.latest[r.PathValue("channel")]
	b.mu.Unlock()
	w.Header().Set("Cache-Control", "private, no-cache")
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(p.Signed))
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(p.Signed)
}

func (b *Broker) events(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	queue := make(chan Event, 1)
	b.mu.Lock()
	b.clients[queue] = struct{}{}
	queue <- Event{Type: "update.sync"}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.clients, queue)
		b.mu.Unlock()
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.SetReadLimit(1024)
		conn.SetReadDeadline(time.Now().Add(time.Minute))
		conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(time.Minute)) })
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		case event := <-queue:
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(event); err != nil {
				return
			}
		}
	}
}
