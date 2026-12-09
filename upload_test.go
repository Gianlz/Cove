package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestUploadAndServe(t *testing.T) {
	app, srv := newTestApp(t)
	token, _ := registerUser(t, app, srv, "alice")

	// real PNG magic bytes
	png := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, make([]byte, 200)...)
	up := uploadFile(t, srv, token, "photo.png", png)
	if up["mime"] != "image/png" {
		t.Fatalf("sniffed mime = %v, want image/png", up["mime"])
	}
	if up["name"] != "photo.png" || up["size"] != float64(len(png)) {
		t.Fatalf("upload info wrong: %v", up)
	}

	// images serve inline
	res, err := http.Get(srv.URL + up["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("serve upload: %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("image content-type = %q", ct)
	}
	body, _ := io.ReadAll(res.Body)
	if len(body) != len(png) {
		t.Fatalf("served %d bytes, want %d", len(body), len(png))
	}

	// HTML must never serve inline (XSS via uploaded file)
	html := uploadFile(t, srv, token, "page.html", []byte("<html><script>alert(1)</script></html>"))
	res2, err := http.Get(srv.URL + html["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if ct := res2.Header.Get("Content-Type"); strings.HasPrefix(ct, "text/html") {
		t.Fatal("HTML served inline — XSS risk")
	}
	if cd := res2.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Fatalf("HTML should force attachment, got %q", cd)
	}
	if res2.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}

	// path traversal in URL must not escape the uploads dir
	res3, err := http.Get(srv.URL + "/uploads/..%2Fcove.db")
	if err != nil {
		t.Fatal(err)
	}
	res3.Body.Close()
	if res3.StatusCode == http.StatusOK {
		t.Fatal("path traversal served a file")
	}

	// upload requires auth
	req, _ := http.NewRequest("POST", srv.URL+"/api/upload", strings.NewReader(""))
	res4, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res4.Body.Close()
	if res4.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upload: want 401, got %d", res4.StatusCode)
	}
}
