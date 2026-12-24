package node

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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
	addr string // host:port of the HTTP/UI listener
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

	node, err := New(db, blobsDir)
	if err != nil {
		t.Fatal(err)
	}
	node.uiKey = "key-" + name
	node.allowLocal = true
	node.callGrace = 1200 * time.Millisecond
	if err := node.setIdentityName(name); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(node.Mux(fstest.MapFS{}))
	t.Cleanup(srv.Close)

	node.peers.dialBase = 20 * time.Millisecond
	node.peers.punchEvery = 50 * time.Millisecond
	if err := node.StartP2P("127.0.0.1:0"); err != nil {
		t.Fatalf("p2p listen: %v", err)
	}
	p2pAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(node.P2PPort()))
	node.addrsFn = func() []string { return []string{p2pAddr} }
	node.peers.start()
	t.Cleanup(node.peers.close)

	return &testNode{Node: node, srv: srv, addr: strings.TrimPrefix(srv.URL, "http://")}
}

// introduce makes a trust a's contact card, like pasting their code.
func (tn *testNode) introduce(t *testing.T, other *testNode) {
	t.Helper()
	if _, err := tn.addContact(other.card(), true); err != nil {
		t.Fatal(err)
	}
}

// linkNodes connects two test nodes the way production does: each pastes the
// other's contact code; the lower-id side dials, the other punches.
func linkNodes(t *testing.T, a, b *testNode) {
	t.Helper()
	a.introduce(t, b)
	b.introduce(t, a)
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
