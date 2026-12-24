package p2p

import (
	"context"
	"net"
	"testing"
	"time"
)

// A caller that never opens its control stream must not delay the next one.
func TestAcceptNotBlockedByStalledCaller(t *testing.T) {
	_, a := mk(t, "127.0.0.1:0")
	bID, b := mk(t, "127.0.0.1:0")
	_, c := mk(t, "127.0.0.1:0")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ua, err := net.ResolveUDPAddr("udp", addrOf("127.0.0.1", b))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.tr.Dial(ctx, ua, a.id.clientTLS(bID.Fingerprint), quicConfig); err != nil {
		t.Fatal(err)
	}
	out, err := c.Dial(ctx, []string{addrOf("127.0.0.1", b)}, bID.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := out.WriteFrame([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	in, err := b.Accept(ctx)
	if err != nil {
		t.Fatalf("legitimate caller not accepted in time: %v", err)
	}
	if in.Fingerprint != c.id.Fingerprint {
		t.Fatal("accepted the wrong caller")
	}
}
