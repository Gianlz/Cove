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

// upload stores an uploaded file on disk under a UUID name and records a row.
// MIME is sniffed from content, never trusted from the client.
func (a *App) upload(w http.ResponseWriter, r *http.Request) {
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

	// sniff MIME from the first bytes
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		httpError(w, http.StatusBadRequest, "could not read file")
		return
	}
	mime := http.DetectContentType(head[:n])
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}

	maxSize := int64(defaultMaxFile)
	if strings.HasPrefix(mime, "image/") {
		maxSize = defaultMaxImage
	}

	id := randomHex(16)
	ext := strings.ToLower(filepath.Ext(header.Filename))
	ext = strings.TrimPrefix(ext, ".")
	if !safeExtRe.MatchString(ext) {
		ext = ""
	}
	stored := id
	if ext != "" {
		stored += "." + ext
	}

	dst, err := os.Create(filepath.Join(a.uploadsDir, stored))
	if err != nil {
		log.Printf("upload create: %v", err)
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	// copy with a hard cap; the size check uses the file on disk
	written, err := io.Copy(dst, io.LimitReader(file, maxSize+1))
	dst.Close()
	if err != nil {
		os.Remove(filepath.Join(a.uploadsDir, stored))
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	if written > maxSize {
		os.Remove(filepath.Join(a.uploadsDir, stored))
		httpError(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("file too large (max %d MB for this type)", maxSize>>20))
		return
	}

	u := UploadInfo{
		ID:   id,
		Name: header.Filename,
		Size: written,
		MIME: mime,
		URL:  "/uploads/" + stored,
	}
	if err := a.db.insertUpload(u, userIDOf(r), stored); err != nil {
		log.Printf("upload record: %v", err)
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// serveUpload serves stored files. Only raster images are served inline;
// everything else (including SVG/HTML) is a forced download with nosniff.
func (a *App) serveUpload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.URL.Path) // strip any traversal
	if name == "." || name == "/" {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(a.uploadsDir, name)
	f, err := os.Open(path)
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
	n, _ := io.ReadFull(f, head)
	f.Seek(0, io.SeekStart)
	mime := http.DetectContentType(head[:n])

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
