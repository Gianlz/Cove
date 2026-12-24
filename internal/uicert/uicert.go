// Package uicert makes the self-signed certificate that lets the browser UI
// run over HTTPS, which browsers require for microphone and camera on any
// address other than localhost/127.0.0.1.
package uicert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Names lists the DNS names and IPs the certificate should cover for a UI
// listening on listen. A loopback UI needs only the local names, so the
// certificate (and the browser's acceptance of it) survives address changes.
// Otherwise: also the hostname and every address on the interfaces.
func Names(listen net.IP) (dns []string, ips []net.IP) {
	dns = []string{"localhost"}
	ips = []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if listen.IsLoopback() {
		return dns, ips
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		dns = append(dns, h)
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() {
				ips = append(ips, ipn.IP)
			}
		}
	}
	return dns, ips
}

// Load returns a TLS certificate stored under dir (ui-cert.pem/ui-key.pem),
// creating it if missing, expiring soon, or not covering the given names (the
// machine got a new address). Reusing it keeps the browser's one-time
// "accept this certificate" decision valid across restarts.
func Load(dir string, dns []string, ips []net.IP) (tls.Certificate, error) {
	certPath, keyPath := filepath.Join(dir, "ui-cert.pem"), filepath.Join(dir, "ui-key.pem")
	if cert, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
		if leaf, err := x509.ParseCertificate(cert.Certificate[0]); err == nil && covers(leaf, dns, ips) {
			cert.Leaf = leaf
			return cert, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "cove ui"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(800 * 24 * time.Hour), // under the 825-day limit Apple enforces
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dns,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.LoadX509KeyPair(certPath, keyPath)
}

func covers(c *x509.Certificate, dns []string, ips []net.IP) bool {
	if time.Until(c.NotAfter) < 30*24*time.Hour {
		return false
	}
	have := map[string]bool{}
	for _, d := range c.DNSNames {
		have[d] = true
	}
	for _, ip := range c.IPAddresses {
		have[ip.String()] = true
	}
	want := make([]string, 0, len(dns)+len(ips))
	want = append(want, dns...)
	for _, ip := range ips {
		want = append(want, ip.String())
	}
	sort.Strings(want)
	for _, w := range want {
		if !have[w] {
			return false
		}
	}
	return true
}
