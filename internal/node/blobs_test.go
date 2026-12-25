package node

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"cove/internal/ids"
	"cove/internal/store"
)

func TestPeerAttachment(t *testing.T) {
	sender := newTestNode(t, "alice")
	recipient := newTestNode(t, "bob")
	id := ids.RandomHex(16)
	image := []byte("\x89PNG\r\n\x1a\nimage data")
	if err := os.WriteFile(sender.blobPath(id), image, 0o600); err != nil {
		t.Fatal(err)
	}
	msg := store.Message{
		ID: ids.New(), ChannelID: "shared", SenderID: sender.userID,
		Kind: "image", Blob: &store.BlobInfo{ID: id, Size: int64(len(image)), Origin: sender.userID},
	}
	for _, n := range []*testNode{sender, recipient} {
		if _, err := n.db.InsertMessage(msg); err != nil {
			t.Fatal(err)
		}
	}
	mux := recipient.Mux(fstest.MapFS{})
	path := "/attachments/" + msg.ID + "/" + id
	get := func(url string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}

	if res := get(path, nil); res.Code != http.StatusServiceUnavailable {
		t.Fatalf("sender offline: status %d, want 503", res.Code)
	}

	linkNodes(t, sender, recipient)

	res := get(path, nil)
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/png" ||
		!bytes.Equal(res.Body.Bytes(), image) {
		t.Fatalf("image: status %d, headers %v, body %q", res.Code, res.Header(), res.Body.Bytes())
	}

	res = get(path+"?name=photo.png", map[string]string{"Range": "bytes=0-7"})
	if res.Code != http.StatusPartialContent || res.Header().Get("Content-Disposition") != "attachment; filename=photo.png" ||
		!bytes.Equal(res.Body.Bytes(), image[:8]) {
		t.Fatalf("download: status %d, headers %v, body %q", res.Code, res.Header(), res.Body.Bytes())
	}

	// resume from an offset (what a browser does after a failed download)
	res = get(path+"?name=photo.png", map[string]string{"Range": "bytes=8-"})
	if res.Code != http.StatusPartialContent || !bytes.Equal(res.Body.Bytes(), image[8:]) {
		t.Fatalf("resume: status %d, body %q", res.Code, res.Body.Bytes())
	}

	// the sender deleted the file: say so instead of failing opaquely
	os.Remove(sender.blobPath(id))
	if res := get(path, nil); res.Code != http.StatusNotFound {
		t.Fatalf("file gone: status %d, want 404", res.Code)
	}
}

// Players fetch a file in many small ranges. Each one is a QUIC stream, and a
// stream the sender never lets go of counts against the link's limit (100)
// forever: past it no attachment loads until the friends reconnect.
func TestPeerAttachmentReleasesStreams(t *testing.T) {
	sender := newTestNode(t, "alice")
	recipient := newTestNode(t, "bob")
	id := ids.RandomHex(16)
	video := append([]byte("\x00\x00\x00\x14ftypisom\x00\x00\x00\x00isom"), bytes.Repeat([]byte("x"), 1<<20)...)
	if err := os.WriteFile(sender.blobPath(id), video, 0o600); err != nil {
		t.Fatal(err)
	}
	msg := store.Message{
		ID: ids.New(), ChannelID: "shared", SenderID: sender.userID,
		Kind: "file", Blob: &store.BlobInfo{ID: id, Size: int64(len(video)), Origin: sender.userID},
	}
	for _, n := range []*testNode{sender, recipient} {
		if _, err := n.db.InsertMessage(msg); err != nil {
			t.Fatal(err)
		}
	}
	linkNodes(t, sender, recipient)
	mux := recipient.Mux(fstest.MapFS{})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for i := range 150 {
		// a short range leaves the rest of the stream unread, like a seek does
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/attachments/"+msg.ID+"/"+id, nil)
		req.Header.Set("Range", "bytes=1000-1009")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != http.StatusPartialContent || !bytes.Equal(res.Body.Bytes(), video[1000:1010]) {
			t.Fatalf("request %d: status %d, body %q", i+1, res.Code, res.Body.Bytes())
		}
	}
}
