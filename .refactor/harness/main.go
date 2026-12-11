// Black-box judge: boots two cove binaries (A, B) on loopback with temp data
// dirs and no tailscale on PATH, drives a scenario over HTTP + WebSocket, and
// prints a normalized transcript. Compare transcripts across binaries.
//
//	go run ./.refactor/harness <binA> <binB>
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const portA, portB = "18481", "18482"

var (
	uuidRe  = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	hexRe   = regexp.MustCompile(`\b[0-9a-f]{32,48}\b`)
	numRe   = regexp.MustCompile(`\b1[0-9]{12}\b`)
	assetRe = regexp.MustCompile(`/assets/index-[A-Za-z0-9_-]+\.(js|css)`)
	seen    = map[string]string{}
	out     strings.Builder
)

func norm(s string) string {
	repl := func(kind string) func(string) string {
		return func(m string) string {
			k := kind + m
			if v, ok := seen[k]; ok {
				return v
			}
			v := fmt.Sprintf("<%s%d>", kind, len(seen)+1)
			seen[k] = v
			return v
		}
	}
	s = uuidRe.ReplaceAllStringFunc(s, repl("uuid"))
	s = hexRe.ReplaceAllStringFunc(s, repl("hex"))
	s = numRe.ReplaceAllString(s, "<ts>")
	s = assetRe.ReplaceAllString(s, "/assets/index-<hash>.$1")
	return s
}

func logf(format string, a ...any) { fmt.Fprintf(&out, "%s\n", norm(fmt.Sprintf(format, a...))) }

type node struct {
	name, port, key string
	cmd             *exec.Cmd
	ws              *websocket.Conn
	events          chan map[string]any
}

func start(bin, name, port string) *node {
	dir, _ := os.MkdirTemp("", "cove-h-"+name)
	cmd := exec.Command(bin)
	cmd.Env = []string{"PATH=/nonexistent", "HOME=" + dir, "COVE_ADDR=127.0.0.1:" + port, "COVE_DATA=" + dir, "COVE_ANNOUNCE=127.0.0.1:" + port}
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		panic(err)
	}
	n := &node{name: name, port: port, cmd: cmd, events: make(chan map[string]any, 256)}
	buf := make([]byte, 4096)
	deadline := time.Now().Add(10 * time.Second)
	var logs string
	for time.Now().Before(deadline) {
		k, _ := stderr.Read(buf)
		logs += string(buf[:k])
		if m := regexp.MustCompile(`UI key:\s+(\S+)`).FindStringSubmatch(logs); m != nil {
			n.key = m[1]
			break
		}
	}
	if n.key == "" {
		cmd.Process.Kill()
		panic("no key from " + name + ": " + logs)
	}
	go io.Copy(io.Discard, stderr)
	return n
}

func (n *node) req(method, path string, body any, key bool) (int, string, http.Header) {
	var rd io.Reader
	if s, ok := body.(string); ok {
		rd = strings.NewReader(s)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, "http://127.0.0.1:"+n.port+path, rd)
	if key {
		r.Header.Set("X-Cove-Key", n.key)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, err.Error(), nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func (n *node) step(label, method, path string, body any, key bool) string {
	code, b, h := n.req(method, path, body, key)
	logf("[%s] %s %s %s -> %d ct=%s xcto=%s cd=%s\n%s", n.name, label, method, path, code,
		h.Get("Content-Type"), h.Get("X-Content-Type-Options"), h.Get("Content-Disposition"), strings.TrimSpace(b))
	return b
}

func (n *node) connectWS() {
	c, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:"+n.port+"/ws?key="+n.key, nil)
	if err != nil {
		panic(err)
	}
	n.ws = c
	go func() {
		for {
			_, d, err := c.ReadMessage()
			if err != nil {
				return
			}
			var m map[string]any
			json.Unmarshal(d, &m)
			n.events <- m
		}
	}()
}

// expect waits for an event of the given type; unrelated events are skipped.
func (n *node) expect(label, typ string) map[string]any {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m := <-n.events:
			if m["type"] == typ {
				b, _ := json.Marshal(m)
				logf("[%s] %s ws-event %s", n.name, label, b)
				return m
			}
		case <-deadline:
			logf("[%s] %s TIMEOUT waiting for %s", n.name, label, typ)
			return nil
		}
	}
}

func (n *node) send(v any) { n.ws.WriteJSON(v) }

func (n *node) upload(name string, content []byte) map[string]any {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(content)
	mw.Close()
	r, _ := http.NewRequest("POST", "http://127.0.0.1:"+n.port+"/api/upload", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("X-Cove-Key", n.key)
	resp, _ := http.DefaultClient.Do(r)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	logf("[%s] upload %s -> %d %s", n.name, name, resp.StatusCode, strings.TrimSpace(string(b)))
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xff\xff?\x00\x05\xfe\x02\xfe\xa7\x9a\xa0\xa0\x00\x00\x00\x00IEND\xaeB`\x82")

func main() {
	a, b := start(os.Args[1], "A", portA), start(os.Args[2], "B", portB)
	defer a.cmd.Process.Kill()
	defer b.cmd.Process.Kill()
	sleep := func() { time.Sleep(400 * time.Millisecond) }

	// public + auth surface
	for _, n := range []*node{a} {
		n.step("no-key", "GET", "/api/me", nil, false)
		n.step("bad-key", "GET", "/api/me?key=nope", nil, false)
		n.step("me-empty", "GET", "/api/me", nil, true)
		n.step("index", "GET", "/", nil, false)
		n.step("spa-404", "GET", "/nope.js", nil, false)
		n.step("peer-no-upgrade", "GET", "/peer", nil, false)
		n.step("blob-bad", "GET", "/blobs/xyz", nil, false)
		n.step("blob-missing", "GET", "/blobs/"+strings.Repeat("a", 32), nil, false)
		n.step("attach-missing", "GET", "/attachments/m1/"+strings.Repeat("a", 32), nil, false)
		n.step("attach-badblob", "GET", "/attachments/m1/zz", nil, false)
		n.step("ws-nokey", "GET", "/ws", nil, false)
		n.step("method-not-allowed", "DELETE", "/api/me", nil, true)
		n.step("id-bad-json", "POST", "/api/identity", "{", true)
		n.step("id-unknown-field", "POST", "/api/identity", `{"name":"alice","x":1}`, true)
		n.step("id-short", "POST", "/api/identity", map[string]string{"name": "a"}, true)
		n.step("id-badchars", "POST", "/api/identity", map[string]string{"name": "al ice"}, true)
		n.step("msg-before-identity-ch", "POST", "/api/channels", map[string]string{"name": "Bad Name"}, true)
	}
	a.step("id-ok", "POST", "/api/identity", map[string]string{"name": " alice "}, true)
	b.step("id-ok", "POST", "/api/identity", map[string]string{"name": "bob"}, true)
	a.step("me", "GET", "/api/me", nil, true)

	// friends
	a.step("friend-bad-json", "POST", "/api/friends", "{", true)
	a.step("friend-empty", "POST", "/api/friends", map[string]string{"addr": "  "}, true)
	a.step("friend-unreachable", "POST", "/api/friends", map[string]string{"addr": "127.0.0.1:1"}, true)
	var friendB map[string]any
	json.Unmarshal([]byte(a.step("friend-add", "POST", "/api/friends", map[string]string{"addr": "127.0.0.1:" + portB}, true)), &friendB)
	sleep()
	a.step("friends", "GET", "/api/friends", nil, true)
	b.step("friends", "GET", "/api/friends", nil, true)
	a.step("discover", "POST", "/api/discover", nil, true)
	var meA map[string]map[string]any
	json.Unmarshal([]byte(a.step("me", "GET", "/api/me", nil, true)), &meA)

	a.connectWS()
	b.connectWS()
	a.expect("rosters", "call.rosters")
	b.expect("rosters", "call.rosters")

	// channels
	a.step("ch-bad", "POST", "/api/channels", map[string]string{"name": "x"}, true)
	a.step("ch-ok", "POST", "/api/channels", map[string]string{"name": " General "}, true)
	b.expect("ch-gossip", "channel.new")
	sleep()
	chs := a.step("channels", "GET", "/api/channels", nil, true)
	b.step("channels", "GET", "/api/channels", nil, true)
	var chList []map[string]any
	json.Unmarshal([]byte(chs), &chList)
	chID := fmt.Sprint(chList[0]["id"])

	// messages
	a.send(map[string]any{"type": "message", "channel_id": chID, "body": "hello bob"})
	a.expect("msg-local", "message")
	b.expect("msg-remote", "message")
	b.send(map[string]any{"type": "message", "channel_id": chID, "body": "hi alice"})
	b.expect("msg-local", "message")
	a.expect("msg-remote", "message")
	a.send(map[string]any{"type": "message", "channel_id": chID, "body": strings.Repeat("x", 2001)})
	a.expect("too-long", "error")
	a.send(map[string]any{"type": "message", "channel_id": chID, "blob": map[string]any{"id": strings.Repeat("b", 32)}})
	a.expect("blob-missing", "error")
	a.send(map[string]any{"type": "bogus"})
	a.expect("unknown", "error")
	a.ws.WriteMessage(websocket.TextMessage, []byte("not json"))
	a.expect("bad-json", "error")
	a.send(map[string]any{"type": "typing", "channel_id": chID})
	b.expect("typing", "typing")
	sleep()
	a.step("history", "GET", "/api/channels/"+chID+"/messages", nil, true)
	b.step("history", "GET", "/api/channels/"+chID+"/messages?limit=1", nil, true)

	// attachments: image + file, fetched by B through its own origin
	for _, up := range []struct {
		name string
		data []byte
	}{{"pic.png", png}, {"notes.txt", []byte("hello file")}, {"x.html", []byte("<html><script>1</script></html>")}} {
		blob := a.upload(up.name, up.data)
		a.send(map[string]any{"type": "message", "channel_id": chID, "body": "att", "blob": blob})
		ma := a.expect("att-local", "message")
		b.expect("att-remote", "message")
		mid := ma["message"].(map[string]any)["id"]
		bid := blob["id"]
		b.step("attachment", "GET", fmt.Sprintf("/attachments/%v/%v", mid, bid), nil, false)
		b.step("attachment-named", "GET", fmt.Sprintf("/attachments/%v/%v?name=a.bin", mid, bid), nil, false)
		a.step("blob", "GET", fmt.Sprintf("/blobs/%v", bid), nil, false)
	}
	a.upload("empty-field-check", nil)

	// DMs
	b.step("dm-self", "POST", "/api/dm", map[string]string{"user_id": fmt.Sprint(friendB["id"])}, true) // B DMing A's view of B id == self
	a.step("dm-unknown", "POST", "/api/dm", map[string]string{"user_id": "nobody"}, true)
	dm := a.step("dm", "POST", "/api/dm", map[string]string{"user_id": fmt.Sprint(friendB["id"])}, true)
	var dmCh map[string]any
	json.Unmarshal([]byte(dm), &dmCh)
	b.expect("dm-gossip", "channel.new")
	dmID := fmt.Sprint(dmCh["id"])
	a.send(map[string]any{"type": "message", "channel_id": dmID, "body": "psst"})
	a.expect("dm-local", "message")
	b.expect("dm-remote", "message")
	sleep()
	b.step("dm-history", "GET", "/api/channels/"+dmID+"/messages", nil, true)
	b.step("channels", "GET", "/api/channels", nil, true)
	a.step("forbidden-dm", "GET", "/api/channels/dm-"+"x"+"/messages", nil, true)

	// calls
	a.send(map[string]any{"type": "call.join", "channel_id": chID})
	a.expect("call-start", "call.start")
	b.expect("call-peer-joined", "call.peer-joined")
	b.send(map[string]any{"type": "call.join", "channel_id": chID})
	b.expect("call-start", "call.start")
	a.expect("call-peer-joined", "call.peer-joined")
	b.send(map[string]any{"type": "call.signal", "channel_id": chID, "to": fmt.Sprint(friendBID(meA)), "data": map[string]any{"sdp": "x"}})
	a.expect("signal", "call.signal")
	b.send(map[string]any{"type": "call.leave", "channel_id": chID})
	a.expect("call-peer-left", "call.peer-left")

	// remove friend
	a.step("remove-friend", "DELETE", "/api/friends/"+fmt.Sprint(friendB["id"]), nil, true)
	a.expect("friend-removed", "friend.removed")
	a.step("friends-after", "GET", "/api/friends", nil, true)

	fmt.Print(out.String())
}

// friendBID returns A's own id (the call.signal target from B's perspective).
func friendBID(me map[string]map[string]any) any { return me["user"]["id"] }
