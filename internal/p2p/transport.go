package p2p

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// Stream is an extra bidirectional stream on a peer link (blob fetches).
type Stream = quic.Stream

// MaxFrame bounds one control-channel frame (a sync batch of 200 messages).
const MaxFrame = 8 << 20

var quicConfig = &quic.Config{
	KeepAlivePeriod:      15 * time.Second, // also keeps the firewall pinhole open
	MaxIdleTimeout:       60 * time.Second,
	HandshakeIdleTimeout: 8 * time.Second,
}

// Transport owns the single UDP socket used for listening *and* dialing, so
// every packet to a friend leaves from the same 5-tuple — a requirement for
// hole punching through stateful IPv6 firewalls.
type Transport struct {
	id   *Identity
	udp  *net.UDPConn
	tr   *quic.Transport
	ln   *quic.Listener
	port int

	ctx      context.Context // cancelled by Close or when the listener dies
	cancel   context.CancelFunc
	accepted chan *Conn // inbound links that opened their control stream
}

// Listen binds the UDP socket: "[::]:8080" in production (IPv6 only is ever
// advertised), "127.0.0.1:0" in tests.
func Listen(id *Identity, bind string) (*Transport, error) {
	addr, err := net.ResolveUDPAddr("udp", bind)
	if err != nil {
		return nil, err
	}
	udp, err := net.ListenUDP("udp", addr)
	if err != nil {
		return nil, err
	}
	setPreferPublic(udp)
	tr := &quic.Transport{Conn: udp}
	ln, err := tr.Listen(id.serverTLS(), quicConfig)
	if err != nil {
		udp.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &Transport{
		id: id, udp: udp, tr: tr, ln: ln,
		port: udp.LocalAddr().(*net.UDPAddr).Port,
		ctx:  ctx, cancel: cancel, accepted: make(chan *Conn),
	}
	go t.acceptLoop()
	return t, nil
}

// Port is the bound UDP port (resolves ":0" binds).
func (t *Transport) Port() int { return t.port }

// Close shuts the listener and socket down.
func (t *Transport) Close() error {
	t.cancel()
	t.ln.Close()
	err := t.tr.Close()
	t.udp.Close()
	return err
}

// Conn is one authenticated peer link: a QUIC connection plus its control
// stream carrying length-prefixed frames.
type Conn struct {
	qc          *quic.Conn
	ctrl        *quic.Stream
	Fingerprint string // fingerprint of the remote node's certificate
	maxFrame    uint32
	closeOnce   sync.Once
}

func newConn(qc *quic.Conn, ctrl *quic.Stream) (*Conn, error) {
	peers := qc.ConnectionState().TLS.PeerCertificates
	if len(peers) == 0 {
		qc.CloseWithError(1, "no certificate")
		return nil, errUnknownPeer
	}
	return &Conn{qc: qc, ctrl: ctrl, Fingerprint: Fingerprint(peers[0]), maxFrame: MaxFrame}, nil
}

// Accept waits for the next inbound peer that opened its control stream. The
// caller is NOT yet authorized: check Conn.Fingerprint before trusting it.
func (t *Transport) Accept(ctx context.Context) (*Conn, error) {
	select {
	case c := <-t.accepted:
		return c, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-t.ctx.Done():
		return nil, net.ErrClosed
	}
}

// acceptLoop waits for each inbound connection's control stream on its own
// goroutine, so a stalled one does not delay the others.
func (t *Transport) acceptLoop() {
	defer t.cancel()
	for {
		qc, err := t.ln.Accept(t.ctx)
		if err != nil {
			return
		}
		go t.await(qc)
	}
}

func (t *Transport) await(qc *quic.Conn) {
	sctx, cancel := context.WithTimeout(t.ctx, 10*time.Second)
	defer cancel()
	ctrl, err := qc.AcceptStream(sctx)
	if err != nil {
		qc.CloseWithError(2, "no control stream")
		return
	}
	c, err := newConn(qc, ctrl)
	if err != nil {
		return
	}
	select {
	case t.accepted <- c:
	case <-t.ctx.Done():
		c.Close()
	}
}

// Dial connects to a friend at any of addrs ("[v6]:port"), racing them and
// keeping the first that completes the handshake. expect is the pinned
// fingerprint the remote must present.
func (t *Transport) Dial(ctx context.Context, addrs []string, expect string) (*Conn, error) {
	if len(addrs) == 0 {
		return nil, errors.New("p2p: no addresses")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		c   *Conn
		err error
	}
	results := make(chan result, len(addrs))
	for _, a := range addrs {
		go func(a string) {
			c, err := t.dialOne(ctx, a, expect)
			results <- result{c, err}
		}(a)
	}
	var firstErr error
	var winner *Conn
	for range addrs {
		r := <-results
		switch {
		case r.err != nil:
			if firstErr == nil {
				firstErr = r.err
			}
		case winner == nil:
			winner = r.c
			cancel() // stop the losers
		default:
			r.c.Close()
		}
	}
	if winner != nil {
		return winner, nil
	}
	return nil, firstErr
}

func (t *Transport) dialOne(ctx context.Context, addr, expect string) (*Conn, error) {
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	qc, err := t.tr.Dial(ctx, ua, t.id.clientTLS(expect), quicConfig)
	if err != nil {
		return nil, err
	}
	ctrl, err := qc.OpenStreamSync(ctx)
	if err != nil {
		qc.CloseWithError(2, "open control stream")
		return nil, err
	}
	return newConn(qc, ctrl)
}

// Punch fires small non-QUIC datagrams at addrs. A stateful firewall treats
// them as outbound traffic and admits the remote's reply/Initial packets
// from the same address. The remote's QUIC stack discards them.
func (t *Transport) Punch(addrs []string) int {
	sent := 0
	for _, a := range addrs {
		ua, err := net.ResolveUDPAddr("udp", a)
		if err != nil {
			continue
		}
		if _, err := t.tr.WriteTo([]byte{0x00}, ua); err == nil {
			sent++
		}
	}
	return sent
}

// ---- frames ----

// ReadFrame reads one length-prefixed frame from the control stream.
func (c *Conn) ReadFrame() ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(c.ctrl, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > c.maxFrame {
		return nil, fmt.Errorf("p2p: frame too large (%d)", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(c.ctrl, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// WriteFrame writes one frame. Not safe for concurrent use (one writer pump).
func (c *Conn) WriteFrame(b []byte) error {
	if len(b) > MaxFrame {
		return fmt.Errorf("p2p: frame too large (%d)", len(b))
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(b)))
	c.ctrl.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.ctrl.Write(hdr[:]); err != nil {
		return err
	}
	_, err := c.ctrl.Write(b)
	return err
}

// LimitFrame caps the size of incoming frames (0 restores MaxFrame). Used to
// keep the pre-authentication hello small.
func (c *Conn) LimitFrame(n uint32) {
	if n == 0 || n > MaxFrame {
		n = MaxFrame
	}
	c.maxFrame = n
}

// SetReadDeadline bounds the next ReadFrame (used for the hello exchange).
func (c *Conn) SetReadDeadline(t time.Time) { c.ctrl.SetReadDeadline(t) }

// OpenStream opens an extra stream (blob fetches).
func (c *Conn) OpenStream(ctx context.Context) (*quic.Stream, error) {
	return c.qc.OpenStreamSync(ctx)
}

// AcceptStream waits for an extra stream opened by the remote.
func (c *Conn) AcceptStream(ctx context.Context) (*quic.Stream, error) {
	return c.qc.AcceptStream(ctx)
}

// RemoteAddr is the remote's UDP address.
func (c *Conn) RemoteAddr() netip.AddrPort {
	if ua, ok := c.qc.RemoteAddr().(*net.UDPAddr); ok {
		return ua.AddrPort()
	}
	return netip.AddrPort{}
}

// Close tears the connection down; safe to call repeatedly.
func (c *Conn) Close() {
	c.closeOnce.Do(func() { c.qc.CloseWithError(0, "bye") })
}

// Context is cancelled when the connection dies.
func (c *Conn) Context() context.Context { return c.qc.Context() }
