package main

import (
	"net/http"
	"testing"
)

// Every /api route that touches user data must reject unauthenticated
// requests — a missing requireAuth wrapper panics (nil context user) and
// leaks data. This guards the wiring in newMux.
func TestAuthRoutesRejectAnonymous(t *testing.T) {
	app, srv := newTestApp(t)
	token, _ := registerUser(t, app, srv, "alice")

	cases := []struct{ method, path string }{
		{"GET", "/api/me"},
		{"GET", "/api/users"},
		{"GET", "/api/channels"},
		{"POST", "/api/channels"},
		{"GET", "/api/channels/1/messages"},
		{"POST", "/api/dm"},
		{"POST", "/api/upload"},
	}
	for _, c := range cases {
		code, _ := apiCall(t, srv, c.method, c.path, "", nil)
		if code != http.StatusUnauthorized {
			t.Errorf("%s %s without token: want 401, got %d", c.method, c.path, code)
		}
		code, _ = apiCall(t, srv, c.method, c.path, "bogus-token", nil)
		if code != http.StatusUnauthorized {
			t.Errorf("%s %s with bogus token: want 401, got %d", c.method, c.path, code)
		}
	}

	// sanity: with a real token the history route works
	code, _ := apiCall(t, srv, "GET", "/api/channels/1/messages", token, nil)
	if code != http.StatusOK {
		t.Errorf("history with valid token: want 200, got %d", code)
	}
}
