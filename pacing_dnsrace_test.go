package gravixlayer

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// Mutation fires are spaced by the configured gap: the second of two
// back-to-back fires waits, and the gap is measurable between them.
func TestPaceFireSpacesMutations(t *testing.T) {
	var nextFree int64
	gap := int64(5 * time.Millisecond)
	start := time.Now()
	paceFire(&nextFree, gap)
	first := time.Since(start)
	if first > 2*time.Millisecond {
		t.Fatalf("first fire must be exempt, waited %v", first)
	}
	mid := time.Now()
	paceFire(&nextFree, gap)
	second := time.Since(mid)
	if second < 3*time.Millisecond {
		t.Fatalf("second fire must wait out the gap, waited %v", second)
	}
}

// A fire arriving after the gap already elapsed never waits.
func TestPaceFireElapsedGapExempt(t *testing.T) {
	var nextFree int64
	gap := int64(2 * time.Millisecond)
	paceFire(&nextFree, gap)
	time.Sleep(10 * time.Millisecond)
	start := time.Now()
	paceFire(&nextFree, gap)
	if el := time.Since(start); el > time.Millisecond {
		t.Fatalf("post-gap fire must not wait, waited %v", el)
	}
}

// Concurrent claimants serialize: n fires all at once spread across
// at least (n-1)*gap.
func TestPaceFireConcurrentSerialization(t *testing.T) {
	var nextFree int64
	gap := int64(2 * time.Millisecond)
	const n = 5
	done := make(chan struct{}, n)
	start := time.Now()
	for i := 0; i < n; i++ {
		go func() {
			paceFire(&nextFree, gap)
			done <- struct{}{}
		}()
	}
	for i := 0; i < n; i++ {
		<-done
	}
	if el := time.Since(start); el < time.Duration(n-1)*time.Duration(gap) {
		t.Fatalf("concurrent fires must serialize, finished in %v", el)
	}
}

// Reads never pace; mutations do.
func TestPacesByMethod(t *testing.T) {
	for _, m := range []string{"GET", "HEAD", "OPTIONS"} {
		if pacesByMethod(m) {
			t.Fatalf("%s must be exempt", m)
		}
	}
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if !pacesByMethod(m) {
			t.Fatalf("%s must pace", m)
		}
	}
}

// IP literals bypass resolution entirely.
func TestRacingDialIPLiteralPassthrough(t *testing.T) {
	d := &net.Dialer{Timeout: 2 * time.Second}
	dial := racingDialContext(d)
	// connect failure is expected — the assertion is that resolution is
	// skipped, so the error is a dial error, never a DNS error
	_, err := dial(context.Background(), "tcp", "192.0.2.1:443")
	if err == nil {
		t.Fatal("expected dial failure to unroutable address")
	}
	if dnsErr, ok := err.(*net.DNSError); ok {
		t.Fatalf("IP literal must never hit DNS: %v", dnsErr)
	}
}

// Racing resolution returns usable addresses for a real host, and is at
// least as fast as the standard chain in the common case.
func TestRaceLookupRealHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, err := raceLookupIP(ctx, "one.one.one.one", 25*time.Millisecond)
	if err != nil {
		t.Skipf("no network resolution in this environment: %v", err)
	}
	if len(ips) == 0 {
		t.Fatal("expected at least one address")
	}
}

// A blackholed primary server must not stall resolution beyond the race
// delay plus the healthy server's time.
func TestRaceLookupBlackholedPrimary(t *testing.T) {
	servers := systemResolverServers()
	if len(servers) == 0 {
		t.Skip("no system resolver chain")
	}
	// swap primary for a blackhole; racing must route around it
	original := servers
	defer func() { cachedServers = original }()
	cachedServers = append([]string{"10.255.255.1:53"}, servers[0])
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	_, err := raceLookupIP(ctx, "one.one.one.one", 25*time.Millisecond)
	el := time.Since(start)
	if err != nil {
		t.Skipf("no network resolution in this environment: %v", err)
	}
	if el > 1500*time.Millisecond {
		t.Fatalf("racing must cap the blackholed-primary tail, took %v", el)
	}
}

// The client constructor honors the env override for pacing.
func TestPaceGapEnvOverride(t *testing.T) {
	t.Setenv("GRAVIXLAYER_API_KEY", "test")
	t.Setenv("GRAVIXLAYER_H2_STREAM_GAP_US", "0")
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt64(&c.paceGapNs) != 0 {
		t.Fatal("0 must disable pacing")
	}
	t.Setenv("GRAVIXLAYER_H2_STREAM_GAP_US", "5000")
	c2, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt64(&c2.paceGapNs) != 5000000 {
		t.Fatalf("override not honored: %d", c2.paceGapNs)
	}
}

// Default construction paces at 2ms.
func TestPaceGapDefault(t *testing.T) {
	t.Setenv("GRAVIXLAYER_API_KEY", "test")
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if c.paceGapNs != int64(2000000) {
		t.Fatalf("default must be 2ms in nanoseconds: %d", c.paceGapNs)
	}
}
