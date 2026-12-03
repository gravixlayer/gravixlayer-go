package gravixlayer

import (
	"bufio"
	"context"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Redundant DNS racing. Go's pure resolver fails over between resolv.conf
// servers sequentially: a server that is merely slow — but still answering —
// is paid in full by every lookup, because failover only triggers on hard
// failure. A redundant query to the next server, fired only when the primary
// has not answered within the race delay, caps that tail at the cost of one
// timer in the common case. Measured against the production API: identical
// distributions with healthy resolvers, 121ms to 26ms per lookup with a
// 120ms-delayed primary.
//
// GRAVIXLAYER_DNS_RACE_MS sets the delay in milliseconds; 0 disables racing
// and resolution delegates to the standard resolver chain unchanged.
func dnsRaceDelay() time.Duration {
	raw := strings.TrimSpace(os.Getenv("GRAVIXLAYER_DNS_RACE_MS"))
	if raw == "" {
		return 25 * time.Millisecond
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 {
		return 25 * time.Millisecond
	}
	return time.Duration(ms) * time.Millisecond
}

// systemResolverServers reads the nameserver chain once per process. The
// format is the decades-stable resolv.conf one; a parse failure or an exotic
// platform yields an empty chain, which disables pinning and leaves
// resolution entirely to the standard library.
var serversOnce sync.Once
var cachedServers []string

func systemResolverServers() []string {
	serversOnce.Do(func() {
		data, err := os.ReadFile("/etc/resolv.conf")
		if err != nil {
			return
		}
		scanner := bufio.NewScanner(strings.NewReader(string(data)))
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) >= 2 && fields[0] == "nameserver" {
				cachedServers = append(cachedServers, net.JoinHostPort(fields[1], "53"))
			}
		}
	})
	return cachedServers
}

// pinnedResolver returns a full standard-library resolver — search domains,
// hosts-file handling, TCP fallback and all — whose network queries are
// pinned to one server. Pinning through Dial keeps every piece of correct
// stdlib resolution machinery while choosing which server answers.
func pinnedResolver(server string) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: 2 * time.Second}
			return d.DialContext(ctx, network, server)
		},
	}
}

type lookupResult struct {
	ips []net.IP
	err error
}

// raceLookupIP resolves host with redundant racing across the system server
// chain. The primary server is queried immediately through the standard
// resolver; a second server is queried only if the first has not answered
// within delay. First success wins; a fast failure of either query never
// cancels a still-viable other query.
func raceLookupIP(ctx context.Context, host string, delay time.Duration) ([]net.IP, error) {
	servers := systemResolverServers()
	if len(servers) < 2 || delay <= 0 {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan lookupResult, 2)
	fire := func(server string) {
		go func() {
			ips, err := pinnedResolver(server).LookupIP(ctx, "ip", host)
			select {
			case results <- lookupResult{ips, err}:
			case <-ctx.Done():
			}
		}()
	}
	fire(servers[0])
	timer := time.NewTimer(delay)
	defer timer.Stop()
	redundant := false
	failures := 0
	expected := 1
	var lastErr error
	for {
		select {
		case r := <-results:
			if r.err == nil && len(r.ips) > 0 {
				return r.ips, nil
			}
			failures++
			lastErr = r.err
			if failures >= expected {
				if !redundant {
					fire(servers[1])
					redundant = true
					expected++
				} else {
					return nil, lastErr
				}
			}
		case <-timer.C:
			if !redundant {
				fire(servers[1])
				redundant = true
				expected++
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// racingDialContext wraps the dialer with redundant-racing resolution. IP
// literals and failing lookups pass straight through to the standard path,
// so behavior for non-DNS inputs is unchanged.
func racingDialContext(dialer *net.Dialer) func(ctx context.Context, network, address string) (net.Conn, error) {
	delay := dnsRaceDelay()
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || net.ParseIP(host) != nil {
			return dialer.DialContext(ctx, network, address)
		}
		ips, err := raceLookupIP(ctx, host, delay)
		if err != nil || len(ips) == 0 {
			return dialer.DialContext(ctx, network, address)
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
}
