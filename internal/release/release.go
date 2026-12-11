package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	MaxMetadata = 256 << 10
	MaxArtifact = 256 << 20
	SignedFile  = "manifest.signed.json"
)

var (
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	commitPattern     = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

type Artifact struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Filename  string `json:"filename"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	MinimumOS string `json:"minimum_os"`
}

type Manifest struct {
	Version   string     `json:"version"`
	Tag       string     `json:"tag"`
	Channel   string     `json:"channel"`
	Timestamp time.Time  `json:"timestamp"`
	Commit    string     `json:"commit"`
	Artifacts []Artifact `json:"artifacts"`
}

type Envelope struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
}

type Event struct {
	Type      string `json:"type"`
	Version   string `json:"version,omitempty"`
	Channel   string `json:"channel,omitempty"`
	ReleaseID int64  `json:"release_id,omitempty"`
}

func Channel(tag string) string {
	if !semver.IsValid(tag) || semver.Canonical(tag) != tag {
		return ""
	}
	if semver.Prerelease(tag) != "" {
		return "prerelease"
	}
	return "stable"
}

func Newer(version, installed string) bool {
	return Channel("v"+version) != "" && semver.Compare("v"+version, "v"+installed) > 0
}

func PlatformArch(goarch string) string {
	if goarch == "amd64" {
		return "x86_64"
	}
	return goarch
}

func MinimumOS(os, arch string) string {
	switch os + "/" + arch {
	case "linux/x86_64":
		return "3.2.0"
	case "linux/arm64":
		return "4.19.0"
	case "windows/x86_64":
		return "10.0.17763"
	case "windows/arm64":
		return "10.0.22000"
	case "darwin/x86_64":
		return "13.0.0"
	case "darwin/arm64":
		return "13.0.0"
	default:
		return ""
	}
}

func Filename(os, arch string) string {
	name := "cove-" + os + "-" + arch
	if os == "windows" {
		name += ".exe"
	}
	return name
}

func AssetURL(repo, tag, filename string) string {
	return "https://github.com/" + repo + "/releases/download/" + tag + "/" + filename
}

func ValidRepo(repo string) bool {
	if !repositoryPattern.MatchString(repo) {
		return false
	}
	owner, name, _ := strings.Cut(repo, "/")
	return owner != "." && owner != ".." && name != "." && name != ".."
}

func (m Manifest) Validate(repo string) error {
	if !ValidRepo(repo) || m.Tag != "v"+m.Version || Channel(m.Tag) == "" || m.Channel != Channel(m.Tag) ||
		!commitPattern.MatchString(m.Commit) || m.Timestamp.IsZero() || len(m.Artifacts) == 0 {
		return errors.New("invalid release metadata")
	}
	seen := map[string]bool{}
	for _, a := range m.Artifacts {
		minimum := MinimumOS(a.OS, a.Arch)
		hash, err := hex.DecodeString(a.SHA256)
		if minimum == "" || Channel("v"+a.MinimumOS) != "stable" || semver.Compare("v"+a.MinimumOS, "v"+minimum) < 0 || a.Filename != Filename(a.OS, a.Arch) ||
			a.URL != AssetURL(repo, m.Tag, a.Filename) || a.Size <= 0 || a.Size > MaxArtifact ||
			err != nil || len(hash) != sha256.Size || a.SHA256 != hex.EncodeToString(hash) || seen[a.Filename] {
			return fmt.Errorf("invalid or duplicate release artifact %q", a.Filename)
		}
		seen[a.Filename] = true
	}
	return nil
}

func Verify(data []byte, key ed25519.PublicKey, repo string) (Manifest, error) {
	var envelope Envelope
	var manifest Manifest
	if len(data) > MaxMetadata || len(key) != ed25519.PublicKeySize ||
		json.Unmarshal(data, &envelope) != nil || !ed25519.Verify(key, envelope.Manifest, envelope.Signature) {
		return manifest, errors.New("invalid release signature")
	}
	if err := json.Unmarshal(envelope.Manifest, &manifest); err != nil {
		return manifest, err
	}
	return manifest, manifest.Validate(repo)
}

func (m Manifest) Select(os, arch string) (Artifact, error) {
	for _, a := range m.Artifacts {
		if a.OS == os && a.Arch == arch {
			return a, nil
		}
	}
	return Artifact{}, fmt.Errorf("no release artifact for %s/%s", os, arch)
}

func ReadLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("response exceeds size limit")
	}
	return data, err
}

// GitHub assets may redirect to GitHub's download CDN.
func GitHubClient() *http.Client {
	return &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 4 || r.URL.Scheme != "https" || r.URL.User != nil {
			return errors.New("untrusted GitHub redirect")
		}
		switch r.URL.Host {
		case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			if via[0].URL.Host == "github.com" {
				return nil
			}
		}
		return errors.New("untrusted GitHub redirect")
	}}
}
