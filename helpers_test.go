package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestApp(t *testing.T) (*App, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	uploadsDir := filepath.Join(dir, "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"general", "random"} {
		if err := db.seedChannel(name); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{
		db:         db,
		uploadsDir: uploadsDir,
		limiter:    newRateLimiter(1000, time.Minute),
		invite:     "test-invite",
	}
	app.hub = newHub(db)
	app.croc = newCrocManager("croc", uploadsDir, app.hub.broadcastTransfer)
	app.hub.croc = app.croc

	srv := httptest.NewServer(newMux(app))
	t.Cleanup(func() {
		srv.Close()
		db.Close()
	})
	return app, srv
}

func apiCall(t *testing.T, srv *httptest.Server, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	var ctype string
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
		ctype = "application/json"
	}
	req, err := http.NewRequest(method, srv.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func registerUser(t *testing.T, app *App, srv *httptest.Server, username string) (string, int64) {
	t.Helper()
	code, body := apiCall(t, srv, "POST", "/api/register", "", map[string]any{
		"username": username,
		"password": "password123",
		"invite":   app.invite,
	})
	if code != http.StatusOK {
		t.Fatalf("register %s: status %d body %v", username, code, body)
	}
	user := body["user"].(map[string]any)
	return body["token"].(string), int64(user["id"].(float64))
}

// uploadFile posts a multipart file and returns the decoded upload info.
func uploadFile(t *testing.T, srv *httptest.Server, token, filename string, content []byte) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(content)
	mw.Close()

	req, err := http.NewRequest("POST", srv.URL+"/api/upload", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("upload: status %d body %s", res.StatusCode, b)
	}
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return out
}

func fetchJSON(t *testing.T, srv *httptest.Server, method, path, token string) (int, any) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}
