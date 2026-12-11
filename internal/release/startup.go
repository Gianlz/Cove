package release

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"
)

type releaseListing struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func newestListedTag(list []releaseListing, channel, installedTag string) string {
	tag := installedTag
	for _, entry := range list {
		if entry.Draft || Channel(entry.Tag) != channel || entry.Prerelease != (channel == "prerelease") {
			continue
		}
		if Newer(entry.Tag[1:], tag[1:]) {
			tag = entry.Tag
		}
	}
	if tag == installedTag {
		return ""
	}
	return tag
}

// CheckAtStartup performs a single lookup when no notification broker is configured.
func CheckAtStartup(ctx context.Context, repo, channel, installedTag string, key ed25519.PublicKey) (Manifest, error) {
	if !ValidRepo(repo) || Channel(installedTag) == "" || (channel != "stable" && channel != "prerelease") {
		return Manifest{}, errors.New("invalid startup update configuration")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := GitHubClient()
	data, err := getGitHub(ctx, client, "https://api.github.com/repos/"+repo+"/releases?per_page=100", "", 8<<20)
	if err != nil {
		return Manifest{}, err
	}
	var list []releaseListing
	if err := json.Unmarshal(data, &list); err != nil {
		return Manifest{}, err
	}
	tag := newestListedTag(list, channel, installedTag)
	if tag == "" {
		return Manifest{}, nil
	}
	data, err = getGitHub(ctx, client, AssetURL(repo, tag, SignedFile), "", MaxMetadata)
	if err != nil {
		return Manifest{}, err
	}
	m, err := Verify(data, key, repo)
	if err != nil {
		return Manifest{}, err
	}
	if m.Tag != tag || m.Channel != channel {
		return Manifest{}, errors.New("signed manifest disagrees with the GitHub release listing")
	}
	return m, nil
}
