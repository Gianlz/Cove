// Package update makes the cove binary keep itself current: on start it asks
// GitHub Releases for the newest version, and if there is one it downloads it,
// replaces the running executable and starts the new one. It has no
// configuration and every failure is non-fatal: the current version just keeps
// running.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Version is the release this binary was built from ("vX.Y.Z"), injected with
// -ldflags "-X cove/internal/update.Version=...". Anything else is a dev build
// and never updates itself.
var Version = "dev"

// baseURL is the GitHub releases page. It is a variable only so tests and
// local end-to-end checks can build against a fake release host; users cannot
// change it.
var baseURL = "https://github.com/Gianlz/Cove/releases"

const maxBinary = 200 << 20 // refuse absurdly large downloads

var versionRe = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// Run checks for a newer release and, when found, replaces the running binary
// and re-executes it (it then does not return). On any problem it logs one
// line and returns, so the current version starts normally.
func Run() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	cleanupOld(exe)
	removeStale(filepath.Dir(exe))
	if err := run(exe, Version, runtime.GOOS, runtime.GOARCH, restart); err != nil {
		log.Printf("update skipped: %v", err)
	}
}

// removeStale deletes download leftovers from an update that was interrupted
// (Ctrl-C, power loss). Files younger than a few minutes are left alone: they
// may belong to another cove instance that is downloading right now.
func removeStale(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, ".cove-update-*"))
	for _, m := range matches {
		if info, err := os.Stat(m); err == nil && time.Since(info.ModTime()) > 5*time.Minute {
			os.Remove(m)
		}
	}
}

// run is Run with its inputs injected for tests.
func run(exe, current, goos, goarch string, relaunch func(exe string) error) error {
	if !versionRe.MatchString(current) {
		return nil // dev build
	}
	asset := assetName(goos, goarch)
	if asset == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tag, err := latestTag(ctx)
	if err != nil {
		return err
	}
	if !newer(tag, current) {
		return nil
	}
	sums, err := fetch(ctx, baseURL+"/download/"+tag+"/SHA256SUMS", 1<<20)
	if err != nil {
		return err
	}
	want := checksumFor(string(sums), asset)
	if want == "" {
		return fmt.Errorf("%s has no checksum for %s", tag, asset)
	}
	fmt.Fprintf(os.Stderr, "updating cove %s -> %s ...\n", current, tag)
	if err := install(exe, tag, asset, want); err != nil {
		return err
	}
	return relaunch(exe) // only returns on failure
}

// assetName is the release file for a platform, "" when unsupported.
func assetName(goos, goarch string) string {
	switch {
	case goos == "windows" && goarch == "amd64":
		return "cove.exe"
	case (goos == "linux" || goos == "darwin") && (goarch == "amd64" || goarch == "arm64"):
		return "cove-" + goos + "-" + goarch
	}
	return ""
}

// latestTag follows GitHub's "latest release" redirect one hop and reads the
// tag out of its target (…/download/vX.Y.Z/SHA256SUMS). That avoids the API.
func latestTag(ctx context.Context) (string, error) {
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/latest/download/SHA256SUMS", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "cove/"+Version)
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	loc, err := res.Location()
	if err != nil {
		return "", fmt.Errorf("no latest release (status %d)", res.StatusCode)
	}
	return tagFromPath(loc.Path)
}

func tagFromPath(p string) (string, error) {
	if path.Base(p) != "SHA256SUMS" || path.Base(path.Dir(path.Dir(p))) != "download" {
		return "", fmt.Errorf("unexpected release location %q", p)
	}
	tag := path.Base(path.Dir(p))
	if !versionRe.MatchString(tag) {
		return "", fmt.Errorf("latest release %q is not a plain version", tag)
	}
	return tag, nil
}

// newer reports whether version a is strictly greater than b (both vX.Y.Z).
func newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parts(v string) [3]int {
	var out [3]int
	if m := versionRe.FindStringSubmatch(v); m != nil {
		for i := range out {
			out[i], _ = strconv.Atoi(m[i+1])
		}
	}
	return out
}

// checksumFor finds the sha256 of a file in `sha256sum` output.
func checksumFor(sums, name string) string {
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

func fetch(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cove/"+Version)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", redact(rawURL), res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, limit))
}

func redact(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host + u.Path
	}
	return raw
}

// install downloads the release asset next to exe (same filesystem, so the
// final rename is atomic), verifies it, and swaps it in for exe.
func install(exe, tag, asset, wantSum string) error {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".cove-update-*"+ext)
	if err != nil {
		return fmt.Errorf("install directory not writable: %w", err)
	}
	tmpPath := tmp.Name()
	done := false
	defer func() {
		tmp.Close()
		if !done {
			os.Remove(tmpPath)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/download/"+tag+"/"+asset, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "cove/"+Version)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", asset, res.StatusCode)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(res.Body, maxBinary+1))
	if err != nil {
		return err
	}
	if n > maxBinary {
		return errors.New("download too large")
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != wantSum {
		return errors.New("checksum mismatch")
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}

	// the new file must run and call itself exactly the version we expect
	vctx, vcancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer vcancel()
	out, err := exec.CommandContext(vctx, tmpPath, "--version").Output()
	if err != nil {
		return fmt.Errorf("new binary does not run: %w", err)
	}
	if strings.TrimSpace(string(out)) != tag {
		return fmt.Errorf("new binary reports %q, expected %s", strings.TrimSpace(string(out)), tag)
	}

	if err := swap(exe, tmpPath); err != nil {
		return err
	}
	done = true
	return nil
}
