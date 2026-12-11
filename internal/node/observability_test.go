package node

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"cove/internal/logging"
	"cove/internal/telemetry"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// captureLogs routes all slog output into a buffer (JSON, debug level) for
// the duration of the test.
func captureLogs(t *testing.T) *syncBuf {
	t.Helper()
	prev := slog.Default()
	buf := &syncBuf{}
	closeFn, err := logging.Setup(logging.Config{Level: slog.LevelDebug, Format: "json"}, buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeFn(); slog.SetDefault(prev) })
	return buf
}

func parseLogs(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("non-JSON log line %q", line)
		}
		out = append(out, m)
	}
	return out
}

func auditEvents(recs []map[string]any) map[string][]map[string]any {
	by := map[string][]map[string]any{}
	for _, r := range recs {
		if r["audit"] == true {
			ev, _ := r["event"].(string)
			by[ev] = append(by[ev], r)
		}
	}
	return by
}

func TestAuditTrailAndNoSecretsInLogs(t *testing.T) {
	logs := captureLogs(t)
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	linkNodes(t, a, b)
	aUI, bUI := uiConnect(t, a), uiConnect(t, b)

	const secretBody = "TOP-SECRET-BODY-9137"
	msgsBefore := testutil.ToFloat64(telemetry.Messages.WithLabelValues("local", "text"))
	aUI.WriteJSON(map[string]any{"type": "message", "channel_id": "c1", "body": secretBody})
	uiWait(t, aUI, "message")
	uiWait(t, bUI, "message")

	// rejected key (must be audited, key must not be logged)
	req, _ := http.NewRequest("GET", "http://"+a.addr+"/api/me?key=WRONG-KEY-5521", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %v %v", res, err)
	}
	res.Body.Close()

	// authenticated API call and an upload with a sensitive filename
	apiDo(t, a, "GET", "/api/channels", nil)
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	fw, _ := mw.CreateFormFile("file", "private-filename-7788.txt")
	fw.Write([]byte("file bytes"))
	mw.Close()
	up, _ := http.NewRequest("POST", "http://"+a.addr+"/api/upload", &form)
	up.Header.Set("Content-Type", mw.FormDataContentType())
	up.Header.Set("X-Cove-Key", a.uiKey)
	if res, err = http.DefaultClient.Do(up); err != nil || res.StatusCode != 200 {
		t.Fatalf("upload: %v %v", res, err)
	}
	var blob map[string]any
	json.NewDecoder(res.Body).Decode(&blob)
	res.Body.Close()
	blobID, _ := blob["id"].(string)
	if r2, err := http.Get("http://" + a.addr + "/blobs/" + blobID); err == nil {
		r2.Body.Close()
	}

	aUI.Close()
	time.Sleep(200 * time.Millisecond) // let ui.disconnected land

	out := logs.String()
	for _, leak := range []string{secretBody, "WRONG-KEY-5521", a.uiKey, b.uiKey, "private-filename-7788", blobID} {
		if strings.Contains(out, leak) {
			t.Errorf("logs leak %q", leak)
		}
	}

	ev := auditEvents(parseLogs(t, out))
	for _, want := range []string{"message.sent", "message.received", "auth.failed", "upload", "ui.connected", "ui.disconnected"} {
		if len(ev[want]) == 0 {
			t.Errorf("missing audit event %q (have %v)", want, keys(ev))
		}
	}
	if m := ev["message.sent"]; len(m) > 0 {
		if m[0]["kind"] != "text" || m[0]["body_len"] != float64(len(secretBody)) || m[0]["result"] != "ok" {
			t.Errorf("message.sent fields: %v", m[0])
		}
	}
	if m := ev["auth.failed"]; len(m) > 0 && (m[0]["result"] != "denied" || m[0]["endpoint"] != "api") {
		t.Errorf("auth.failed fields: %v", m[0])
	}
	if got := testutil.ToFloat64(telemetry.Messages.WithLabelValues("local", "text")); got != msgsBefore+1 {
		t.Errorf("messages_total local/text = %v, want %v", got, msgsBefore+1)
	}
}

func TestAccessLogUsesRoutePatternNotRawPath(t *testing.T) {
	logs := captureLogs(t)
	a := newTestNode(t, "alice")
	apiDo(t, a, "GET", "/api/channels/some-channel-id/messages", nil)

	var found bool
	for _, r := range parseLogs(t, logs.String()) {
		if r["msg"] == "http request" && r["route"] == "/api/channels/{id}/messages" {
			found = true
			if r["method"] != "GET" || r["status"] != float64(200) || r["request_id"] == "" {
				t.Errorf("access log fields: %v", r)
			}
		}
	}
	if !found {
		t.Errorf("no access log with route pattern:\n%s", logs.String())
	}
	n := testutil.CollectAndCount(telemetry.HTTPRequests)
	if n == 0 {
		t.Error("no http_requests_total series")
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
