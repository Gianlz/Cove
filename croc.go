package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const crocSendTimeout = 6 * time.Hour

// CrocManager runs `croc send` in the background for uploaded files. The
// code is generated server-side (never parsed from croc output) and posted
// to the channel; friends receive with `croc <code>`.
type CrocManager struct {
	bin        string
	uploadsDir string
	timeout    time.Duration
	mu         sync.Mutex
	running    map[string]context.CancelFunc // uploadID -> cancel
	onStatus   func(uploadID, status string)
}

func newCrocManager(bin, uploadsDir string, onStatus func(uploadID, status string)) *CrocManager {
	return &CrocManager{
		bin:        bin,
		uploadsDir: uploadsDir,
		timeout:    crocSendTimeout,
		running:    map[string]context.CancelFunc{},
		onStatus:   onStatus,
	}
}

func (m *CrocManager) available() bool {
	_, err := exec.LookPath(m.bin)
	return err == nil
}

// Start begins a background croc send for a stored upload using the given
// code phrase. The caller must have inserted the transfers row first so the
// status callback always has a row to update.
func (m *CrocManager) Start(up UploadInfo, storedName, code string) error {
	if !m.available() {
		return errors.New("croc is not installed on the server")
	}
	path := filepath.Join(m.uploadsDir, storedName)
	if _, err := os.Stat(path); err != nil {
		return errors.New("stored file missing")
	}

	// croc delivers the file under whatever name the sender's path has, so
	// stage a copy named after the original upload filename — friends should
	// receive "report.pdf", not "<uuid>.pdf".
	stageDir := filepath.Join(m.uploadsDir, "..", "croc-staging", up.ID)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return err
	}
	sendName := safeFilename(up.Name)
	stagePath := filepath.Join(stageDir, sendName)
	if err := copyFile(path, stagePath); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	// croc v11 refuses codes on the command line (process-list leak); the
	// code goes in via CROC_SECRET instead.
	cmd := exec.CommandContext(ctx, m.bin, "send", stagePath)
	cmd.Env = append(os.Environ(),
		"CROC_SECRET="+code,
		"CROC_CONFIG_DIR="+filepath.Join(m.uploadsDir, "..", "croc-config"),
	)
	cmd.Stdout = logWriter{}
	cmd.Stderr = logWriter{}

	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}

	m.mu.Lock()
	m.running[up.ID] = cancel
	m.mu.Unlock()

	go func() {
		err := cmd.Wait()
		cancel()
		os.RemoveAll(stageDir) // staging copy no longer needed
		status := "received"
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			status = "expired"
		case err != nil:
			status = "failed"
		}
		m.mu.Lock()
		delete(m.running, up.ID)
		m.mu.Unlock()
		log.Printf("croc send %s (%s): %s", up.ID, code, status)
		m.onStatus(up.ID, status)
	}()

	return nil
}

// safeFilename reduces an upload's filename to something croc and file
// systems will accept.
func safeFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	if len(name) > 100 {
		ext := filepath.Ext(name)
		name = name[:100-len(ext)] + ext
	}
	return name
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// logWriter adapts the stdlib log to io.Writer so croc output lands in the
// server log instead of /dev/null.
type logWriter struct{}

func (logWriter) Write(p []byte) (int, error) {
	log.Print("croc: " + string(p))
	return len(p), nil
}
