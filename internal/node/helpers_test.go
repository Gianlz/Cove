package node

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"cove/internal/store"

	"github.com/gorilla/websocket"
)

type testNode struct {
	*Node
	srv  *httptest.Server
	addr string // host:port peers dial
}

func newTestNode(t *testing.T, name string) *testNode {
	t.Helper()
	dir := t.TempDir()
	blobsDir := filepath.Join(dir, "blobs")
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	node := New(db, blobsDir, "placeholder")
	node.uiKey = "key-" + name
	if err := node.setIdentityName(name); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(node.Mux(fstest.MapFS{}))
	t.Cleanup(srv.Close)
	node.announce = strings.TrimPrefix(srv.URL, "http://")

	node.peers.dialBase = 20 * time.Millisecond
	node.peers.start()
	t.Cleanup(node.peers.close)

	return &testNode{Node: node, srv: srv, addr: node.announce}
}

// linkNodes connects two test nodes the way production does: both know each
// other, only the lower-id side dials.
func linkNodes(t *testing.T, a, b *testNode) {
	t.Helper()
	a.db.AddFriend(store.Friend{ID: b.userID, Name: b.userName, Addr: b.addr})
	b.db.AddFriend(store.Friend{ID: a.userID, Name: a.userName, Addr: a.addr})
	if a.userID < b.userID {
		a.peers.spawnDialLoop(b.userID)
	} else {
		b.peers.spawnDialLoop(a.userID)
	}
	waitConnected(t, a, b)
	waitConnected(t, b, a)
}

func waitConnected(t *testing.T, from, to *testNode) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		from.peers.mu.Lock()
		c := from.peers.conns[to.userID]
		from.peers.mu.Unlock()
		if c != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("node %s never connected to %s", from.userName, to.userName)
}

func uiConnect(t *testing.T, tn *testNode) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial("ws://"+tn.addr+"/ws?key="+tn.uiKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// uiWait reads UI events until one of type `typ` arrives.
func uiWait(t *testing.T, c *websocket.Conn, typ string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c.SetReadDeadline(deadline)
		var msg map[string]any
		if err := c.ReadJSON(&msg); err != nil {
			t.Fatalf("waiting for %q: %v", typ, err)
		}
		if msg["type"] == typ {
			return msg
		}
	}
	t.Fatalf("timed out waiting for %q", typ)
	return nil
}

// uiNoEvent asserts no event of type `typ` arrives within `d`.
func uiNoEvent(t *testing.T, c *websocket.Conn, typ string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		c.SetReadDeadline(deadline)
		var msg map[string]any
		if err := c.ReadJSON(&msg); err != nil {
			return // closed = nothing coming
		}
		if msg["type"] == typ {
			t.Fatalf("unexpected %q event: %v", typ, msg)
		}
	}
}

// apiObj calls apiDo for endpoints that answer with a JSON object.
func apiObj(t *testing.T, tn *testNode, method, path string, body any) (int, map[string]any) {
	t.Helper()
	code, out := apiDo(t, tn, method, path, body)
	m, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("%s %s: expected JSON object, got %T", method, path, out)
	}
	return code, m
}

// apiDo calls the node's REST API with the UI key attached. The response is
// decoded into any (map or list, depending on endpoint).
func apiDo(t *testing.T, tn *testNode, method, path string, body any) (int, any) {
	t.Helper()
	var payload io.Reader
	headers := map[string]string{"X-Cove-Key": tn.uiKey}
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		payload = bytes.NewReader(b)
		headers["Content-Type"] = "application/json"
	}
	req, err := http.NewRequest(method, "http://"+tn.addr+path, payload)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	var out any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}
