package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestCrocRoundTrip runs a real croc send (as the server would) against a
// real croc receiver and verifies the bytes land and the status callback
// fires. Skipped when croc is not installed.
func TestCrocRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("croc"); err != nil {
		t.Skip("croc not installed")
	}
	dir := t.TempDir()
	uploads := filepath.Join(dir, "uploads")
	os.MkdirAll(uploads, 0o755)

	payload := []byte("cove integration payload 12345")
	if err := os.WriteFile(filepath.Join(uploads, "storedfile"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	statusCh := make(chan string, 4)
	m := newCrocManager("croc", uploads, func(uploadID, status string) {
		statusCh <- status
	})

	code := randomHex(5)
	up := UploadInfo{ID: "u1", Name: "storedfile", Size: int64(len(payload)), MIME: "text/plain; charset=utf-8"}
	if err := m.Start(up, "storedfile", code); err != nil {
		t.Fatalf("Start: %v", err)
	}

	out := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	recv := exec.CommandContext(ctx, "croc", "--yes", "--out", out)
	recv.Env = append(os.Environ(), "CROC_SECRET="+code)
	recv.Stdin = nil
	recv.Stdout = os.Stderr // keep test output clean-ish
	recv.Stderr = os.Stderr
	if err := recv.Start(); err != nil {
		t.Fatalf("receiver start: %v", err)
	}

	deadline := time.After(90 * time.Second)
	for {
		select {
		case s := <-statusCh:
			if s != "received" {
				t.Fatalf("transfer status = %q, want received", s)
			}
			if err := recv.Wait(); err != nil {
				t.Fatalf("receiver exit: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(out, "storedfile"))
			if err != nil {
				t.Fatalf("received file missing: %v", err)
			}
			if string(got) != string(payload) {
				t.Fatalf("payload mismatch: %q", got)
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for croc transfer")
		}
	}
}
