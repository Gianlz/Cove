package logging

import (
	"context"
	"log/slog"
	"net"
)

// Result values for audit events.
const (
	OK     = "ok"
	Denied = "denied"
	Failed = "error"
)

// Audit writes one record of the audit stream. The schema is fixed so that
// dashboards and alerts can rely on it:
//
//	audit=true event=<stable.name> result=ok|denied|error [actor=] [target=] [remote=] ...
//
// Never pass message bodies, file names, keys or other secrets as attrs.
func Audit(event, result string, attrs ...any) {
	level := slog.LevelInfo
	if result != OK {
		level = slog.LevelWarn
	}
	slog.Log(context.Background(), level, "audit", append([]any{"audit", true, "event", event, "result", result}, attrs...)...)
}

// Host strips the ephemeral port from a remote address ("1.2.3.4:5555" ->
// "1.2.3.4") so logs can be aggregated per origin.
func Host(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}
