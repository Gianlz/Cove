package node

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/fstest"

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
		Kind: "image", Blob: &store.BlobInfo{ID: id, Origin: sender.addr},
	}
	if _, err := recipient.db.InsertMessage(msg); err != nil {
		t.Fatal(err)
	}
	mux := recipient.Mux(fstest.MapFS{})
	path := "/attachments/" + msg.ID + "/" + id
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("unlinked origin: status %d", res.Code)
	}

	if err := recipient.db.AddFriend(store.Friend{ID: sender.userID, Name: "alice", Addr: sender.addr}); err != nil {
		t.Fatal(err)
	}
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/png" ||
		!bytes.Equal(res.Body.Bytes(), image) {
		t.Fatalf("image: status %d, headers %v, body %q", res.Code, res.Header(), res.Body.Bytes())
	}

	req := httptest.NewRequest(http.MethodGet, path+"?name=photo.png", nil)
	req.Header.Set("Range", "bytes=0-7")
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if res.Code != http.StatusPartialContent || res.Header().Get("Content-Disposition") != "attachment; filename=photo.png" ||
		!bytes.Equal(res.Body.Bytes(), image[:8]) {
		t.Fatalf("download: status %d, headers %v, body %q", res.Code, res.Header(), res.Body.Bytes())
	}
}
