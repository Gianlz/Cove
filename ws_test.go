package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"net/http/httptest"
)

func wsURL(baseURL, token string) string {
	return "ws" + strings.TrimPrefix(baseURL, "http") + "/ws?token=" + token
}

func dialWS(t *testing.T, srv *httptest.Server, token string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, token), nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	return c
}

func readEvent(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var v map[string]any
	if err := conn.ReadJSON(&v); err != nil {
		t.Fatalf("ws read: %v", err)
	}
	return v
}

func waitForEvent(t *testing.T, conn *websocket.Conn, typ string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		evt := readEvent(t, conn)
		if evt["type"] == typ {
			return evt
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for event %q (last was %q)", typ, evt["type"])
		}
	}
}

func generalChannelID(t *testing.T, srv *httptest.Server, token string) int64 {
	t.Helper()
	code, body := fetchJSON(t, srv, "GET", "/api/channels", token)
	if code != 200 {
		t.Fatalf("channels: %d", code)
	}
	for _, item := range body.([]any) {
		m := item.(map[string]any)
		if m["name"] == "general" && m["kind"] == "text" {
			return int64(m["id"].(float64))
		}
	}
	t.Fatal("general channel not found")
	return 0
}

func TestWSMessageRelay(t *testing.T) {
	app, srv := newTestApp(t)
	tokA, _ := registerUser(t, app, srv, "alice")
	tokB, _ := registerUser(t, app, srv, "bob")

	connA := dialWS(t, srv, tokA)
	connB := dialWS(t, srv, tokB)
	defer connA.Close()
	defer connB.Close()

	chID := generalChannelID(t, srv, tokA)

	connA.WriteJSON(map[string]any{"type": "message", "channel_id": chID, "body": "hello world"})
	evt := waitForEvent(t, connB, "message")
	msg := evt["message"].(map[string]any)
	if msg["body"] != "hello world" || msg["username"] != "alice" || msg["kind"] != "text" {
		t.Fatalf("unexpected message: %v", msg)
	}

	// empty bodies are silently dropped, not errored
	connA.WriteJSON(map[string]any{"type": "message", "channel_id": chID, "body": "   "})
	connA.WriteJSON(map[string]any{"type": "message", "channel_id": chID, "body": "second"})
	evt = waitForEvent(t, connB, "message")
	if evt["message"].(map[string]any)["body"] != "second" {
		t.Fatalf("empty message should be skipped, got %v", evt["message"])
	}

	// overlong messages are rejected (error goes to the sender)
	connA.WriteJSON(map[string]any{"type": "message", "channel_id": chID, "body": strings.Repeat("x", maxBodyLen+1)})
	evt = waitForEvent(t, connA, "error")
	if !strings.Contains(evt["message"].(string), "too long") {
		t.Fatalf("expected too-long error, got %v", evt)
	}

	// history reflects what was sent
	code, body := fetchJSON(t, srv, "GET", "/api/channels/"+itoa(chID)+"/messages", tokB)
	if code != 200 {
		t.Fatalf("history: %d", code)
	}
	if len(body.([]any)) != 2 {
		t.Fatalf("history should hold 2 messages, got %d", len(body.([]any)))
	}
}

func TestWSBadTokenRejected(t *testing.T) {
	_, srv := newTestApp(t)
	_, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "totally-bogus"), nil)
	if err == nil {
		t.Fatal("ws dial with bad token should fail")
	}
}

func TestWSCallSignaling(t *testing.T) {
	app, srv := newTestApp(t)
	tokA, idA := registerUser(t, app, srv, "alice")
	tokB, idB := registerUser(t, app, srv, "bob")

	connA := dialWS(t, srv, tokA)
	connB := dialWS(t, srv, tokB)
	defer connA.Close()
	defer connB.Close()

	chID := generalChannelID(t, srv, tokA)

	// alice joins: she gets call.start (no peers), bob gets call.state [alice]
	connA.WriteJSON(map[string]any{"type": "call.join", "channel_id": chID})
	evt := waitForEvent(t, connA, "call.start")
	if len(evt["peers"].([]any)) != 0 {
		t.Fatalf("first joiner should have no peers: %v", evt["peers"])
	}
	evt = waitForEvent(t, connB, "call.state")
	ids := toIDs(t, evt["user_ids"])
	if len(ids) != 1 || ids[0] != idA {
		t.Fatalf("bob should see alice in call, got %v", ids)
	}

	// bob joins: bob gets call.start with alice as peer, alice gets peer-joined
	connB.WriteJSON(map[string]any{"type": "call.join", "channel_id": chID})
	evt = waitForEvent(t, connB, "call.start")
	peers := evt["peers"].([]any)
	if len(peers) != 1 || peers[0].(map[string]any)["username"] != "alice" {
		t.Fatalf("bob's peers should be [alice], got %v", peers)
	}
	evt = waitForEvent(t, connA, "call.peer-joined")
	if evt["peer"].(map[string]any)["username"] != "bob" {
		t.Fatalf("alice should see bob join, got %v", evt["peer"])
	}

	// signal relay alice -> bob
	connA.WriteJSON(map[string]any{
		"type": "call.signal", "to": idB,
		"data": map[string]any{"sdp": map[string]any{"type": "offer", "sdp": "fake-sdp"}},
	})
	evt = waitForEvent(t, connB, "call.signal")
	if int64(evt["from"].(float64)) != idA {
		t.Fatalf("signal should come from alice, got %v", evt["from"])
	}

	// bob leaves: alice is told, and alice remains alone in the call
	connB.WriteJSON(map[string]any{"type": "call.leave"})
	evt = waitForEvent(t, connA, "call.peer-left")
	if int64(evt["user_id"].(float64)) != idB {
		t.Fatalf("peer-left should name bob, got %v", evt["user_id"])
	}
	evt = waitForEvent(t, connA, "call.state")
	if ids := toIDs(t, evt["user_ids"]); len(ids) != 1 || ids[0] != idA {
		t.Fatalf("alice should remain in the call, got %v", ids)
	}

	// alice leaves too: the call state empties
	connA.WriteJSON(map[string]any{"type": "call.leave"})
	evt = waitForEvent(t, connA, "call.state")
	if len(toIDs(t, evt["user_ids"])) != 0 {
		t.Fatalf("call state should be empty, got %v", evt["user_ids"])
	}

	// signals outside of a shared call are not relayed
	connA.WriteJSON(map[string]any{"type": "call.signal", "to": idB, "data": map[string]any{"x": 1}})
	connB.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	var v map[string]any
	if err := connB.ReadJSON(&v); err == nil && v["type"] == "call.signal" {
		t.Fatal("signal relayed outside of a shared call")
	}
}

func TestWSFileCrocIntegration(t *testing.T) {
	if _, err := exec.LookPath("croc"); err != nil {
		t.Skip("croc not installed")
	}
	app, srv := newTestApp(t)
	tokA, _ := registerUser(t, app, srv, "alice")
	tokB, _ := registerUser(t, app, srv, "bob")

	connA := dialWS(t, srv, tokA)
	connB := dialWS(t, srv, tokB)
	defer connA.Close()
	defer connB.Close()

	chID := generalChannelID(t, srv, tokA)
	payload := []byte("cove ws integration file content")
	up := uploadFile(t, srv, tokA, "report.txt", payload)

	connA.WriteJSON(map[string]any{
		"type": "message", "channel_id": chID, "body": "here you go", "upload_id": up["id"],
	})

	// both sides see a file message with a croc code
	evtA := waitForEvent(t, connA, "message")
	msg := evtA["message"].(map[string]any)
	if msg["kind"] != "file" {
		t.Fatalf("kind = %v, want file", msg["kind"])
	}
	tr := msg["transfer"].(map[string]any)
	code := tr["code"].(string)
	if tr["status"] != "pending" || code == "" {
		t.Fatalf("transfer should start pending with a code: %v", tr)
	}
	evtB := waitForEvent(t, connB, "message")
	if evtB["message"].(map[string]any)["kind"] != "file" {
		t.Fatal("bob should also receive the file message")
	}

	// bob receives the file with croc, exactly as a friend would
	out := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	recv := exec.CommandContext(ctx, "croc", "--yes", "--out", out)
	recv.Env = append(os.Environ(), "CROC_SECRET="+code)
	recv.Stdin = nil
	recv.Stdout = os.Stderr
	recv.Stderr = os.Stderr
	if err := recv.Start(); err != nil {
		t.Fatalf("receiver start: %v", err)
	}

	evt := waitForEvent(t, connA, "transfer")
	if evt["status"] != "received" {
		t.Fatalf("transfer status = %v, want received", evt["status"])
	}
	if err := recv.Wait(); err != nil {
		t.Fatalf("receiver exit: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(out, "report.txt"))
	if err != nil {
		t.Fatalf("received file missing: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("payload mismatch: %q", got)
	}
}

func itoa(i int64) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

func toIDs(t *testing.T, v any) []int64 {
	t.Helper()
	arr, ok := v.([]any)
	if !ok {
		t.Fatalf("user_ids is not an array: %T", v)
	}
	out := make([]int64, 0, len(arr))
	for _, x := range arr {
		out = append(out, int64(x.(float64)))
	}
	return out
}
