package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	sessionTTL     = 30 * 24 * time.Hour
	minPasswordLen = 8
	maxBodyLen     = 2000
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_]{2,20}$`)

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func hashPassword(pass string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		log.Fatal(err)
	}
	// argon2id, OWASP-recommended parameters
	key := argon2.IDKey([]byte(pass), salt, 1, 64*1024, 4, 32)
	return "argon2id$" + hex.EncodeToString(salt) + "$" + hex.EncodeToString(key)
}

func checkPassword(hashed, pass string) bool {
	parts := strings.Split(hashed, "$")
	if len(parts) != 3 {
		return false
	}
	salt, err1 := hex.DecodeString(parts[1])
	want, err2 := hex.DecodeString(parts[2])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(pass), salt, 1, 64*1024, 4, 32)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// passHashFor fetches the stored hash; kept separate so register/login share logic.
func (a *App) passHashFor(username string) (string, error) {
	var h string
	err := a.db.QueryRow(`SELECT pass_hash FROM users WHERE username=?`, username).Scan(&h)
	return h, err
}

type creds struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Invite   string `json:"invite"`
}

func (a *App) register(w http.ResponseWriter, r *http.Request) {
	if !a.limiter.allow(clientIP(r)) {
		httpError(w, http.StatusTooManyRequests, "too many attempts, slow down")
		return
	}
	var c creds
	if err := jsonDecode(r, &c); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	c.Username = strings.TrimSpace(c.Username)
	if !usernameRe.MatchString(c.Username) {
		httpError(w, http.StatusBadRequest, "username must be 2-20 chars: letters, numbers, underscore")
		return
	}
	if len(c.Password) < minPasswordLen {
		httpError(w, http.StatusBadRequest, "password must be at least 8 characters")
		return
	}
	if a.invite == "" || subtle.ConstantTimeCompare([]byte(c.Invite), []byte(a.invite)) != 1 {
		httpError(w, http.StatusForbidden, "wrong invite code")
		return
	}
	if existing, _ := a.db.userByName(c.Username); existing != nil {
		httpError(w, http.StatusConflict, "username taken")
		return
	}
	u, err := a.db.createUser(c.Username, hashPassword(c.Password))
	if err != nil {
		log.Printf("create user: %v", err)
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	a.issueSession(w, u)
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if !a.limiter.allow(clientIP(r)) {
		httpError(w, http.StatusTooManyRequests, "too many attempts, slow down")
		return
	}
	var c creds
	if err := jsonDecode(r, &c); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	u, err := a.db.userByName(strings.TrimSpace(c.Username))
	if err != nil {
		log.Printf("login lookup: %v", err)
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	if u == nil {
		httpError(w, http.StatusUnauthorized, "bad username or password")
		return
	}
	hash, err := a.passHashFor(u.Username)
	if err != nil || !checkPassword(hash, c.Password) {
		httpError(w, http.StatusUnauthorized, "bad username or password")
		return
	}
	a.issueSession(w, *u)
}

func (a *App) issueSession(w http.ResponseWriter, u User) {
	token := randomHex(32)
	if err := a.db.createSession(token, u.ID, sessionTTL); err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func (a *App) me(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(ctxUser).(*User)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": u,
		"ice_servers": []map[string]any{
			{"urls": []string{"stun:stun.l.google.com:19302"}},
		},
	})
}

func (a *App) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == r.Header.Get("Authorization") {
			httpError(w, http.StatusUnauthorized, "missing token")
			return
		}
		u, err := a.db.sessionUser(token)
		if err != nil {
			log.Printf("session: %v", err)
			httpError(w, http.StatusInternalServerError, "server error")
			return
		}
		if u == nil {
			httpError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		next(w, r.WithContext(withUser(r.Context(), u)))
	}
}

// clientIP returns the direct peer address; cove is meant to run behind
// cloudflared, where the tunnel terminates TLS and forwards the real IP in
// CF-Connecting-IP.
func clientIP(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// simpleRateLimiter is a tiny per-IP token bucket for auth endpoints.
type simpleRateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	limit  int
	window time.Duration
}

func newRateLimiter(limit int, window time.Duration) *simpleRateLimiter {
	return &simpleRateLimiter{hits: map[string][]time.Time{}, limit: limit, window: window}
}

func (l *simpleRateLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.window)
	kept := l.hits[ip][:0]
	for _, t := range l.hits[ip] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.hits[ip] = kept
		return false
	}
	l.hits[ip] = append(kept, now)
	return true
}

func jsonDecode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
