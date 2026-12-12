package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

const asset = "cove-linux-amd64"

// fakeScript is a stand-in "binary": it prints the version it claims.
func fakeScript(version string) []byte {
	return []byte("#!/bin/sh\necho " + version + "\n")
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

type release struct {
	tag     string
	binary  []byte // served asset
	sumOf   []byte // bytes the SHA256SUMS line is computed from
	hits    atomic.Int32
	missing bool // latest redirect answers 404
}

func (r *release) serve(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/SHA256SUMS", func(w http.ResponseWriter, req *http.Request) {
		r.hits.Add(1)
		if r.missing {
			http.NotFound(w, req)
			return
		}
		http.Redirect(w, req, "/download/"+r.tag+"/SHA256SUMS", http.StatusFound)
	})
	mux.HandleFunc("/download/"+r.tag+"/SHA256SUMS", func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprintf(w, "%s  %s\n%s  other-file\n", sum(r.sumOf), asset, sum([]byte("x")))
	})
	mux.HandleFunc("/download/"+r.tag+"/"+asset, func(w http.ResponseWriter, req *http.Request) { w.Write(r.binary) })
	srv := httptest.NewServer(mux)
	old := baseURL
	baseURL = srv.URL
	t.Cleanup(func() { srv.Close(); baseURL = old })
}

func setup(t *testing.T, current string) (exe string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake shell-script binaries")
	}
	exe = filepath.Join(t.TempDir(), "cove")
	if err := os.WriteFile(exe, fakeScript(current), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpdatesToNewerRelease(t *testing.T) {
	exe := setup(t, "v0.1.0")
	bin := fakeScript("v0.2.0")
	(&release{tag: "v0.2.0", binary: bin, sumOf: bin}).serve(t)
	var relaunched string
	if err := run(exe, "v0.1.0", "linux", "amd64", func(p string) error { relaunched = p; return nil }); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != string(bin) {
		t.Fatal("executable was not replaced")
	}
	if relaunched != exe {
		t.Fatalf("relaunched %q, want %q", relaunched, exe)
	}
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 1 {
		t.Fatalf("leftover files next to the binary: %v", entries)
	}
}

func unchanged(t *testing.T, exe, current string, wantErr bool, relaunched *bool) {
	t.Helper()
	if read(t, exe) != string(fakeScript(current)) {
		t.Fatal("executable was modified")
	}
	if *relaunched {
		t.Fatal("must not relaunch")
	}
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

func try(t *testing.T, exe, current string) (error, *bool) {
	relaunched := new(bool)
	err := run(exe, current, "linux", "amd64", func(string) error { *relaunched = true; return nil })
	return err, relaunched
}

func TestSameOrOlderReleaseIsIgnored(t *testing.T) {
	for _, tag := range []string{"v0.1.0", "v0.0.9"} {
		exe := setup(t, "v0.1.0")
		bin := fakeScript(tag)
		(&release{tag: tag, binary: bin, sumOf: bin}).serve(t)
		err, rl := try(t, exe, "v0.1.0")
		if err != nil {
			t.Fatal(err)
		}
		unchanged(t, exe, "v0.1.0", false, rl)
	}
}

func TestChecksumMismatchIsRejected(t *testing.T) {
	exe := setup(t, "v0.1.0")
	(&release{tag: "v0.2.0", binary: fakeScript("v0.2.0"), sumOf: []byte("something else")}).serve(t)
	err, rl := try(t, exe, "v0.1.0")
	if err == nil {
		t.Fatal("expected an error")
	}
	unchanged(t, exe, "v0.1.0", true, rl)
}

func TestBinaryThatLiesAboutItsVersionIsRejected(t *testing.T) {
	exe := setup(t, "v0.1.0")
	bin := fakeScript("v0.1.5") // hash is fine, but it is not the tagged version
	(&release{tag: "v0.2.0", binary: bin, sumOf: bin}).serve(t)
	err, rl := try(t, exe, "v0.1.0")
	if err == nil {
		t.Fatal("expected an error")
	}
	unchanged(t, exe, "v0.1.0", true, rl)
}

func TestBinaryThatDoesNotRunIsRejected(t *testing.T) {
	exe := setup(t, "v0.1.0")
	bin := []byte("not an executable")
	(&release{tag: "v0.2.0", binary: bin, sumOf: bin}).serve(t)
	err, rl := try(t, exe, "v0.1.0")
	if err == nil {
		t.Fatal("expected an error")
	}
	unchanged(t, exe, "v0.1.0", true, rl)
}

func TestDevBuildNeverUpdatesOrCallsOut(t *testing.T) {
	exe := setup(t, "dev")
	r := &release{tag: "v9.9.9", binary: fakeScript("v9.9.9"), sumOf: fakeScript("v9.9.9")}
	r.serve(t)
	for _, v := range []string{"dev", "v0.2.0-3-gabc123", "v0.2.0-dirty", ""} {
		err, rl := try(t, exe, v)
		if err != nil {
			t.Fatal(err)
		}
		unchanged(t, exe, "dev", false, rl)
	}
	if r.hits.Load() != 0 {
		t.Fatal("dev build contacted the release host")
	}
}

func TestUnwritableDirectoryIsSkipped(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	exe := setup(t, "v0.1.0")
	bin := fakeScript("v0.2.0")
	(&release{tag: "v0.2.0", binary: bin, sumOf: bin}).serve(t)
	dir := filepath.Dir(exe)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	err, rl := try(t, exe, "v0.1.0")
	if err == nil {
		t.Fatal("expected an error")
	}
	if read(t, exe) != string(fakeScript("v0.1.0")) || *rl {
		t.Fatal("changed despite unwritable directory")
	}
}

func TestOfflineAndNoReleaseAreHarmless(t *testing.T) {
	exe := setup(t, "v0.1.0")
	r := &release{tag: "v0.2.0", missing: true}
	r.serve(t)
	err, rl := try(t, exe, "v0.1.0")
	if err == nil {
		t.Fatal("expected an error for a missing release")
	}
	unchanged(t, exe, "v0.1.0", true, rl)

	baseURL = "http://127.0.0.1:1" // nothing listens
	err, rl = try(t, exe, "v0.1.0")
	if err == nil {
		t.Fatal("expected a network error")
	}
	unchanged(t, exe, "v0.1.0", true, rl)
}

func TestUnsupportedPlatformDoesNothing(t *testing.T) {
	exe := setup(t, "v0.1.0")
	r := &release{tag: "v0.2.0", binary: fakeScript("v0.2.0"), sumOf: fakeScript("v0.2.0")}
	r.serve(t)
	if err := run(exe, "v0.1.0", "plan9", "386", func(string) error { t.Fatal("relaunched"); return nil }); err != nil {
		t.Fatal(err)
	}
	if r.hits.Load() != 0 {
		t.Fatal("contacted the host on an unsupported platform")
	}
}

func TestNewerComparesNumerically(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.10.0", "v0.9.0", true},
		{"v1.0.0", "v0.99.99", true},
		{"v0.2.1", "v0.2.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.1.9", "v0.2.0", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestTagFromRedirectIsValidated(t *testing.T) {
	good := "/Gianlz/Cove/releases/download/v0.2.1/SHA256SUMS"
	if tag, err := tagFromPath(good); err != nil || tag != "v0.2.1" {
		t.Fatalf("%q %v", tag, err)
	}
	for _, bad := range []string{
		"/Gianlz/Cove/releases/download/v0.2.1-rc1/SHA256SUMS",
		"/Gianlz/Cove/releases/download/latest/SHA256SUMS",
		"/Gianlz/Cove/releases/tag/v0.2.1",
		"/x/SHA256SUMS",
	} {
		if _, err := tagFromPath(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestAssetNames(t *testing.T) {
	want := map[[2]string]string{
		{"linux", "amd64"}: "cove-linux-amd64", {"linux", "arm64"}: "cove-linux-arm64",
		{"darwin", "amd64"}: "cove-darwin-amd64", {"darwin", "arm64"}: "cove-darwin-arm64",
		{"windows", "amd64"}: "cove.exe", {"windows", "arm64"}: "", {"freebsd", "amd64"}: "",
	}
	for k, v := range want {
		if got := assetName(k[0], k[1]); got != v {
			t.Errorf("assetName(%v) = %q, want %q", k, got, v)
		}
	}
}

func TestChecksumLineParsing(t *testing.T) {
	sums := "ABC123  cove-linux-amd64\nff00 *cove.exe\nbad line\n"
	if got := checksumFor(sums, "cove-linux-amd64"); got != "abc123" {
		t.Errorf("got %q", got)
	}
	if got := checksumFor(sums, "cove.exe"); got != "ff00" {
		t.Errorf("binary-marked line: got %q", got)
	}
	if got := checksumFor(sums, "missing"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestRemoveStaleOnlyDeletesOldTempFiles(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, ".cove-update-111")
	fresh := filepath.Join(dir, ".cove-update-222")
	other := filepath.Join(dir, "keep.txt")
	for _, p := range []string{old, fresh, other} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-time.Hour)
	os.Chtimes(old, past, past)
	removeStale(dir)
	if _, err := os.Stat(old); err == nil {
		t.Error("stale temp file survived")
	}
	for _, p := range []string{fresh, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", filepath.Base(p))
		}
	}
}
