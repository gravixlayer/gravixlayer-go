package gravixlayer

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"sync"
	"time"
)

// The first TLS handshake a process performs carries one-time lazy costs the
// later ones never pay: the system root pool parses hundreds of certificates
// in pure Go, the handshake crypto paths run their first-use initialization,
// and the first DNS lookup reads the resolver configuration. Measured on the
// production edge that first handshake costs ~40ms against ~13ms warm — and
// because a client's first request is what triggers it, the whole cost lands
// inside the first measured call. Priming the same work in the background at
// construction moves it off the first request's critical path: the work is
// identical, it just runs in parallel with the caller's own startup instead
// of inside its first create.
var primeOnce sync.Once

// primeTLS warms the process's TLS and resolver initialization once, in the
// background. It never blocks construction, never touches the network for
// the handshake itself, and every failure inside it is irrelevant — the
// first real handshake simply pays what it always would have.
func primeTLS(host string) {
	primeOnce.Do(func() {
		go func() {
			// The system root pool parse is the largest single chunk.
			_, _ = x509.SystemCertPool()
			// A full in-process handshake warms the TLS 1.3 crypto and state
			// machine paths — key schedule, AEAD, certificate message handling —
			// without depending on network reachability.
			_ = warmTLSHandshake()
			// The first lookup a process runs also reads and parses the
			// resolver configuration; the answer itself is a bonus. Failure
			// here only means the first request resolves as it always would.
			if host != "" {
				_, _ = net.LookupHost(host)
			}
		}()
	})
}

// warmTLSHandshake runs one complete TLS handshake over an in-memory pipe
// with an ephemeral self-signed certificate. The certificate is generated
// per process rather than embedded so no key material ever ships.
func warmTLSHandshake() error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "gravixlayer-tls-prime"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	serverConn, clientConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		server := tls.Server(serverConn, &tls.Config{
			Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
			MinVersion:   tls.VersionTLS12,
		})
		_ = server.Handshake()
		_ = server.Close()
		close(done)
	}()
	client := tls.Client(clientConn, &tls.Config{
		// Verification is not what this handshake warms — the root pool parse
		// covers it — so the self-signed chain is skipped here and the crypto
		// paths still run in full.
		InsecureSkipVerify: true, //nolint:gosec // in-memory prime handshake only
		MinVersion:         tls.VersionTLS12,
	})
	handshakeErr := client.Handshake()
	_ = client.Close()
	<-done
	return handshakeErr
}
