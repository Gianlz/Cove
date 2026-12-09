package main

import (
	"net/http"
	"testing"
	"time"
)

func TestRegisterLoginMe(t *testing.T) {
	app, srv := newTestApp(t)

	// wrong / missing invite
	code, _ := apiCall(t, srv, "POST", "/api/register", "", map[string]any{
		"username": "alice", "password": "password123", "invite": "nope",
	})
	if code != http.StatusForbidden {
		t.Fatalf("wrong invite: want 403, got %d", code)
	}
	code, _ = apiCall(t, srv, "POST", "/api/register", "", map[string]any{
		"username": "alice", "password": "password123",
	})
	if code != http.StatusForbidden {
		t.Fatalf("missing invite: want 403, got %d", code)
	}

	// validation
	code, _ = apiCall(t, srv, "POST", "/api/register", "", map[string]any{
		"username": "a!", "password": "password123", "invite": app.invite,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("bad username: want 400, got %d", code)
	}
	code, _ = apiCall(t, srv, "POST", "/api/register", "", map[string]any{
		"username": "alice", "password": "short", "invite": app.invite,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("short password: want 400, got %d", code)
	}

	// happy path
	token, userID := registerUser(t, app, srv, "alice")
	if token == "" || userID == 0 {
		t.Fatal("register returned no token/user")
	}

	// duplicate username
	code, _ = apiCall(t, srv, "POST", "/api/register", "", map[string]any{
		"username": "alice", "password": "password123", "invite": app.invite,
	})
	if code != http.StatusConflict {
		t.Fatalf("duplicate username: want 409, got %d", code)
	}

	// login
	code, body := apiCall(t, srv, "POST", "/api/login", "", map[string]any{
		"username": "alice", "password": "password123",
	})
	if code != http.StatusOK || body["token"] == nil {
		t.Fatalf("login: %d %v", code, body)
	}
	code, _ = apiCall(t, srv, "POST", "/api/login", "", map[string]any{
		"username": "alice", "password": "wrongpass123",
	})
	if code != http.StatusUnauthorized {
		t.Fatalf("bad password: want 401, got %d", code)
	}

	// me
	code, body = apiCall(t, srv, "GET", "/api/me", token, nil)
	if code != http.StatusOK {
		t.Fatalf("me: %d", code)
	}
	if body["user"].(map[string]any)["username"] != "alice" {
		t.Fatal("me returned wrong user")
	}
	if body["ice_servers"] == nil {
		t.Fatal("me should include ice_servers")
	}
	code, _ = apiCall(t, srv, "GET", "/api/me", "bogus-token", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("me with bad token: want 401, got %d", code)
	}
	code, _ = apiCall(t, srv, "GET", "/api/me", "", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("me without token: want 401, got %d", code)
	}
}

func TestRateLimiter(t *testing.T) {
	l := newRateLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !l.allow("1.2.3.4") {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	if l.allow("1.2.3.4") {
		t.Fatal("4th request should be blocked")
	}
	if !l.allow("5.6.7.8") {
		t.Fatal("other IP should not be blocked")
	}
}
