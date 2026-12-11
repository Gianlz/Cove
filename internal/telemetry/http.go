package telemetry

import (
	"bufio"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"cove/internal/ids"
	"cove/internal/logging"
)

// statusWriter records status and size while staying transparent to
// WebSocket upgrades (Hijack), streaming (Flush) and http.ResponseController
// (Unwrap).
type statusWriter struct {
	http.ResponseWriter
	status   int
	bytes    int64
	hijacked bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	conn, rw, err := h.Hijack()
	if err == nil {
		w.hijacked = true
		HTTPInFlight.Dec() // upgraded sockets are tracked by their own gauges
		w.status = http.StatusSwitchingProtocols
	}
	return conn, rw, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Instrument wraps a handler registered under a ServeMux pattern. route is
// that pattern ("GET /api/channels/{id}/messages"), used for metrics labels
// and logs so ids never become label values.
func Instrument(route string, next http.Handler) http.Handler {
	method, pattern := splitPattern(route)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := ids.RandomHex(6)
		w.Header().Set("X-Request-Id", reqID)
		sw := &statusWriter{ResponseWriter: w}
		// blob ids are capabilities (unguessable URLs): log the route, not the path
		logPath := logging.RedactURL(r.URL.Path)
		if strings.HasPrefix(pattern, "/blobs/") || strings.HasPrefix(pattern, "/attachments/") {
			logPath = pattern
		}
		HTTPInFlight.Inc()
		defer func() {
			rec := recover()
			if !sw.hijacked {
				HTTPInFlight.Dec()
			}
			if rec != nil {
				HTTPPanics.Inc()
				slog.Error("handler panic", "request_id", reqID, "route", route, "panic", rec, "stack", string(debug.Stack()))
				if sw.status == 0 {
					http.Error(sw, "server error", http.StatusInternalServerError)
				}
			}
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			elapsed := time.Since(start)
			if r.Method != "" && !sw.hijacked {
				HTTPDuration.WithLabelValues(pattern, methodOr(r.Method, method)).Observe(elapsed.Seconds())
			}
			HTTPRequests.WithLabelValues(pattern, methodOr(r.Method, method), strconv.Itoa(status)).Inc()
			level := slog.LevelInfo
			switch {
			case status >= 500:
				level = slog.LevelError
			case status >= 400:
				level = slog.LevelWarn
			case pattern == "/" || pattern == "/blobs/":
				level = slog.LevelDebug // static assets and blob bytes: too chatty for info
			}
			slog.Log(r.Context(), level, "http request",
				"request_id", reqID, "method", r.Method, "route", pattern,
				"path", logPath, "status", status,
				"duration_ms", elapsed.Milliseconds(), "bytes", sw.bytes,
				"upgraded", sw.hijacked, "remote", logging.Host(r.RemoteAddr))
		}()
		next.ServeHTTP(sw, r)
	})
}

// methodOr picks the method label: the pattern's method, else the request's
// if it is a standard one — arbitrary client-sent methods must not become
// label values (unbounded cardinality).
func methodOr(actual, fromPattern string) string {
	if fromPattern != "" {
		return fromPattern
	}
	switch actual {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return actual
	}
	return "OTHER"
}

// splitPattern separates "GET /x" into ("GET", "/x"); "/ws" has no method.
func splitPattern(p string) (method, path string) {
	for i := 0; i < len(p); i++ {
		if p[i] == ' ' {
			return p[:i], p[i+1:]
		}
	}
	return "", p
}
