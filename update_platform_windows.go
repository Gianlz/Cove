package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

type parentWait windows.Handle

func installerParent(pid string) (parentWait, error) {
	value, err := strconv.ParseUint(pid, 10, 32)
	if err != nil {
		return 0, err
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(value))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return 0, nil // The parent already exited.
	}
	return parentWait(handle), err
}

func (p parentWait) wait() error {
	if p == 0 {
		return nil
	}
	event, err := windows.WaitForSingleObject(windows.Handle(p), 30000)
	if err != nil {
		return err
	}
	if event != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("installer parent did not exit: %d", event)
	}
	return nil
}

func (p parentWait) close() {
	if p != 0 {
		windows.CloseHandle(windows.Handle(p))
	}
}

func configureInstaller(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}

func checkInstallOwner(os.FileInfo) error { return nil }

func syncInstallDirectory(string) error { return nil }
