package gravixlayer

import (
	"crypto/x509"
	"testing"
	"time"
)

// The prime must never block the caller: it schedules background work and
// returns immediately, however slow the warmup itself is.
func TestPrimeTLSReturnsImmediately(t *testing.T) {
	start := time.Now()
	for i := 0; i < 100; i++ {
		primeTLS("api.gravixlayer.ai")
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("primeTLS blocked: 100 calls took %v", elapsed)
	}
}

// The in-process handshake the prime relies on must complete: it exists to
// warm the crypto and state-machine paths, which only happens if the TLS
// exchange actually runs to completion.
func TestWarmTLSHandshakeCompletes(t *testing.T) {
	done := make(chan error, 1)
	go func() { done <- warmTLSHandshake() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("warm handshake failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("warm handshake did not complete")
	}
}

// The system root pool parse the prime warms must succeed on any supported
// build host; a failure here would mean the prime silently warms nothing.
func TestSystemCertPoolAvailable(t *testing.T) {
	pool, err := x509.SystemCertPool()
	if err != nil {
		t.Fatalf("system cert pool: %v", err)
	}
	if pool == nil {
		t.Fatal("system cert pool is nil")
	}
}

// Construction over HTTPS must not block on priming even when the API host
// is unresolvable: the background prime absorbs every failure itself.
func TestNewClientConstructionDoesNotBlockOnPrime(t *testing.T) {
	t.Setenv("GRAVIXLAYER_API_KEY", "test-key")
	t.Setenv("GRAVIXLAYER_BASE_URL", "https://unresolvable.invalid")
	start := time.Now()
	client, err := NewClient()
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if client == nil {
		t.Fatal("nil client")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("construction blocked on priming: %v", elapsed)
	}
}
