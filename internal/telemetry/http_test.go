package telemetry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestInstrumentRecordsStatusRouteAndRequestID(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("GET /things/{id}", Instrument("GET /things/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		w.Write([]byte("short"))
	})))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	before := testutil.ToFloat64(HTTPRequests.WithLabelValues("/things/{id}", "GET", "418"))
	res, err := http.Get(srv.URL + "/things/12345")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 418 || res.Header.Get("X-Request-Id") == "" {
		t.Fatalf("status=%d req-id=%q", res.StatusCode, res.Header.Get("X-Request-Id"))
	}
	if got := testutil.ToFloat64(HTTPRequests.WithLabelValues("/things/{id}", "GET", "418")); got != before+1 {
		t.Errorf("counter = %v, want %v (raw ids must not become label values)", got, before+1)
	}
}

func TestInstrumentRecoversPanics(t *testing.T) {
	h := Instrument("GET /boom", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("kaboom") }))
	srv := httptest.NewServer(h)
	defer srv.Close()
	before := testutil.ToFloat64(HTTPPanics)
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 500 || testutil.ToFloat64(HTTPPanics) != before+1 {
		t.Fatalf("status=%d panics=%v", res.StatusCode, testutil.ToFloat64(HTTPPanics))
	}
}

func TestInstrumentKeepsWebSocketUpgradeWorking(t *testing.T) {
	up := websocket.Upgrader{}
	h := Instrument("/ws", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade through middleware: %v", err)
			return
		}
		defer c.Close()
		_, msg, _ := c.ReadMessage()
		c.WriteMessage(websocket.TextMessage, msg)
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.WriteMessage(websocket.TextMessage, []byte("ping"))
	_, got, err := c.ReadMessage()
	if err != nil || string(got) != "ping" {
		t.Fatalf("echo %q %v", got, err)
	}
}

func TestMetricsListener(t *testing.T) {
	stop, err := Serve("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop()
}

func TestUnknownMethodsDoNotCreateLabelValues(t *testing.T) {
	srv := httptest.NewServer(Instrument("/", http.NotFoundHandler()))
	defer srv.Close()
	req, _ := http.NewRequest("FOOBAR", srv.URL, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if testutil.ToFloat64(HTTPRequests.WithLabelValues("/", "OTHER", "404")) < 1 {
		t.Error("unknown method should be labelled OTHER")
	}
}
