package node

import (
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/store"
	"cove/internal/telemetry"
)

var blobIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

var attachmentTransport = &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
	IdleConnTimeout:       90 * time.Second,
	ResponseHeaderTimeout: 10 * time.Second,
}

const (
	defaultMaxImage = 25 << 20 // 25 MB
	defaultMaxFile  = 2 << 30  // 2 GB
)

// blobPath maps a blob id to its file. Ids are random hex, so the name
// itself is unguessable; /blobs is keyless and relies on tailnet ACLs.
// The extension is not stored: MIME is sniffed from content on serve.
func (n *Node) blobPath(id string) string {
	return filepath.Join(n.blobsDir, id)
}

// blobExists checks the bytes are on disk under the id.
func (n *Node) blobExists(id string) bool {
	if !blobIDRe.MatchString(id) {
		return false
	}
	_, err := os.Stat(n.blobPath(id))
	return err == nil
}

// upload stores an uploaded file on disk under a random hex name and returns
// its metadata. MIME is sniffed from content, never trusted from the client.
func (n *Node) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, defaultMaxFile+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		httpError(w, http.StatusRequestEntityTooLarge, "file too large or bad upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpError(w, http.StatusBadRequest, "missing 'file' field")
		return
	}
	defer file.Close()

	head := make([]byte, 512)
	nRead, err := io.ReadFull(file, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		httpError(w, http.StatusBadRequest, "could not read file")
		return
	}
	mime := http.DetectContentType(head[:nRead])
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}

	maxSize := int64(defaultMaxFile)
	if strings.HasPrefix(mime, "image/") {
		maxSize = defaultMaxImage
	}

	id := ids.RandomHex(16)
	dst, err := os.Create(n.blobPath(id))
	if err != nil {
		slog.Error("blob create failed", "component", "blobs", "err", err)
		telemetry.Uploads.WithLabelValues("error").Inc()
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	written, err := io.Copy(dst, io.LimitReader(file, maxSize+1))
	closeErr := dst.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(n.blobPath(id))
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	if written > maxSize {
		telemetry.Uploads.WithLabelValues("too_large").Inc()
		logging.Audit("upload", logging.Denied, "actor", n.identity().ID, "reason", "too_large", "mime", mime, "remote", logging.Host(r.RemoteAddr))
		os.Remove(n.blobPath(id))
		httpError(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("file too large (max %d MB for this type)", maxSize>>20))
		return
	}

	telemetry.Uploads.WithLabelValues("ok").Inc()
	telemetry.UploadBytes.Add(float64(written))
	logging.Audit("upload", logging.OK, "actor", n.identity().ID, "mime", mime, "size", written, "remote", logging.Host(r.RemoteAddr))
	writeJSON(w, http.StatusOK, store.BlobInfo{
		ID:     id,
		Name:   header.Filename,
		Size:   written,
		MIME:   mime,
		Origin: n.announce,
	})
}

// serveBlob serves stored blobs. Only raster images are served inline;
// everything else (including SVG/HTML) is a forced download with nosniff.
func (n *Node) serveBlob(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/blobs/")
	if !blobIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(n.blobPath(id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	head := make([]byte, 512)
	nRead, _ := io.ReadFull(f, head)
	f.Seek(0, io.SeekStart)
	contentType := http.DetectContentType(head[:nRead])

	setBlobHeaders(w.Header(), contentType, r.URL.Query().Get("name"))
	http.ServeContent(w, r, id, info.ModTime(), f)
}

// servePeerAttachment streams a known attachment through the browser's Cove origin.
func (n *Node) servePeerAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("blob")
	if !blobIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	msg, err := n.db.MessageByID(r.PathValue("message"))
	if err != nil {
		log500(w, err)
		return
	}
	if msg == nil || msg.Blob == nil || msg.Blob.ID != id || !channelForUser(msg.ChannelID, n.identity().ID) {
		http.NotFound(w, r)
		return
	}
	friend, err := n.db.FriendByID(msg.SenderID)
	if err != nil {
		log500(w, err)
		return
	}
	if friend == nil {
		http.NotFound(w, r)
		return
	}
	if _, _, err := net.SplitHostPort(friend.Addr); err != nil {
		http.NotFound(w, r)
		return
	}
	name := r.URL.Query().Get("name")
	target := url.URL{Scheme: "http", Host: friend.Addr, Path: "/blobs/" + id}
	if name != "" {
		target.RawQuery = url.Values{"name": {name}}.Encode()
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), nil)
	if err != nil {
		http.Error(w, "attachment unavailable", http.StatusBadGateway)
		return
	}
	for _, header := range []string{"Range", "If-Range", "If-Modified-Since", "If-Unmodified-Since"} {
		if value := r.Header.Get(header); value != "" {
			req.Header.Set(header, value)
		}
	}
	res, err := attachmentTransport.RoundTrip(req)
	if err != nil {
		http.Error(w, "attachment unavailable", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusNotModified, http.StatusRequestedRangeNotSatisfiable, http.StatusPreconditionFailed:
	case http.StatusNotFound:
		http.NotFound(w, r)
		return
	default:
		http.Error(w, "attachment unavailable", http.StatusBadGateway)
		return
	}
	for _, header := range []string{"Accept-Ranges", "Content-Length", "Content-Range", "Last-Modified"} {
		if value := res.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	setBlobHeaders(w.Header(), res.Header.Get("Content-Type"), name)
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}

func setBlobHeaders(headers http.Header, contentType, name string) {
	headers.Set("X-Content-Type-Options", "nosniff")
	if name == "" && inlineMIME(contentType) {
		headers.Set("Content-Type", contentType)
	} else {
		headers.Set("Content-Type", "application/octet-stream")
		if name == "" || strings.ContainsAny(name, "/\\\r\n\x00") {
			name = "download"
		}
		headers.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
}

func inlineMIME(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon":
		return true
	}
	return false
}
