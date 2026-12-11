package main

import (
	"net/http"
	"strings"

	"cove/internal/release"
)

var (
	buildTag         = "v0.0.0-dev"
	buildCommit      = ""
	buildTimestamp   = ""
	releaseRepo      = ""
	releasePublicKey = ""
)

func versionAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"version":         strings.TrimPrefix(buildTag, "v"),
		"channel":         release.Channel(buildTag),
		"commit":          buildCommit,
		"build_timestamp": buildTimestamp,
	})
}
