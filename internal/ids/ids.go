// Package ids generates identifiers.
package ids

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"

	"github.com/google/uuid"
)

// RandomHex returns n random bytes, hex-encoded.
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		slog.Error("random source failed", "err", err)
		os.Exit(1)
	}
	return hex.EncodeToString(b)
}

// New is a UUIDv7: time-ordered, so TEXT ids sort chronologically and can
// be used as sync cursors.
func New() string {
	id, err := uuid.NewV7()
	if err != nil {
		slog.Error("uuid generation failed", "err", err)
		os.Exit(1)
	}
	return id.String()
}
