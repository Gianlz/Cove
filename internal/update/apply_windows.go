//go:build windows

package update

import (
	"os"
	"os/exec"
	"time"
)

// swap replaces the executable. Windows can rename a running exe but not
// overwrite it, so the old one is moved aside and removed by the new process.
func swap(exe, tmp string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Rename(old, exe)
		return err
	}
	return nil
}

// restart starts the updated binary with the same arguments and exits.
func restart(exe string) error {
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

// cleanupOld deletes the previous version left behind by an update. The old
// process may still be shutting down, so retry for a few seconds.
func cleanupOld(exe string) {
	old := exe + ".old"
	if _, err := os.Stat(old); err != nil {
		return
	}
	go func() {
		for i := 0; i < 20; i++ {
			if os.Remove(old) == nil {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	}()
}
