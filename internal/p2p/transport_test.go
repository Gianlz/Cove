package p2p

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"strconv"
	"testing"
	"time"
)

func mk(t *testing.T, bind string) (*Identity, *Transport) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	id, err := newIdentity(priv)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := Listen(id, bind)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", bind, err)
	}
	t.Cleanup(func() { tr.Close() })
	return id, tr
}

func addrOf(host string, tr *Transport) string {
	return net.JoinHostPort(host, strconv.Itoa(tr.Port()))
}

func linkTest(t *testing.T, bind, host string) {
	aID, a := mk(t, bind)
	bID, b := mk(t, bind)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got := make(chan []byte, 1)
	go func() {
		c, err := b.Accept(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		// the server learns the caller's fingerprint and decides what to do with it
		if c.Fingerprint != aID.Fingerprint {
			t.Errorf("accepted fingerprint %s", c.Fingerprint)
		}
		f, _ := c.ReadFrame()
		got <- f
	}()
	c, err := a.Dial(ctx, []string{addrOf(host, b)}, bID.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.WriteFrame([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if f := <-got; string(f) != "hello" {
		t.Fatalf("got %q", f)
	}
}

func TestLinkAndFrames(t *testing.T) { linkTest(t, "127.0.0.1:0", "127.0.0.1") }
func TestLinkOverIPv6(t *testing.T)  { linkTest(t, "[::1]:0", "::1") }

// The dialer pins the server: a different fingerprint must fail the handshake.
func TestWrongServerFingerprintRejected(t *testing.T) {
	_, a := mk(t, "127.0.0.1:0")
	_, b := mk(t, "127.0.0.1:0")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go b.Accept(ctx)
	if c, err := a.Dial(ctx, []string{addrOf("127.0.0.1", b)}, "someoneelse"); err == nil {
		c.Close()
		t.Fatal("dial expecting a different fingerprint must fail")
	}
}

func TestFrameLimit(t *testing.T) {
	_, a := mk(t, "127.0.0.1:0")
	bID, b := mk(t, "127.0.0.1:0")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res := make(chan error, 1)
	go func() {
		c, err := b.Accept(ctx)
		if err != nil {
			res <- err
			return
		}
		c.LimitFrame(16)
		_, err = c.ReadFrame()
		res <- err
	}()
	c, err := a.Dial(ctx, []string{addrOf("127.0.0.1", b)}, bID.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.WriteFrame(make([]byte, 64))
	if err := <-res; err == nil {
		t.Fatal("oversized pre-auth frame must be rejected")
	}
}
