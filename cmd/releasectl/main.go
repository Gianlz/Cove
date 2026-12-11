package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"cove/internal/release"
)

func main() {
	var err error
	if len(os.Args) == 3 && os.Args[1] == "channel" {
		channel := release.Channel(os.Args[2])
		if channel == "" {
			log.Fatal("expected a canonical version tag such as v1.2.3 or v1.2.3-rc.1")
		}
		fmt.Println(channel)
	} else if len(os.Args) == 3 && os.Args[1] == "manifest" {
		err = manifest(os.Args[2])
	} else if len(os.Args) == 3 && os.Args[1] == "notify" {
		err = notify(os.Args[2])
	} else {
		err = errors.New("usage: releasectl channel <tag> | manifest <artifact-directory> | notify <release-id>")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func manifest(dir string) error {
	seed, err := hex.DecodeString(os.Getenv("COVE_SIGNING_SEED"))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("COVE_SIGNING_SEED must be a hex Ed25519 seed")
	}
	key := ed25519.NewKeyFromSeed(seed)
	if hex.EncodeToString(key.Public().(ed25519.PublicKey)) != os.Getenv("COVE_RELEASE_PUBLIC_KEY") {
		return errors.New("signing seed does not match release public key")
	}
	tag := os.Getenv("GITHUB_REF_NAME")
	repo := os.Getenv("GITHUB_REPOSITORY")
	m := release.Manifest{
		Tag: tag, Version: strings.TrimPrefix(tag, "v"), Commit: os.Getenv("RELEASE_COMMIT"),
		Channel: release.Channel(tag), Timestamp: time.Now().UTC(),
	}
	var checksums strings.Builder
	platforms := []string{"linux", "windows"}
	if os.Getenv("RELEASE_MACOS") == "true" {
		platforms = append(platforms, "darwin")
	}
	for _, osName := range platforms {
		for _, arch := range []string{"x86_64", "arm64"} {
			name := release.Filename(osName, arch)
			f, err := os.Open(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			hash := sha256.New()
			size, err := io.Copy(hash, io.LimitReader(f, release.MaxArtifact+1))
			closeErr := f.Close()
			if err := errors.Join(err, closeErr); err != nil {
				return err
			}
			sum := hex.EncodeToString(hash.Sum(nil))
			fmt.Fprintf(&checksums, "%s  %s\n", sum, name)
			m.Artifacts = append(m.Artifacts, release.Artifact{
				OS: osName, Arch: arch, Filename: name, URL: release.AssetURL(repo, tag, name),
				SHA256: sum, Size: size, MinimumOS: release.MinimumOS(osName, arch),
			})
		}
	}
	if err := m.Validate(repo); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	signed, err := json.Marshal(release.Envelope{Manifest: data, Signature: ed25519.Sign(key, data)})
	if err != nil {
		return err
	}
	for name, content := range map[string][]byte{
		"manifest.json": data, release.SignedFile: signed, "SHA256SUMS": []byte(checksums.String()),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0644); err != nil {
			return err
		}
	}
	return nil
}

func notify(id string) error {
	broker, err := release.BrokerURL(os.Getenv("COVE_BROKER_URL"))
	if err != nil {
		return err
	}
	secret := []byte(os.Getenv("COVE_WEBHOOK_SECRET"))
	releaseID, err := strconv.ParseInt(id, 10, 64)
	tag := os.Getenv("GITHUB_REF_NAME")
	if err != nil || releaseID <= 0 || len(secret) < 32 || release.Channel(tag) == "" {
		return errors.New("missing publication metadata or webhook secret")
	}
	body, err := json.Marshal(release.Publication{Tag: tag, ReleaseID: releaseID})
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(1<<attempt) * time.Second)
		}
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		req, err := http.NewRequest(http.MethodPost, broker.JoinPath("publish").String(), bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Cove-Timestamp", stamp)
		req.Header.Set("X-Cove-Signature", release.WebhookMAC(secret, stamp, body))
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("webhook attempt failed: %v", err)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return nil
		}
		if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return fmt.Errorf("webhook returned %d", resp.StatusCode)
		}
		log.Printf("webhook returned %d", resp.StatusCode)
	}
	return errors.New("release published, but broker notification failed")
}
