package main

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func hostOSVersion() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "/usr/bin/sw_vers", "-productVersion").Output()
	return strings.TrimSpace(string(data)), err
}
