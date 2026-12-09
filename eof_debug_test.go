package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestEOFDbug(t *testing.T) {
	app, srv := newTestApp(t)
	tokA, _ := registerUser(t, app, srv, "alice")
	tokB, _ := registerUser(t, app, srv, "bob")

	connA, _, _ := websocket.DefaultDialer.Dial(wsURL(srv.URL, tokA), nil)
	connB, _, _ := websocket.DefaultDialer.Dial(wsURL(srv.URL, tokB), nil)
	defer connA.Close()
	defer connB.Close()

	code, body := fetchJSON(t, srv, "GET", "/api/channels", tokA)
	t.Logf("channels: %d %v", code, body)
	chID := int64(1)

	connA.WriteJSON(map[string]any{"type": "message", "channel_id": chID, "body": "hi"})
	time.Sleep(200 * time.Millisecond)

	// plain fresh client
	res, err := (&http.Client{}).Get(srv.URL + "/api/channels/1/messages")
	t.Logf("fresh client: res=%v err=%v", res, err)
	if err == nil {
		var msgs []any
		json.NewDecoder(res.Body).Decode(&msgs)
		t.Logf("messages: %d", len(msgs))
		res.Body.Close()
	}

	// default client (pool reuse)
	res2, err2 := http.DefaultClient.Get(srv.URL + "/api/channels/1/messages")
	t.Logf("default client: res=%v err=%v", res2, err2)
	if err2 == nil {
		res2.Body.Close()
	}

	// what does the URL look like after itoa?
	t.Logf("itoa(1) = %q", itoa(chID))
	url := srv.URL + "/api/channels/" + itoa(chID) + "/messages"
	t.Logf("full url: %s (has ws prefix issues: %v)", url, strings.Contains(url, "ws"))
}
