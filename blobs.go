package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	defaultMaxImage = 25 << 20 // 25 MB
	defaultMaxFile  = 2 << 30  // 2 GB
)

var safeExtRe = regexp.MustCompile(`^[a-z0-9]{1,10}$`)

// blobPath maps a blob id (+optional ext) to its file. Ids are random hex, so
// the name itself is unguessable; /blobs is keyless and relies on tailnet ACLs.
func (n *Node) blobPath(id, ext string) string {
	name := id
	if ext != "" {
		name += "." + ext
	}
	return filepath.Join(n.blobsDir, name)
}

func safeExt(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	ext = strings.TrimPrefix(ext, ".")
	if !safeExtRe.MatchString(ext) {
		return ""
	}
	return ext
}

// blobExists checks the bytes are on disk under the id (ext derived from the
// original filename, same rule as upload).
func (n *Node) blobExists(id, filename string) bool {
	_, err := os.Stat(n.blobPath(id, safeExt(filename)))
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

	id := randomHex(16)
	ext := safeExt(header.Filename)
	dst, err := os.Create(n.blobPath(id, ext))
	if err != nil {
		log.Printf("blob create: %v", err)
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	written, err := io.Copy(dst, io.LimitReader(file, maxSize+1))
	dst.Close()
	if err != nil {
		os.Remove(n.blobPath(id, ext))
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	if written > maxSize {
		os.Remove(n.blobPath(id, ext))
		httpError(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("file too large (max %d MB for this type)", maxSize>>20))
		return
	}

	writeJSON(w, http.StatusOK, BlobInfo{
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
	name := filepath.Base(r.URL.Path) // strip any traversal
	if name == "." || name == "/" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(n.blobsDir, name))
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
	mime := http.DetectContentType(head[:nRead])

	w.Header().Set("X-Content-Type-Options", "nosniff")
	if inlineMIME(mime) {
		w.Header().Set("Content-Type", mime)
	} else {
		// never hand the browser a content type it might execute
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="download"`)
	}
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	io.Copy(w, f)
}

func inlineMIME(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}
