package main

import (
	"strings"

	"golang.org/x/sys/unix"
)

func hostOSVersion() (string, error) {
	var info unix.Utsname
	if err := unix.Uname(&info); err != nil {
		return "", err
	}
	return strings.TrimRight(string(info.Release[:]), "\x00"), nil
}
