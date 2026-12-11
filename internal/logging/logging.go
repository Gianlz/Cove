// Package logging configures structured logging (log/slog) for the whole
// process: level, text or JSON output on stderr, an optional rotating JSON
// file for log shippers, secret redaction, and a fixed-schema audit stream.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/natefinch/lumberjack.v2"
)

// Config comes from COVE_LOG_* environment variables.
type Config struct {
	Level      slog.Level // COVE_LOG_LEVEL: debug|info|warn|error (default info)
	Format     string     // COVE_LOG_FORMAT: text (default) | json — stderr only
	File       string     // COVE_LOG_FILE: also write JSON lines here (rotated)
	MaxSizeMB  int        // COVE_LOG_MAX_SIZE_MB (default 50)
	MaxBackups int        // COVE_LOG_MAX_BACKUPS (default 5)
	MaxAgeDays int        // COVE_LOG_MAX_AGE_DAYS (default 14)
	Instance   string     // value of the "instance" attribute on every record
}

// FromEnv reads the configuration; unparsable values fall back to defaults.
func FromEnv(getenv func(string) string) Config {
	c := Config{Level: slog.LevelInfo, Format: "text", MaxSizeMB: 50, MaxBackups: 5, MaxAgeDays: 14}
	if v := getenv("COVE_LOG_LEVEL"); v != "" {
		var l slog.Level
		if err := l.UnmarshalText([]byte(strings.ToUpper(v))); err == nil {
			c.Level = l
		}
	}
	if strings.EqualFold(getenv("COVE_LOG_FORMAT"), "json") {
		c.Format = "json"
	}
	c.File = getenv("COVE_LOG_FILE")
	c.MaxSizeMB = atoiOr(getenv("COVE_LOG_MAX_SIZE_MB"), c.MaxSizeMB)
	c.MaxBackups = atoiOr(getenv("COVE_LOG_MAX_BACKUPS"), c.MaxBackups)
	c.MaxAgeDays = atoiOr(getenv("COVE_LOG_MAX_AGE_DAYS"), c.MaxAgeDays)
	return c
}

func atoiOr(s string, def int) int {
	var n int
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil || n <= 0 {
		return def
	}
	return n
}

// Setup installs the default slog logger and returns a function that flushes
// and closes the log file. The stdlib `log` package (used for the startup
// banner, which prints the UI key) is deliberately kept on plain stderr so
// the key never reaches the log file or a log shipper.
func Setup(cfg Config, stderr io.Writer) (func(), error) {
	opts := &slog.HandlerOptions{Level: cfg.Level, ReplaceAttr: redactAttr}
	var primary slog.Handler
	if cfg.Format == "json" {
		primary = slog.NewJSONHandler(stderr, opts)
	} else {
		primary = slog.NewTextHandler(stderr, opts)
	}
	handlers := []slog.Handler{primary}
	closeFn := func() {}

	if cfg.File != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.File), 0o755); err != nil {
			return closeFn, fmt.Errorf("log file dir: %w", err)
		}
		lj := &lumberjack.Logger{
			Filename: cfg.File, MaxSize: cfg.MaxSizeMB, MaxBackups: cfg.MaxBackups,
			MaxAge: cfg.MaxAgeDays, Compress: true,
		}
		handlers = append(handlers, slog.NewJSONHandler(lj, opts))
		closeFn = func() { lj.Close() }
	}

	var h slog.Handler = fanout(handlers)
	attrs := []slog.Attr{slog.String("service", "cove")}
	if cfg.Instance != "" {
		attrs = append(attrs, slog.String("instance", cfg.Instance))
	}
	h = h.WithAttrs(attrs)
	slog.SetDefault(slog.New(h))
	// slog.SetDefault rerouted the stdlib logger into slog; put the banner
	// back on plain stderr with its original format.
	log.SetOutput(stderr)
	log.SetFlags(log.LstdFlags)
	return closeFn, nil
}

// Fatal logs at error level (so it reaches the log file) and exits 1.
func Fatal(msg string, err error, attrs ...any) {
	slog.Error(msg, append([]any{"err", err}, attrs...)...)
	os.Exit(1)
}

// ---- redaction ----

var (
	secretKeys = map[string]bool{
		"key": true, "ui_key": true, "x-cove-key": true, "authorization": true,
		"password": true, "token": true, "secret": true, "body": true, "data": true,
	}
	queryKeyRe = regexp.MustCompile(`([?&]key=)[^&\s"']+`)
)

// RedactURL hides the UI key in a request target.
func RedactURL(s string) string { return queryKeyRe.ReplaceAllString(s, "${1}[redacted]") }

func redactAttr(_ []string, a slog.Attr) slog.Attr {
	if secretKeys[strings.ToLower(a.Key)] {
		return slog.String(a.Key, "[redacted]")
	}
	switch a.Value.Kind() {
	case slog.KindString:
		if s := a.Value.String(); strings.Contains(s, "key=") {
			return slog.String(a.Key, RedactURL(s))
		}
	case slog.KindAny:
		if err, ok := a.Value.Any().(error); ok && strings.Contains(err.Error(), "key=") {
			return slog.String(a.Key, RedactURL(err.Error()))
		}
	}
	return a
}

// ---- fan-out handler ----

type fanout []slog.Handler

func (f fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range f {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f {
		if h.Enabled(ctx, r.Level) {
			if err := h.Handle(ctx, r.Clone()); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (f fanout) WithAttrs(a []slog.Attr) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithAttrs(a)
	}
	return out
}

func (f fanout) WithGroup(name string) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithGroup(name)
	}
	return out
}
