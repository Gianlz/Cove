package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupRedactsSecretsAndKeepsBannerOffFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "logs", "cove.log")
	var stderr bytes.Buffer
	closeFn, err := Setup(Config{Level: slog.LevelDebug, Format: "json", File: file, MaxSizeMB: 1, Instance: "n1"}, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	defer slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	slog.Info("req", "url", "/ws?key=SECRETKEY&x=1", "body", "hello private", "authorization", "Bearer abc")
	slog.Error("boom", "err", errors.New("GET /api?key=SECRETKEY failed"))
	Audit("friend.added", OK, "actor", "u1", "target", "u2")
	log.Printf("  UI key:   %s", "SECRETKEY") // banner: stderr only
	closeFn()

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"SECRETKEY", "hello private", "Bearer abc"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("log file leaks %q:\n%s", leak, raw)
		}
	}
	if !strings.Contains(stderr.String(), "UI key:   SECRETKEY") {
		t.Errorf("banner must stay on stderr unchanged: %q", stderr.String())
	}
	var recs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not json: %q", line)
		}
		recs = append(recs, m)
	}
	if len(recs) != 3 {
		t.Fatalf("records = %d, want 3 (banner must not be in the file)", len(recs))
	}
	for _, m := range recs {
		if m["service"] != "cove" || m["instance"] != "n1" {
			t.Errorf("missing base attrs: %v", m)
		}
	}
	a := recs[2]
	if a["audit"] != true || a["event"] != "friend.added" || a["result"] != "ok" || a["actor"] != "u1" {
		t.Errorf("audit schema: %v", a)
	}
}

func TestFromEnv(t *testing.T) {
	env := map[string]string{"COVE_LOG_LEVEL": "warn", "COVE_LOG_FORMAT": "JSON", "COVE_LOG_MAX_SIZE_MB": "x"}
	c := FromEnv(func(k string) string { return env[k] })
	if c.Level != slog.LevelWarn || c.Format != "json" || c.MaxSizeMB != 50 {
		t.Errorf("%+v", c)
	}
	c = FromEnv(func(string) string { return "" })
	if c.Level != slog.LevelInfo || c.Format != "text" || c.File != "" {
		t.Errorf("defaults: %+v", c)
	}
}

func TestRedactURL(t *testing.T) {
	if got := RedactURL("/ws?a=1&key=abc&b=2"); got != "/ws?a=1&key=[redacted]&b=2" {
		t.Error(got)
	}
}
