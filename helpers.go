package main

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
)

const maxBodyLen = 2000

var channelNameRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)
var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_]{2,20}$`)

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func jsonDecode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
