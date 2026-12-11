package release

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const testRepo = "owner/project"
const testCommit = "1234567890123456789012345678901234567890"
const testToken = "example-subscriber-credential-long-enough"

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func signedFixture(t *testing.T, tag string, key ed25519.PrivateKey) (Manifest, []byte) {
	t.Helper()
	artifact := Artifact{
		OS: "linux", Arch: "x86_64", Filename: Filename("linux", "x86_64"),
		SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("cove"))), Size: 4, MinimumOS: "3.2.0",
	}
	artifact.URL = AssetURL(testRepo, tag, artifact.Filename)
	m := Manifest{Version: tag[1:], Tag: tag, Channel: Channel(tag), Timestamp: time.Now(), Commit: testCommit,
		Artifacts: []Artifact{artifact}}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(Envelope{raw, ed25519.Sign(key, raw)})
	if err != nil {
		t.Fatal(err)
	}
	return m, data
}

func TestManifestAndSemVer(t *testing.T) {
	for _, c := range []struct {
		available, installed string
		newer                bool
	}{
		{"1.10.0", "1.9.0", true}, {"1.0.0-rc.10", "1.0.0-rc.2", true},
		{"1.0.0", "1.0.0-rc.2", true}, {"1.0.0-rc.2", "1.0.0", false},
		{"1.0.0", "1.0.0", false}, {"01.0.0", "0.0.0", false}, {"2.0", "1.0.0", false},
	} {
		if Newer(c.available, c.installed) != c.newer {
			t.Errorf("unexpected comparison for %+v", c)
		}
	}
	if Channel("v1.2.3") != "stable" || Channel("v1.2.3-beta.1") != "prerelease" || Channel("v1.2.3+build") != "" {
		t.Fatal("unexpected release channels")
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, data := signedFixture(t, "v1.2.3", private)
	manifest, err := Verify(data, public, testRepo)
	if err != nil {
		t.Fatal(err)
	}
	a, err := manifest.Select("linux", PlatformArch("amd64"))
	if err != nil || a.Filename != "cove-linux-x86_64" || PlatformArch("arm64") != "arm64" {
		t.Fatalf("platform selection: %+v, %v", a, err)
	}
	if _, err := manifest.Select("windows", "arm64"); err == nil {
		t.Fatal("selected missing artifact")
	}
	for _, bad := range [][]byte{[]byte("{}"), data[:len(data)-1], append(bytes.Clone(data), 'x')} {
		if _, err := Verify(bad, public, testRepo); err == nil {
			t.Fatal("accepted invalid envelope")
		}
	}
	var envelope Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope.Signature[0] ^= 1
	badSignature, _ := json.Marshal(envelope)
	if _, err := Verify(badSignature, public, testRepo); err == nil {
		t.Fatal("accepted forged signature")
	}
	manifest.Artifacts[0].URL = "https://example.com/cove"
	if manifest.Validate(testRepo) == nil {
		t.Fatal("accepted untrusted download origin")
	}
	manifest.Artifacts[0] = a
	manifest.Artifacts[0].Filename = "../cove"
	if manifest.Validate(testRepo) == nil {
		t.Fatal("accepted traversal in artifact path")
	}
}

func mockBroker(t *testing.T) (*Broker, ed25519.PrivateKey, *atomic.Int64) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewBroker(testRepo, filepath.Join(t.TempDir(), "state.json"), testToken, "", []byte(testToken), public)
	if err != nil {
		t.Fatal(err)
	}
	var fetches atomic.Int64
	type fixture struct {
		m      Manifest
		signed []byte
		id     int64
	}
	fixtures := map[string]fixture{}
	for i, tag := range []string{"v1.2.3", "v2.0.0", "v2.1.0-rc.1"} {
		m, data := signedFixture(t, tag, private)
		fixtures[tag] = fixture{m, data, int64(i + 1)}
	}
	b.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		fetches.Add(1)
		for tag, f := range fixtures {
			var body []byte
			switch r.URL.String() {
			case b.apiOrigin + "/repos/" + testRepo + "/releases/tags/" + tag:
				a := f.m.Artifacts[0]
				body = fmt.Appendf(nil, `{"id":%d,"tag_name":%q,"prerelease":%t,"assets":[{"name":%q,"size":%d,"state":"uploaded","browser_download_url":%q},{"name":%q,"size":%d,"state":"uploaded","browser_download_url":%q}]}`,
					f.id, tag, f.m.Channel == "prerelease", a.Filename, a.Size, a.URL, SignedFile, len(f.signed), AssetURL(testRepo, tag, SignedFile))
			case b.apiOrigin + "/repos/" + testRepo + "/commits/" + tag:
				body = fmt.Appendf(nil, `{"sha":%q}`, f.m.Commit)
			case AssetURL(testRepo, tag, SignedFile):
				body = f.signed
			}
			if body != nil {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
			}
		}
		return &http.Response{StatusCode: 404, Body: http.NoBody, Header: make(http.Header)}, nil
	})
	return b, private, &fetches
}

func publish(t *testing.T, handler http.Handler, tag string, id int64, when time.Time, valid bool, code int) {
	t.Helper()
	data, err := json.Marshal(Publication{tag, id})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/publish", bytes.NewReader(data))
	stamp := strconv.FormatInt(when.Unix(), 10)
	r.Header.Set("X-Cove-Timestamp", stamp)
	if valid {
		r.Header.Set("X-Cove-Signature", WebhookMAC([]byte(testToken), stamp, data))
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != code {
		t.Fatalf("publish %s returned %d, want %d: %s", tag, w.Code, code, w.Body.String())
	}
}

func TestBrokerPublication(t *testing.T) {
	b, _, fetches := mockBroker(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := b.Handler(ctx)
	server := httptest.NewServer(handler)
	defer server.Close()
	socket := "ws" + strings.TrimPrefix(server.URL, "http") + "/events"
	if conn, resp, err := websocket.DefaultDialer.Dial(socket, nil); err == nil || resp == nil || resp.StatusCode != 401 {
		if conn != nil {
			conn.Close()
		}
		t.Fatal("unauthenticated socket was not rejected")
	} else {
		resp.Body.Close()
	}
	read := func(conn *websocket.Conn, kind string) Event {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var event Event
		if err := conn.ReadJSON(&event); err != nil || event.Type != kind {
			t.Fatalf("expected %s: %+v, %v", kind, event, err)
		}
		return event
	}
	auth := http.Header{"Authorization": {"Bearer " + testToken}}
	var clients []*websocket.Conn
	for range 2 {
		conn, _, err := websocket.DefaultDialer.Dial(socket, auth)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		read(conn, "update.sync")
		clients = append(clients, conn)
	}
	publish(t, handler, "v1.2.3", 1, time.Now(), false, 401)
	publish(t, handler, "v1.2.3", 1, time.Now().Add(-6*time.Minute), true, 401)
	if fetches.Load() != 0 {
		t.Fatal("unauthorized publication called GitHub")
	}
	attempt := time.Now()
	publish(t, handler, "v1.2.3", 99, attempt, true, 502)
	failedFetchCount := fetches.Load()
	publish(t, handler, "v1.2.3", 99, attempt, true, 409)
	if fetches.Load() != failedFetchCount {
		t.Fatal("replayed failed delivery called GitHub")
	}
	publish(t, handler, "v1.2.3", 1, time.Now(), true, 204)
	for _, conn := range clients {
		if event := read(conn, "update.available"); event.Version != "1.2.3" || event.ReleaseID != 1 {
			t.Fatalf("wrong event: %+v", event)
		}
	}
	before := fetches.Load()
	publish(t, handler, "v1.2.3", 1, time.Now(), true, 204)
	if fetches.Load() != before {
		t.Fatal("duplicate publication called GitHub")
	}
	publish(t, handler, "v2.1.0-rc.1", 3, time.Now(), true, 204)
	if event := read(clients[0], "update.available"); event.Channel != "prerelease" {
		t.Fatalf("unexpected duplicate or channel: %+v", event)
	}
	publish(t, handler, "v2.0.0", 2, time.Now(), true, 204)
	publish(t, handler, "v1.2.3", 1, time.Now(), true, 409)
	restarted, err := NewBroker(testRepo, b.statePath, testToken, "", []byte(testToken), b.key)
	if err != nil {
		t.Fatal(err)
	}
	state := func(channel, etag string, want int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/latest/"+channel, nil)
		r.Header = auth.Clone()
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		restarted.Handler(ctx).ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("latest %s: %d", channel, w.Code)
		}
		return w
	}
	w := state("stable", "", 200)
	if m, err := Verify(w.Body.Bytes(), b.key, testRepo); err != nil || m.Version != "2.0.0" {
		t.Fatalf("stable state: %+v, %v", m, err)
	}
	state("stable", w.Header().Get("ETag"), 304)
	w = state("prerelease", "", 200)
	if m, err := Verify(w.Body.Bytes(), b.key, testRepo); err != nil || m.Version != "2.1.0-rc.1" {
		t.Fatalf("prerelease state: %+v, %v", m, err)
	}
}

func TestSubscriberRecoversMissedPublication(t *testing.T) {
	b, _, _ := mockBroker(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	connected := make(chan context.CancelFunc, 4)
	var offline atomic.Bool
	base := b.Handler(ctx)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events" {
			base.ServeHTTP(w, r)
			return
		}
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		connCtx, connCancel := context.WithCancel(ctx)
		defer connCancel()
		connected <- connCancel
		b.Handler(connCtx).ServeHTTP(w, r)
	}))
	defer server.Close()
	publish(t, base, "v1.2.3", 1, time.Now(), true, 204)
	url, err := BrokerURL(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	updates := make(chan Manifest, 8)
	dialer := websocket.Dialer{TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig}
	done := make(chan struct{})
	go func() {
		defer close(done)
		subscribe(ctx, url, testToken, "stable", testRepo, b.key, func(m Manifest) { updates <- m }, server.Client(), dialer)
	}()
	defer func() { cancel(); <-done }()
	want := func(version string) {
		t.Helper()
		select {
		case m := <-updates:
			if m.Version != version {
				t.Fatalf("expected %s, got %s", version, m.Version)
			}
		case <-ctx.Done():
			t.Fatalf("never received %s", version)
		}
	}
	want("1.2.3")
	select {
	case disconnect := <-connected:
		offline.Store(true)
		disconnect()
	case <-ctx.Done():
		t.Fatal("subscriber did not connect")
	}
	publish(t, base, "v2.0.0", 2, time.Now(), true, 204)
	offline.Store(false)
	want("2.0.0")
}

func TestStartupReleaseSelection(t *testing.T) {
	list := []releaseListing{
		{Tag: "v2.0.0", Draft: true},
		{Tag: "v1.4.0-rc.1", Prerelease: true},
		{Tag: "v1.2.9"},
		{Tag: "v1.3.0"},
		{Tag: "v1.3.2-rc.1", Prerelease: true},
		{Tag: "v1.9.9", Prerelease: true},
	}
	if got := newestListedTag(list, "stable", "v1.0.0"); got != "v1.3.0" {
		t.Fatalf("stable release = %q", got)
	}
	if got := newestListedTag(list, "prerelease", "v1.3.0"); got != "v1.4.0-rc.1" {
		t.Fatalf("prerelease = %q", got)
	}
	if got := newestListedTag(list, "stable", "v2.0.0"); got != "" {
		t.Fatalf("unexpected downgrade to %q", got)
	}
}
