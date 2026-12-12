// Package telemetry holds Cove's Prometheus metrics, the HTTP instrumentation
// middleware, and the optional metrics listener.
package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry is the process-wide metrics registry served on the metrics listener.
var Registry = prometheus.NewRegistry()

// All metric names are prefixed cove_. Label values are low-cardinality by
// construction (route patterns, fixed enums) — never ids or paths.
var (
	HTTPRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_http_requests_total", Help: "HTTP requests by route pattern, method and status.",
	}, []string{"route", "method", "status"})
	HTTPDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "cove_http_request_duration_seconds", Help: "HTTP handler latency (upgraded sockets excluded).",
		Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
	}, []string{"route", "method"})
	HTTPInFlight = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "cove_http_requests_in_flight", Help: "HTTP requests currently being served (upgraded sockets excluded).",
	})
	HTTPPanics = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "cove_http_panics_total", Help: "Handler panics recovered by the middleware.",
	})
	AuthFailures = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_auth_failures_total", Help: "Rejected UI-key checks by endpoint kind (api|ws).",
	}, []string{"endpoint"})
	UIClients = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "cove_ui_clients", Help: "Open browser WebSocket connections.",
	})
	PeersConnected = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "cove_peers_connected", Help: "Live peer connections to other cove nodes.",
	})
	PeerHandshakes = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_peer_handshakes_total", Help: "Peer handshakes by direction (in|out) and result (ok|rejected|error).",
	}, []string{"direction", "result"})
	PunchAttempts = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_punch_attempts_total", Help: "NAT/firewall hole-punch rounds toward offline friends, by result (dial_ok|dial_failed|punch_sent|no_addrs).",
	}, []string{"result"})
	BlobBytesServed = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "cove_blob_bytes_served_total", Help: "Blob bytes sent to friends over peer streams.",
	})
	PeerAddrs = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "cove_peer_addrs", Help: "Global IPv6 addresses this node currently advertises.",
	})
	Messages = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_messages_total", Help: "Messages stored, by origin (local|peer) and kind (text|image|file).",
	}, []string{"origin", "kind"})
	SyncErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_sync_errors_total", Help: "Peer sync failures by stage (backfill|push|store).",
	}, []string{"stage"})
	Uploads = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_uploads_total", Help: "Uploads by result (ok|too_large|error).",
	}, []string{"result"})
	UploadBytes = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "cove_upload_bytes_total", Help: "Bytes stored by successful uploads.",
	})
	CallParticipants = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "cove_call_participants", Help: "Participants across all calls this node knows about.",
	})
	CallEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "cove_call_events_total", Help: "Call join/leave events.",
	}, []string{"action"})
)

func init() {
	Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		HTTPRequests, HTTPDuration, HTTPInFlight, HTTPPanics, AuthFailures, UIClients,
		PeersConnected, PeerHandshakes, PunchAttempts, PeerAddrs, BlobBytesServed, Messages, SyncErrors, Uploads, UploadBytes,
		CallParticipants, CallEvents,
	)
}

// Serve exposes /metrics (and /healthz) on addr. It is a separate listener on
// purpose: the main mux is the browser UI, metrics are not for it.
// Bind it to loopback unless a scraper on another host needs it.
func Serve(addr string) (shutdown func(), err error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics listener stopped", "err", err)
		}
	}()
	slog.Info("metrics listening", "addr", ln.Addr().String())
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}, nil
}
