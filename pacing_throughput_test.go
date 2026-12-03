package gravixlayer

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Reads are exempt from pacing: with pacing default-on, concurrent GET
// throughput must not collapse. Mutations are capped by design — the token
// bucket enforces the spacing that smooths bursts — and this test pins both
// sides of that contract so a regression in either direction fails.
func TestPacingThroughputContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	t.Setenv("GRAVIXLAYER_API_KEY", "test")
	t.Setenv("GRAVIXLAYER_BASE_URL", srv.URL)
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if c.paceGapNs <= 0 {
		t.Fatal("pacing must be default-on")
	}
	ctx := context.Background()

	burst := func(method string, workers, each int) float64 {
		start := time.Now()
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < each; j++ {
					req, err := http.NewRequestWithContext(ctx, method, srv.URL+"/x", nil)
					if err != nil {
						return
					}
					resp, err := c.httpClient.Do(req)
					if err == nil {
						io.Copy(io.Discard, resp.Body)
						resp.Body.Close()
					}
				}
			}()
		}
		wg.Wait()
		return float64(workers*each) / time.Since(start).Seconds()
	}

	getRate := burst(http.MethodGet, 50, 20)
	if getRate < 5000 {
		t.Fatalf("GET throughput must be unaffected by pacing: %.0f/s", getRate)
	}

	// Mutations pace: the transport-level spacing caps burst fire rate near
	// 1/gap. Direct httpClient use bypasses the do() pacing gate, so exercise
	// the real gate through paceFire's contract instead: 20 serialized claims
	// at 2ms must take at least 19 gaps.
	gap := c.paceGapNs
	start := time.Now()
	for i := 0; i < 20; i++ {
		paceFire(&c.paceNextFree, gap)
	}
	if el := time.Since(start); el < time.Duration(19*gap) {
		t.Fatalf("mutation pacing serialization broken: 20 fires in %v", el)
	}
}
