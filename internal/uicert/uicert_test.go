package uicert

import (
	"net"
	"testing"
)

func TestLoadReusesAndRegenerates(t *testing.T) {
	dir := t.TempDir()
	dns, ips := []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}
	a, err := Load(dir, dns, ips)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load(dir, dns, ips)
	if err != nil {
		t.Fatal(err)
	}
	if string(a.Certificate[0]) != string(b.Certificate[0]) {
		t.Fatal("certificate not reused across restarts")
	}
	// a new address appears: the cert must be reissued to cover it
	c, err := Load(dir, dns, append(ips, net.ParseIP("2001:db8::7")))
	if err != nil {
		t.Fatal(err)
	}
	if string(a.Certificate[0]) == string(c.Certificate[0]) {
		t.Fatal("certificate not reissued for a new address")
	}
	leaf := c.Leaf
	if leaf == nil {
		t.Skip("no parsed leaf")
	}
}
