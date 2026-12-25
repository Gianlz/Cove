package node

import (
	"bytes"
	"net/http"
	"strings"
)

// sniffMIME detects a file's type from its first bytes. It extends
// http.DetectContentType, which misses common media: QuickTime, many MP4
// brands, M4A, AVIF, FLAC, AAC, and MP3 without an ID3 tag.
func sniffMIME(head []byte) string {
	// ISO media: box size, "ftyp", then the major brand
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch brand := string(head[8:12]); brand {
		case "qt  ":
			return "video/quicktime"
		case "M4A ", "M4B ":
			return "audio/mp4"
		case "avif", "avis":
			return "image/avif"
		case "avc1", "dash", "MSNV", "M4V ":
			return "video/mp4"
		default:
			if strings.HasPrefix(brand, "iso") || strings.HasPrefix(brand, "mp4") {
				return "video/mp4"
			}
		}
	}
	detected := http.DetectContentType(head)
	switch {
	case detected == "application/ogg":
		if bytes.Contains(head, []byte("\x80theora")) {
			return "video/ogg"
		}
		return "audio/ogg"
	case detected != "application/octet-stream":
		return detected
	case bytes.HasPrefix(head, []byte("fLaC")):
		return "audio/flac"
	case len(head) >= 3 && head[0] == 0xFF && head[1]&0xF6 == 0xF0:
		return "audio/aac" // ADTS frame
	case isMP3Frame(head):
		return "audio/mpeg"
	}
	return detected
}

// isMP3Frame reports whether head starts with a valid MPEG layer III header.
func isMP3Frame(head []byte) bool {
	if len(head) < 3 || head[0] != 0xFF || head[1]&0xE6 != 0xE2 {
		return false
	}
	version, bitrate, sampleRate := head[1]>>3&3, head[2]>>4, head[2]>>2&3
	return version != 1 && bitrate != 0 && bitrate != 15 && sampleRate != 3
}

// imageMIME lists the raster images shown as pictures in the chat.
func imageMIME(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp", "image/x-icon":
		return true
	}
	return false
}

// inlineMIME lists the types served for display in the browser. All of them
// are inert on our origin. Never add HTML, SVG or XML: those can run a
// friend's scripts with access to the UI key.
func inlineMIME(mime string) bool {
	switch mime {
	case "video/mp4", "video/webm", "video/quicktime", "video/ogg",
		"audio/mpeg", "audio/mp4", "audio/aac", "audio/wave", "audio/ogg", "audio/flac", "audio/aiff",
		"application/pdf":
		return true
	}
	return imageMIME(mime)
}
