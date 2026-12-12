//go:build !windows

package update

import (
	"os"
	"syscall"
)

// swap atomically replaces the running executable. On Unix the old file is
// unlinked and disappears once the process leaves.
func swap(exe, tmp string) error { return os.Rename(tmp, exe) }

// restart replaces this process with the updated binary (same PID, so a
// supervisor like systemd keeps tracking it; sockets are close-on-exec).
func restart(exe string) error { return syscall.Exec(exe, os.Args, os.Environ()) }

func cleanupOld(string) {}
