package node

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/fstest"

	"cove/internal/ids"
)

func TestSniffMIME(t *testing.T) {
	ftyp := func(brand string) string { return "\x00\x00\x00\x14ftyp" + brand + "\x00\x00\x00\x00" + brand }
	for _, tc := range []struct{ name, head, want string }{
		{"gif", "GIF89a", "image/gif"},
		{"webp", "RIFF\x00\x00\x00\x00WEBPVP8 ", "image/webp"},
		{"avif", ftyp("avif"), "image/avif"},
		{"mp4 isom", ftyp("isom"), "video/mp4"},
		{"mp4 iso5", ftyp("iso5"), "video/mp4"},
		{"mp4 mp42", ftyp("mp42"), "video/mp4"},
		{"mov", ftyp("qt  "), "video/quicktime"},
		{"m4a", ftyp("M4A "), "audio/mp4"},
		{"heic is not video", ftyp("heic"), "application/octet-stream"},
		{"webm", "\x1a\x45\xdf\xa3", "video/webm"},
		{"mp3 with tag", "ID3\x04", "audio/mpeg"},
		{"mp3 without tag", "\xff\xfb\x90\x64\x00\x00", "audio/mpeg"},
		{"aac", "\xff\xf1\x50\x80\x00\x00", "audio/aac"},
		{"flac", "fLaC\x00\x00\x00\x22", "audio/flac"},
		{"opus", "OggS\x00\x02\x00\x00OpusHead", "audio/ogg"},
		{"theora", "OggS\x00\x02\x00\x00\x80theora", "video/ogg"},
		{"pdf", "%PDF-1.7", "application/pdf"},
		{"jpeg", "\xff\xd8\xff\xe0", "image/jpeg"},
		{"utf-16 text", "\xff\xfeh\x00i\x00", "text/plain; charset=utf-16le"},
		{"binary", "\x00\x01\x02\x03", "application/octet-stream"},
		{"empty", "", "text/plain; charset=utf-8"},
	} {
		if got := sniffMIME([]byte(tc.head)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Media is served for playback with working seeks; anything that could run
// script on our origin stays a download.
func TestServeBlobInline(t *testing.T) {
	n := newTestNode(t, "alice")
	mux := n.Mux(fstest.MapFS{})
	get := func(content []byte, query, rng string) *httptest.ResponseRecorder {
		t.Helper()
		id := ids.RandomHex(16)
		if err := os.WriteFile(n.blobPath(id), content, 0o600); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, "/blobs/"+id+query, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}

	mp4 := []byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isomvideo data")
	res := get(mp4, "", "bytes=20-24")
	if res.Code != http.StatusPartialContent || res.Header().Get("Content-Type") != "video/mp4" ||
		res.Header().Get("Content-Disposition") != "" || !bytes.Equal(res.Body.Bytes(), mp4[20:25]) {
		t.Fatalf("mp4 seek: status %d, headers %v, body %q", res.Code, res.Header(), res.Body.Bytes())
	}
	if res := get(mp4, "?name=clip.mp4", ""); res.Header().Get("Content-Disposition") != "attachment; filename=clip.mp4" {
		t.Fatalf("mp4 download: headers %v", res.Header())
	}

	for _, active := range []string{
		"<!DOCTYPE html><script>alert(1)</script>",
		`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`,
		`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`,
	} {
		h := get([]byte(active), "", "").Header()
		if h.Get("Content-Type") != "application/octet-stream" || h.Get("Content-Disposition") != "attachment; filename=download" ||
			h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%q must be a download, got headers %v", active, h)
		}
	}
}
