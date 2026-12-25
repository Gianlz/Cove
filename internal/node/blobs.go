package node

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/p2p"
	"cove/internal/store"
	"cove/internal/telemetry"
)

var blobIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

const (
	defaultMaxImage = 25 << 20 // 25 MB
	defaultMaxFile  = 2 << 30  // 2 GB
)

// blobPath maps a blob id to its file. Ids are random hex, so the name
// itself is unguessable; /blobs is keyless but only answers loopback callers
// (the local UI). Friends fetch bytes over authenticated peer streams.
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
		Origin: n.identity().ID,
	})
}

// serveBlob serves stored blobs. Only raster images are served inline;
// everything else (including SVG/HTML) is a forced download with nosniff.
func (n *Node) serveBlob(w http.ResponseWriter, r *http.Request) {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err != nil || !net.ParseIP(host).IsLoopback() {
		http.NotFound(w, r)
		return
	}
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

// servePeerAttachment streams a friend's attachment to the browser. The
// bytes come from the sender's node over a QUIC stream; Range requests are
// handled by http.ServeContent on top of a seekable remote reader.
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
	n.peers.mu.Lock()
	pc := n.peers.conns[msg.SenderID]
	n.peers.mu.Unlock()
	if pc == nil {
		http.Error(w, "sender is offline", http.StatusServiceUnavailable)
		return
	}
	rb := &remoteBlob{ctx: r.Context(), conn: pc.conn, msgID: msg.ID, blobID: id, size: msg.Blob.Size}
	defer rb.closeStream()

	// sniff the type from the first bytes ourselves; the sender's claim is not trusted
	head, err := rb.probe(512)
	switch {
	case errors.Is(err, errBlobGone):
		http.Error(w, "file no longer exists on the sender", http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, "attachment unavailable", http.StatusBadGateway)
		return
	}
	name := r.URL.Query().Get("name")
	setBlobHeaders(w.Header(), http.DetectContentType(head), name)
	http.ServeContent(w, r, id, time.Time{}, rb)
}

var errBlobGone = errors.New("blob gone")

// blobReq/blobResp are the one-line JSON headers of the blob stream protocol:
// request line -> response line -> raw bytes.
type blobReq struct {
	Msg    string `json:"msg"`
	Blob   string `json:"blob"`
	Offset int64  `json:"offset"`
	Length int64  `json:"length"` // <0 = to end
}

type blobResp struct {
	Status int   `json:"status"`
	Size   int64 `json:"size"`
}

// serveBlobStream answers one blob request from a friend. The requester must
// be able to see the message's channel, and the blob must be ours.
func (n *Node) serveBlobStream(peerID string, s *p2p.Stream) {
	defer s.Close()
	defer s.CancelRead(0) // Close ends only our half; an open read half counts against the stream limit
	s.SetDeadline(time.Now().Add(30 * time.Second))
	line, err := bufio.NewReaderSize(io.LimitReader(s, 4096), 4096).ReadBytes('\n')
	if err != nil {
		return
	}
	var req blobReq
	reply := func(status int, size int64) bool {
		b, _ := json.Marshal(blobResp{Status: status, Size: size})
		_, err := s.Write(append(b, '\n'))
		return err == nil
	}
	if json.Unmarshal(line, &req) != nil || !blobIDRe.MatchString(req.Blob) || req.Offset < 0 {
		reply(400, 0)
		return
	}
	msg, err := n.db.MessageByID(req.Msg)
	if err != nil || msg == nil || msg.Blob == nil || msg.Blob.ID != req.Blob ||
		msg.SenderID != n.identity().ID || !channelForUser(msg.ChannelID, peerID) {
		reply(404, 0)
		return
	}
	f, err := os.Open(n.blobPath(req.Blob))
	if err != nil {
		reply(404, 0)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		reply(404, 0)
		return
	}
	if req.Offset > info.Size() {
		reply(416, info.Size())
		return
	}
	remaining := info.Size() - req.Offset
	if req.Length >= 0 && req.Length < remaining {
		remaining = req.Length
	}
	if _, err := f.Seek(req.Offset, io.SeekStart); err != nil || !reply(200, info.Size()) {
		return
	}
	s.SetDeadline(time.Time{})
	n0, err := io.CopyN(s, f, remaining)
	telemetry.BlobBytesServed.Add(float64(n0))
	if err != nil {
		slog.Debug("blob stream ended early", "component", "blob", "peer_id", peerID, "err", err)
	}
}

// remoteBlob is an io.ReadSeeker over a blob held by a friend's node. It
// opens a stream lazily at the current offset and reopens after a Seek.
type remoteBlob struct {
	ctx    context.Context
	conn   *p2p.Conn
	msgID  string
	blobID string
	size   int64
	off    int64
	s      *p2p.Stream
	br     *bufio.Reader
}

func (r *remoteBlob) open(offset, length int64) (*p2p.Stream, *bufio.Reader, error) {
	s, err := r.conn.OpenStream(r.ctx)
	if err != nil {
		return nil, nil, err
	}
	b, _ := json.Marshal(blobReq{Msg: r.msgID, Blob: r.blobID, Offset: offset, Length: length})
	if _, err := s.Write(append(b, '\n')); err != nil {
		s.CancelRead(0)
		s.Close()
		return nil, nil, err
	}
	br := bufio.NewReader(s)
	line, err := br.ReadBytes('\n')
	var resp blobResp
	if err != nil || json.Unmarshal(line, &resp) != nil {
		s.CancelRead(0)
		s.Close()
		return nil, nil, fmt.Errorf("bad blob response: %v", err)
	}
	if resp.Status == http.StatusNotFound {
		s.CancelRead(0)
		s.Close()
		return nil, nil, errBlobGone
	}
	if resp.Status != http.StatusOK {
		s.CancelRead(0)
		s.Close()
		return nil, nil, fmt.Errorf("sender answered %d", resp.Status)
	}
	return s, br, nil
}

// probe reads up to n bytes from the start without disturbing the cursor.
func (r *remoteBlob) probe(n int64) ([]byte, error) {
	s, br, err := r.open(0, n)
	if err != nil {
		return nil, err
	}
	defer func() { s.CancelRead(0); s.Close() }()
	buf := make([]byte, 0, n)
	tmp := bufio.NewReader(io.LimitReader(br, n))
	buf, err = io.ReadAll(tmp)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf, nil
}

func (r *remoteBlob) closeStream() {
	if r.s != nil {
		r.s.CancelRead(0)
		r.s.Close()
		r.s, r.br = nil, nil
	}
}

func (r *remoteBlob) Read(p []byte) (int, error) {
	if r.off >= r.size {
		return 0, io.EOF
	}
	if r.s == nil {
		s, br, err := r.open(r.off, -1)
		if err != nil {
			return 0, err
		}
		r.s, r.br = s, br
	}
	n, err := r.br.Read(p)
	r.off += int64(n)
	if err == io.EOF && r.off < r.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func (r *remoteBlob) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = r.off + offset
	case io.SeekEnd:
		abs = r.size + offset
	default:
		return 0, errors.New("bad whence")
	}
	if abs < 0 {
		return 0, errors.New("negative position")
	}
	if abs != r.off {
		r.closeStream()
		r.off = abs
	}
	return abs, nil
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
