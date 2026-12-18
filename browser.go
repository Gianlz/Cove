package main

import (
	"errors"
	"os/exec"
)

// browserCommand is the OS command that opens url in the user's default
// browser. It is a pure function so each platform can be tested anywhere.
func browserCommand(goos, url string) (name string, args []string, err error) {
	switch goos {
	case "linux", "freebsd", "openbsd", "netbsd", "dragonfly", "solaris", "illumos":
		return "xdg-open", []string{url}, nil
	case "darwin":
		return "open", []string{url}, nil
	case "windows":
		// not `cmd /c start`: it mangles URLs containing & or ?
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}, nil
	}
	return "", nil, errors.New("no default browser command for " + goos)
}

// shouldOpenBrowser reports whether starting Cove should open its UI. It is
// off when COVE_OPEN_BROWSER=0, and on Linux/BSD when there is no graphical
// session (a server or a service): xdg-open would fall back to a text browser
// or fail on every start.
func shouldOpenBrowser(goos string, getenv func(string) string) bool {
	if getenv("COVE_OPEN_BROWSER") == "0" {
		return false
	}
	switch goos {
	case "darwin", "windows":
		return true
	}
	return getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
}

// openBrowser starts the OS opener without waiting for the browser itself.
func openBrowser(goos, url string) error {
	name, args, err := browserCommand(goos, url)
	if err != nil {
		return err
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap the opener so it does not linger as a zombie
	return nil
}
