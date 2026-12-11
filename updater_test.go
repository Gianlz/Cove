package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"cove/internal/release"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "update-helper" {
		if err := installer(os.Args[2], os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "update-test-parent" {
		data, err := os.ReadFile(os.Args[2])
		var job installJob
		if err == nil {
			err = json.Unmarshal(data, &job)
		}
		if err == nil {
			var pipe *os.File
			pipe, err = startInstall(job)
			if err == nil {
				_, err = pipe.WriteString("1")
				defer runtime.KeepAlive(pipe)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func TestUpdateStatusAcrossBrowserSockets(t *testing.T) {
	node := newTestNode(t, "alice")
	node.updater = &updater{hub: node.hub, status: updateStatus{Installed: "1.0.0", Channel: "stable", Phase: "idle"}}
	server := httptest.NewServer(node.mux())
	defer server.Close()
	tn := &testNode{Node: node.Node, addr: strings.TrimPrefix(server.URL, "http://")}
	first, second := uiConnect(t, tn), uiConnect(t, tn)
	uiWait(t, first, "call.rosters")
	uiWait(t, second, "call.rosters")
	m := release.Manifest{Version: "1.1.0", Channel: "stable"}
	node.updater.receive(m)
	if evt := uiWait(t, first, "update.available"); evt["version"] != "1.1.0" {
		t.Fatalf("unexpected update event: %v", evt)
	}
	uiWait(t, second, "update.available")
	uiWait(t, first, "update.status")
	node.updater.receive(m)
	node.updater.receive(release.Manifest{Version: "1.0.1", Channel: "stable"})
	node.hub.broadcastUI(map[string]any{"type": "test.barrier"})
	first.SetReadDeadline(time.Now().Add(3 * time.Second))
	var evt map[string]any
	if err := first.ReadJSON(&evt); err != nil || evt["type"] != "test.barrier" {
		t.Fatalf("duplicate update: %v, %v", evt, err)
	}
	first.Close()
	reconnected := uiConnect(t, tn)
	uiWait(t, reconnected, "call.rosters")
	r := httptest.NewRequest(http.MethodGet, "/api/update", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Host = "localhost"
	w := httptest.NewRecorder()
	node.mux().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("update API accepted an unauthenticated request")
	}
	r.Header.Set("X-Cove-Key", node.uiKey)
	w = httptest.NewRecorder()
	node.mux().ServeHTTP(w, r)
	var state updateStatus
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || state.Available != "1.1.0" || state.Installed != "1.0.0" {
		t.Fatalf("missed notification recovery: %+v, %v", state, err)
	}
}

func TestDownloadVerification(t *testing.T) {
	host, err := hostOSVersion()
	if err != nil || !supportedOS(host, "1.0.0") || supportedOS(host, "999.0.0") {
		t.Fatalf("OS version detection: %q, %v", host, err)
	}
	for _, tc := range []struct {
		name, body string
		success    bool
	}{
		{"valid", "cove", true}, {"hash", "COVE", false}, {"interrupted", "co", false}, {"oversized", "cove!", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "cove")
			if err := os.WriteFile(target, []byte("current"), 0750); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "4")
				if tc.name == "oversized" {
					w.Header().Del("Content-Length")
				}
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			u := updater{target: target, hub: newHub(nil), status: updateStatus{Available: "2.0.0"}}
			artifact := release.Artifact{URL: server.URL, Size: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("cove"))),
				MinimumOS: "1.0.0", OS: runtime.GOOS}
			stage, err := u.downloadArtifact(t.Context(), "2.0.0", artifact, server.Client())
			if (err == nil) != tc.success {
				t.Fatalf("wrong download result: %v", err)
			}
			if tc.success {
				if err := verifyExecutable(stage, artifact.SHA256, 4); err != nil {
					t.Fatal(err)
				}
				return
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("partial download left behind: %v, %v", entries, err)
			}
		})
	}
}

func TestInstallerHandoffAndRollback(t *testing.T) {
	dir := t.TempDir()
	current, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "cove")
	if runtime.GOOS == "windows" {
		target += ".exe"
	}
	copied, err := copyExecutable(current, dir, 0750)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(copied, target); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, ".stage")
	original, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	job := installJob{Stage: stage, Target: target, Result: filepath.Join(dir, "status.json"), ArtifactSize: 3,
		SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("new"))), Version: "1.1.0"}
	if err := os.WriteFile(stage, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := applyInstall(job); err == nil {
		t.Fatal("installed corrupt binary")
	}
	if err := verifyExecutable(target, fmt.Sprintf("%x", sha256.Sum256(original)), int64(len(original))); err != nil {
		t.Fatalf("failed installation touched executable: %v", err)
	}
	if err := os.WriteFile(stage, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	previous := updateFile(target, "previous")
	if err := os.Mkdir(previous, 0700); err != nil {
		t.Fatal(err)
	}
	if err := applyInstall(job); err == nil {
		t.Fatal("installation succeeded without a usable rollback path")
	}
	if err := verifyExecutable(target, fmt.Sprintf("%x", sha256.Sum256(original)), int64(len(original))); err != nil {
		t.Fatalf("failed backup promotion did not restore original: %v", err)
	}
	if err := os.Remove(previous); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stage, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "test-job.json")
	data, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, target, "update-test-parent", input)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("installer parent: %v\n%s", err, output)
	}
	for {
		if _, err := os.Stat(updateFile(target, "install-lock")); os.IsNotExist(err) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("installer never released its lock")
		case <-time.After(20 * time.Millisecond):
		}
	}
	if err := verifyExecutable(target, job.SHA256, job.ArtifactSize); err != nil {
		t.Fatalf("helper did not replace the running executable: %v", err)
	}
	if info, err := os.Stat(target); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0750) {
		t.Fatalf("wrong executable permissions: %v, %v", info, err)
	}
	result, err := os.ReadFile(job.Result)
	if err != nil || !strings.Contains(string(result), `"phase":"installed"`) {
		t.Fatalf("missing installation result: %s, %v", result, err)
	}
	backup, err := copyExecutable(updateFile(target, "previous"), dir, 0600)
	if err != nil {
		t.Fatal(err)
	}
	job.Stage, job.SHA256, job.ArtifactSize = backup, fmt.Sprintf("%x", sha256.Sum256(original)), int64(len(original))
	if err := applyInstall(job); err != nil {
		t.Fatal(err)
	}
	if err := verifyExecutable(target, job.SHA256, job.ArtifactSize); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}
