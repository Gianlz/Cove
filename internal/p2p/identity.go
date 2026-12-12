// Package p2p is cove's direct node-to-node transport: an ed25519 node
// identity, mutual-TLS with pinned fingerprints, QUIC over one UDP socket,
// and IPv6 address discovery. It knows nothing about chat; internal/node
// builds the protocol on top.
package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"time"
)

// Identity is this node's long-term key and the self-signed certificate
// derived from it. The fingerprint is what friends pin.
type Identity struct {
	Cert        tls.Certificate
	Fingerprint string
}

var fpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// Fingerprint is the pin for a certificate: base32(SHA-256(SPKI)), lower case.
func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return strings.ToLower(fpEncoding.EncodeToString(sum[:]))
}

// LoadIdentity returns the node identity, generating and persisting a key on
// first run. get/set are the meta key-value accessors (hex-encoded seed).
func LoadIdentity(get func(string) string, set func(key, value string) error) (*Identity, error) {
	const metaKey = "node_key"
	var priv ed25519.PrivateKey
	if seed, err := hex.DecodeString(get(metaKey)); err == nil && len(seed) == ed25519.SeedSize {
		priv = ed25519.NewKeyFromSeed(seed)
	} else {
		_, p, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		priv = p
		if err := set(metaKey, hex.EncodeToString(p.Seed())); err != nil {
			return nil, err
		}
	}
	return newIdentity(priv)
}

func newIdentity(priv ed25519.PrivateKey) (*Identity, error) {
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "cove"},
		NotBefore:    time.Now().Add(-24 * time.Hour),
		NotAfter:     time.Now().AddDate(100, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, priv.Public(), priv)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &Identity{
		Cert:        tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf},
		Fingerprint: Fingerprint(leaf),
	}, nil
}

var errUnknownPeer = errors.New("p2p: peer certificate is not the expected one")

// ALPN is the application protocol id for peer links.
const ALPN = "cove/2"

// serverTLS requires a client certificate but accepts any: whether the caller
// is a pinned friend or holds a valid invite token is decided by the node
// right after the handshake, from Conn.Fingerprint. Nothing is processed
// before that decision.
func (id *Identity) serverTLS() *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{id.Cert},
		ClientAuth:   tls.RequireAnyClientCert,
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{ALPN},
	}
}

// clientTLS pins the server: the handshake fails unless the remote presents
// exactly the expected fingerprint.
func (id *Identity) clientTLS(expect string) *tls.Config {
	return &tls.Config{
		Certificates:       []tls.Certificate{id.Cert},
		MinVersion:         tls.VersionTLS13,
		NextProtos:         []string{ALPN},
		ServerName:         "cove",
		InsecureSkipVerify: true, // chain verification is replaced by pinning
		VerifyConnection: func(cs tls.ConnectionState) error {
			if expect == "" || len(cs.PeerCertificates) == 0 || Fingerprint(cs.PeerCertificates[0]) != expect {
				return errUnknownPeer
			}
			return nil
		},
	}
}
