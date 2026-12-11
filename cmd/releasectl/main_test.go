package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"cove/internal/release"
)

func TestReleasePackaging(t *testing.T) {
	dir := t.TempDir()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RELEASE_MACOS", "true")
	t.Setenv("COVE_SIGNING_SEED", hex.EncodeToString(private.Seed()))
	t.Setenv("COVE_RELEASE_PUBLIC_KEY", hex.EncodeToString(public))
	t.Setenv("GITHUB_REF_NAME", "v1.2.3-rc.1")
	t.Setenv("GITHUB_REPOSITORY", "owner/project")
	t.Setenv("RELEASE_COMMIT", "1234567890123456789012345678901234567890")
	for _, osName := range []string{"linux", "darwin", "windows"} {
		for _, arch := range []string{"x86_64", "arm64"} {
			filename := release.Filename(osName, arch)
			if err := os.WriteFile(filepath.Join(dir, filename), []byte(filename), 0755); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := manifest(dir); err != nil {
		t.Fatal(err)
	}
	signed, err := os.ReadFile(filepath.Join(dir, release.SignedFile))
	if err != nil {
		t.Fatal(err)
	}
	m, err := release.Verify(signed, public, "owner/project")
	if err != nil || len(m.Artifacts) != 6 || m.Channel != "prerelease" {
		t.Fatalf("release manifest: %+v, %v", m, err)
	}
	var envelope release.Envelope
	if err := json.Unmarshal(signed, &envelope); err != nil {
		t.Fatal(err)
	}
	plain, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil || !bytes.Equal(plain, envelope.Manifest) {
		t.Fatal("published manifest differs from the signed manifest")
	}
	checksums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range m.Artifacts {
		if !bytes.Contains(checksums, []byte(a.SHA256+"  "+a.Filename+"\n")) {
			t.Fatalf("missing SHA-256 sum for %s", a.Filename)
		}
	}
}
