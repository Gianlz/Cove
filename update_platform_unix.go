//go:build linux || darwin

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

type parentWait struct{}

func installerParent(string) (parentWait, error) { return parentWait{}, nil }
func (parentWait) wait() error                   { return nil }
func (parentWait) close()                        {}
func configureInstaller(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func checkInstallOwner(info os.FileInfo) error {
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != uint32(os.Geteuid()) || int(stat.Gid) != os.Getegid() {
		return errors.New("executable ownership differs from the update process")
	}
	return nil
}

func syncInstallDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return syscall.Fsync(int(f.Fd()))
}
