package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"cove/internal/release"
	"golang.org/x/mod/semver"
)

type updateStatus struct {
	Automatic  bool   `json:"automatic,omitempty"`
	Installed  string `json:"installed"`
	Available  string `json:"available,omitempty"`
	Channel    string `json:"channel"`
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Error      string `json:"error,omitempty"`
}

type updater struct {
	ctx                   context.Context
	hub                   *Hub
	mu                    sync.Mutex
	status                updateStatus
	artifact              release.Artifact
	target, stage, result string
	failedInstall         updateStatus
	install               chan *os.File
}

func newUpdater(ctx context.Context, hub *Hub, dataDir string) *updater {
	u := &updater{
		ctx: ctx, hub: hub, install: make(chan *os.File, 1),
		status: updateStatus{Installed: strings.TrimPrefix(buildTag, "v"), Channel: release.Channel(buildTag), Phase: "disabled"},
	}
	channel := getEnv("COVE_UPDATE_CHANNEL", u.status.Channel)
	u.status.Channel = channel
	target, err := executablePath()
	if err == nil {
		u.target = target
	}
	u.result, _ = filepath.Abs(filepath.Join(dataDir, "update-result.json"))
	raw := os.Getenv("COVE_BROKER_URL")
	if raw == "" && releaseRepo == "" && releasePublicKey == "" {
		return u
	}
	key, keyErr := hex.DecodeString(releasePublicKey)
	if keyErr != nil || len(key) != ed25519.PublicKeySize || !release.ValidRepo(releaseRepo) ||
		(channel != "stable" && channel != "prerelease") || err != nil || u.result == "" {
		u.status.Phase = "error"
		u.status.Error = "Invalid update configuration. Check the Cove server log."
		slog.Error("invalid Cove release configuration")
		return u
	}
	broker, urlErr := release.BrokerURL(raw)
	token := os.Getenv("COVE_BROKER_TOKEN")
	if raw != "" && (urlErr != nil || len(token) < 32) {
		u.status.Phase = "error"
		u.status.Error = "Invalid release broker configuration."
		return u
	}
	u.status.Phase = "idle"
	autoDefault := "1"
	if os.Getenv("INVOCATION_ID") != "" {
		autoDefault = "0"
	}
	u.status.Automatic = getEnv("COVE_AUTO_UPDATE", autoDefault) == "1"
	if data, err := os.ReadFile(u.result); err == nil {
		var previous updateStatus
		if json.Unmarshal(data, &previous) == nil && previous.Phase == "error" &&
			release.Newer(previous.Available, u.status.Installed) {
			u.failedInstall = previous
			u.status.Phase, u.status.Error = previous.Phase, previous.Error
		}
	}
	if raw != "" {
		go release.Subscribe(ctx, broker, token, channel, releaseRepo, key, u.receive)
	} else {
		go func() {
			m, err := release.CheckAtStartup(ctx, releaseRepo, channel, buildTag, key)
			if err != nil && ctx.Err() == nil {
				slog.Warn("check GitHub at startup", "error", err)
			}
			if m.Version != "" && err == nil {
				u.receive(m)
			}
		}()
	}
	return u
}

func (u *updater) notify(phase string) {
	u.hub.broadcastUI(map[string]any{"type": "update.status", "status": u.status})
	if phase != "" {
		slog.Info("update status", "phase", phase, "version", u.status.Available, "channel", u.status.Channel)
	}
}

func (u *updater) receive(m release.Manifest) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if m.Channel != u.status.Channel || !release.Newer(m.Version, u.status.Installed) || !release.Newer(m.Version, u.status.Available) ||
		u.status.Phase == "installing" {
		return
	}
	if u.stage != "" {
		os.Remove(u.stage)
		u.stage = ""
	}
	u.status.Available = m.Version
	u.status.Downloaded = 0
	u.status.Error = ""
	u.artifact, _ = m.Select(runtime.GOOS, release.PlatformArch(runtime.GOARCH))
	u.status.Size = u.artifact.Size
	if u.status.Phase != "downloading" && u.status.Phase != "verifying" {
		u.status.Phase = "available"
		if u.failedInstall.Available == m.Version {
			u.status.Phase, u.status.Error = u.failedInstall.Phase, u.failedInstall.Error
		}
	}
	event := map[string]any{"type": "update.available", "version": m.Version, "channel": m.Channel}
	u.hub.broadcastUI(event)
	u.notify("available")
	u.maybeDownloadAutomatically()
}

func (u *updater) snapshot(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	status := u.status
	u.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, status)
}

func (u *updater) download(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.artifact.Size == 0 || (u.status.Phase != "available" && u.status.Phase != "error") {
		httpError(w, http.StatusConflict, "No downloadable update is ready")
		return
	}
	u.beginDownload()
	writeJSON(w, http.StatusAccepted, u.status)
}

func (u *updater) maybeDownloadAutomatically() {
	if u.status.Automatic && u.status.Phase == "available" && u.artifact.Size > 0 && u.ctx.Err() == nil {
		u.beginDownload()
	}
}

func (u *updater) beginDownload() {
	u.status.Phase, u.status.Error, u.status.Downloaded = "downloading", "", 0
	u.notify("downloading")
	go u.stageArtifact(u.status.Available, u.artifact)
}

var versionPrefix = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){0,2}`)

func supportedOS(host, minimum string) bool {
	version := versionPrefix.FindString(host)
	if version == "" {
		return false
	}
	version += strings.Repeat(".0", 2-strings.Count(version, "."))
	return semver.IsValid("v"+version) && semver.Compare("v"+version, "v"+minimum) >= 0
}

func (u *updater) stageArtifact(version string, artifact release.Artifact) {
	ctx, cancel := context.WithTimeout(u.ctx, 10*time.Minute)
	defer cancel()
	stage, err := u.downloadArtifact(ctx, version, artifact, release.GitHubClient())
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.status.Available != version {
		if stage != "" {
			os.Remove(stage)
		}
		u.status.Phase = "available"
		u.notify("available")
		u.maybeDownloadAutomatically()
		return
	}
	if err != nil {
		u.status.Phase = "error"
		u.status.Error = err.Error()
		slog.Warn("update download failed", "version", version, "error", err)
	} else {
		u.stage = stage
		u.status.Phase = "ready"
		if u.status.Automatic && u.ctx.Err() == nil {
			if err := u.queueInstall(); err == nil {
				return
			} else {
				u.status.Error = "Could not start the installer. Check the Cove server log."
				slog.Error("start automatic installer", "error", err)
			}
		}
	}
	u.notify(u.status.Phase)
}

type downloadProgress struct {
	w      io.Writer
	n      int64
	last   time.Time
	report func(int64)
}

func (p *downloadProgress) Write(data []byte) (int, error) {
	n, err := p.w.Write(data)
	p.n += int64(n)
	if time.Since(p.last) >= 250*time.Millisecond {
		p.report(p.n)
		p.last = time.Now()
	}
	return n, err
}

func (u *updater) downloadArtifact(ctx context.Context, version string, a release.Artifact, client *http.Client) (string, error) {
	host, err := hostOSVersion()
	if err != nil || !supportedOS(host, a.MinimumOS) {
		return "", fmt.Errorf("This release requires %s %s or later", a.OS, a.MinimumOS)
	}
	info, err := os.Stat(u.target)
	if err != nil || checkInstallOwner(info) != nil {
		return "", errors.New("Cove must own its executable to install an update")
	}
	f, err := os.CreateTemp(filepath.Dir(u.target), ".cove-download-*")
	if err != nil {
		return "", errors.New("Cannot write to the executable directory")
	}
	ready := false
	defer func() {
		f.Close()
		if !ready {
			os.Remove(f.Name())
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("Could not reach the release download server")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || (resp.ContentLength != -1 && resp.ContentLength != a.Size) {
		return "", errors.New("Release download returned an unexpected status or file size")
	}
	hash := sha256.New()
	progress := &downloadProgress{w: io.MultiWriter(f, hash), report: func(n int64) {
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.status.Available == version {
			u.status.Downloaded = min(n, a.Size)
			u.notify("")
		}
	}}
	n, err := io.Copy(progress, io.LimitReader(resp.Body, a.Size+1))
	if err != nil || n != a.Size {
		return "", errors.New("Release download was interrupted or had an unexpected size")
	}
	u.mu.Lock()
	if u.status.Available == version {
		u.status.Downloaded, u.status.Phase = n, "verifying"
		u.notify("verifying")
	}
	u.mu.Unlock()
	if hex.EncodeToString(hash.Sum(nil)) != a.SHA256 {
		return "", errors.New("Release download failed SHA-256 verification")
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return "", errors.New("Could not save the verified update")
	}
	ready = true
	return f.Name(), nil
}

func (u *updater) installUpdate(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.status.Phase != "ready" || u.stage == "" {
		httpError(w, http.StatusConflict, "No verified update is ready")
		return
	}
	if !release.Newer(u.status.Available, u.status.Installed) {
		httpError(w, http.StatusConflict, "Update must be newer than the installed version")
		return
	}
	if err := u.queueInstall(); err != nil {
		slog.Error("start update installer", "error", err)
		httpError(w, http.StatusServiceUnavailable, "Could not start the installer. Check the Cove server log.")
		return
	}
	writeJSON(w, http.StatusAccepted, u.status)
}

func (u *updater) queueInstall() error {
	pipe, err := startInstall(installJob{
		Stage: u.stage, Target: u.target, Result: u.result, Version: u.status.Available,
		ArtifactSize: u.artifact.Size, SHA256: u.artifact.SHA256, Restart: u.status.Automatic,
	})
	if err != nil {
		return err
	}
	u.stage = ""
	u.status.Phase = "installing"
	u.notify("installing")
	u.install <- pipe
	return nil
}

func (u *updater) cleanup() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stage != "" {
		os.Remove(u.stage)
		u.stage = ""
	}
}

func runBroker(ctx context.Context) error {
	publicKey, err := hex.DecodeString(releasePublicKey)
	if err != nil {
		return err
	}
	b, err := release.NewBroker(releaseRepo, getEnv("COVE_BROKER_STATE", "release-state.json"),
		os.Getenv("COVE_BROKER_TOKEN"), os.Getenv("COVE_GITHUB_TOKEN"), []byte(os.Getenv("COVE_WEBHOOK_SECRET")), publicKey)
	if err != nil {
		return err
	}
	addr := getEnv("COVE_BROKER_ADDR", "127.0.0.1:8090")
	host, _, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("broker must bind a loopback IP behind an HTTPS reverse proxy")
	}
	server := &http.Server{Addr: addr, Handler: b.Handler(ctx), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 35 * time.Second}
	slog.Info("release broker listening", "addr", addr)
	served := make(chan error, 1)
	go func() { served <- server.ListenAndServe() }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func secureUpdateTransport(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	local := net.ParseIP(host).IsLoopback()
	hostname := (&url.URL{Host: r.Host}).Hostname()
	loopbackOrigin := hostname == "localhost" || net.ParseIP(hostname).IsLoopback()
	return r.TLS != nil || (local && (loopbackOrigin || r.Header.Get("X-Forwarded-Proto") == "https"))
}
