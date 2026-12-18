package main

import (
	"reflect"
	"testing"
)

func TestBrowserCommand(t *testing.T) {
	const url = "https://127.0.0.1:8080/?key=abc&x=1"
	cases := []struct {
		goos string
		name string
		args []string
	}{
		{"linux", "xdg-open", []string{url}},
		{"freebsd", "xdg-open", []string{url}},
		{"darwin", "open", []string{url}},
		{"windows", "rundll32", []string{"url.dll,FileProtocolHandler", url}},
	}
	for _, c := range cases {
		name, args, err := browserCommand(c.goos, url)
		if err != nil || name != c.name || !reflect.DeepEqual(args, c.args) {
			t.Errorf("%s: got %q %q %v, want %q %q", c.goos, name, args, err, c.name, c.args)
		}
	}
	if _, _, err := browserCommand("plan9", url); err == nil {
		t.Error("plan9: expected an error")
	}
}

func TestShouldOpenBrowser(t *testing.T) {
	env := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	cases := []struct {
		name string
		goos string
		env  map[string]string
		want bool
	}{
		{"linux X11", "linux", map[string]string{"DISPLAY": ":0"}, true},
		{"linux Wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, true},
		{"linux headless", "linux", nil, false},
		{"linux opted out", "linux", map[string]string{"DISPLAY": ":0", "COVE_OPEN_BROWSER": "0"}, false},
		{"linux opt-in value other than 0", "linux", map[string]string{"DISPLAY": ":0", "COVE_OPEN_BROWSER": "1"}, true},
		{"macOS needs no display variable", "darwin", nil, true},
		{"windows needs no display variable", "windows", nil, true},
		{"macOS opted out", "darwin", map[string]string{"COVE_OPEN_BROWSER": "0"}, false},
		{"windows opted out", "windows", map[string]string{"COVE_OPEN_BROWSER": "0"}, false},
	}
	for _, c := range cases {
		if got := shouldOpenBrowser(c.goos, env(c.env)); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
