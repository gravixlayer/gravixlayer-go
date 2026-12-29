package gravixlayer

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultBaseURL  = "https://api.gravixlayer.ai"
	defaultTimeout  = 60 * time.Second
	defaultRetries  = 3
	maxRetryAfter   = 60 * time.Second
	userAgentPrefix = "gravixlayer-go"
)

// Version is the semantic version of this module.
const Version = "0.1.14"

// Region names are lowercase hyphenated segments in every cloud naming
// scheme the platform uses; the shape is enforced only on the derivation
// path, where the name interpolates into the endpoint authority. Custom
// deployments with an explicit base URL bypass derivation entirely.
var regionShape = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

var successStatus = map[int]struct{}{200: {}, 201: {}, 202: {}, 204: {}, 207: {}}
var retryableStatus = map[int]struct{}{429: {}, 502: {}, 503: {}, 504: {}}
var replayableMethod = map[string]struct{}{
	http.MethodGet: {}, http.MethodHead: {}, http.MethodPut: {}, http.MethodDelete: {}, http.MethodOptions: {},
}

// ClientOption configures a Client.
type ClientOption func(*Client) error

// CallOption configures one API call.
type CallOption func(*callOptions)

type callOptions struct {
	timeout    time.Duration
	maxRetries int
	headers    http.Header
}

// WithAPIKey sets the API key. When omitted GRAVIXLAYER_API_KEY is used.
func WithAPIKey(key string) ClientOption {
	return func(c *Client) error {
		c.apiKey = strings.TrimSpace(key)
		return nil
	}
}

// WithBaseURL sets the control-plane base URL.
func WithBaseURL(rawurl string) ClientOption {
	return func(c *Client) error {
		u, err := normalizeBaseURL(rawurl)
		if err != nil {
			return err
		}
		c.baseURL = u
		c.baseURLExplicit = true
		return nil
	}
}

// WithCloud sets the cloud used by runtime creation. Unset, creates carry
// none and the server resolves the platform default placement — the same
// contract region follows.
func WithCloud(cloud string) ClientOption {
	return func(c *Client) error { c.cloud = strings.TrimSpace(cloud); return nil }
}

// WithRegion sets the default region used by runtime creation.
func WithRegion(region string) ClientOption {
	return func(c *Client) error { c.region = strings.TrimSpace(region); return nil }
}

// WithTimeout sets the default total request deadline. Zero disables it.
func WithTimeout(timeout time.Duration) ClientOption {
	return func(c *Client) error {
		if timeout < 0 {
			return invalidf("timeout must not be negative")
		}
		c.timeout = timeout
		return nil
	}
}

// WithMaxRetries sets the number of retries after the initial attempt.
func WithMaxRetries(retries int) ClientOption {
	return func(c *Client) error {
		if retries < 0 {
			return invalidf("max retries must not be negative")
		}
		c.maxRetries = retries
		return nil
	}
}

// WithHTTPClient supplies the HTTP client. Its transport should normally be
// left as the high-performance transport installed by NewClient; replacing the
// client is intended for tests and specialized deployments.
func WithHTTPClient(client *http.Client) ClientOption {
	return func(c *Client) error {
		if client == nil {
			return invalidf("http client must not be nil")
		}
		c.httpClient = client
		return nil
	}
}

// WithTransport replaces the HTTP transport while retaining the SDK's default
// client timeout behavior.
func WithTransport(rt http.RoundTripper) ClientOption {
	return func(c *Client) error {
		if rt == nil {
			return invalidf("round tripper must not be nil")
		}
		c.customTransport = true
		c.httpClient.Transport = rt
		return nil
	}
}

// WithHeader adds a default header sent with every control-plane request.
func WithHeader(name, value string) ClientOption {
	return func(c *Client) error {
		if strings.TrimSpace(name) == "" {
			return invalidf("header name must not be empty")
		}
		c.defaultHeaders.Set(name, value)
		return nil
	}
}

// WithRequestTimeout sets a total deadline for this call, including retries.
func WithRequestTimeout(timeout time.Duration) CallOption {
	return func(o *callOptions) { o.timeout = timeout }
}

// WithCallMaxRetries sets retry count for this call.
func WithCallMaxRetries(retries int) CallOption {
	return func(o *callOptions) { o.maxRetries = retries }
}

// WithCallHeader adds one call-scoped header.
func WithCallHeader(name, value string) CallOption {
	return func(o *callOptions) { o.headers.Set(name, value) }
}

// Client is the root Gravix Layer API client. It is safe for concurrent use.
type Client struct {
	apiKey          string
	baseURL         *url.URL
	baseURLExplicit bool
	cloud           string
	region          string
	timeout         time.Duration
	maxRetries      int
	defaultHeaders  http.Header
	httpClient      *http.Client
	paceGapNs       int64
	paceNextFree    int64
	customTransport bool

	Runtime         *RuntimeService
	Templates       *TemplatesService
	Snapshots       *SnapshotsService
	Agents          *AgentsService
	Identity        *IdentityService
	NetworkPolicies *NetworkPoliciesService
	Storage         *StorageService
	Domains         *DomainsService
}

// newTransport builds the SDK's connection pool: HTTP/2-capable, tuned for
// high fan-out and low latency. Each transport is an independent pool — two
// transports never share a connection — which is what lets parallel upload
// workers escape single-connection serialization.
func newTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           racingDialContext(dialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		MaxConnsPerHost:       0,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
}

// withIsolatedConnection returns a shallow clone carrying its own transport:
// requests issued through it are guaranteed never to multiplex onto a
// connection shared with the parent or any sibling clone. HTTP/2 coalesces
// concurrent streams onto one connection per transport — one ordered byte
// stream with one congestion window — so parallel writers that must each own
// their wire go through clones. The clone shares the parent's immutable
// configuration; its pacing state is independent because pacing is
// per-connection by construction. Callers CloseIdleConnections when the
// clone's work is done.
func (c *Client) withIsolatedConnection() *Client {
	clone := *c
	if c.customTransport {
		// A caller-supplied transport is opaque: cloning cannot reproduce its
		// connection-management semantics, so the clone shares it. Isolation
		// is a best-effort property of the SDK-built transport.
		clone.httpClient = c.httpClient
	} else {
		clone.httpClient = &http.Client{Transport: newTransport()}
	}
	clone.paceNextFree = 0
	return &clone
}

// NewClient constructs a production-ready client. The returned client uses a
// shared HTTP/2-capable connection pool tuned for high fan-out and low latency.
func NewClient(options ...ClientOption) (*Client, error) {
	transport := newTransport()
	base, err := normalizeBaseURL(firstNonEmpty(os.Getenv("GRAVIXLAYER_BASE_URL"), defaultBaseURL))
	if err != nil {
		return nil, err
	}
	// The process's first TLS handshake pays one-time initialization a warm
	// process never does; start it now, in the background, so the caller's
	// first request does not. Runs once per process regardless of client count.
	if base.Scheme == "https" {
		primeTLS(base.Hostname())
	}
	paceGapNs := int64(2000) * 1000 // default 2ms, in nanoseconds
	if raw := strings.TrimSpace(os.Getenv("GRAVIXLAYER_H2_STREAM_GAP_US")); raw != "" {
		if us, err := strconv.ParseInt(raw, 10, 64); err == nil {
			paceGapNs = max(us, 0) * 1000
		}
	}
	c := &Client{
		apiKey:          strings.TrimSpace(os.Getenv("GRAVIXLAYER_API_KEY")),
		baseURL:         base,
		baseURLExplicit: strings.TrimSpace(os.Getenv("GRAVIXLAYER_BASE_URL")) != "",
		cloud:           strings.TrimSpace(os.Getenv("GRAVIXLAYER_CLOUD")),
		region:          strings.TrimSpace(os.Getenv("GRAVIXLAYER_REGION")),
		timeout:         defaultTimeout,
		maxRetries:      defaultRetries,
		defaultHeaders:  make(http.Header),
		httpClient:      &http.Client{Transport: transport},
		paceGapNs:       paceGapNs,
	}
	for _, option := range options {
		if option == nil {
			continue
		}
		if err := option(c); err != nil {
			return nil, err
		}
	}
	// Region is a routing decision, not a label. When one is supplied — option
	// or environment — and no explicit endpoint is, the endpoint derives from
	// it, so transport and placement can never disagree. When none is supplied
	// the client keeps the well-known endpoint and creates carry no region:
	// the server resolves the platform default, which lives in exactly one
	// place and can never drift client-side.
	if !c.baseURLExplicit && c.region != "" {
		if !regionShape.MatchString(c.region) {
			return nil, invalidf("region must be a lowercase region name such as us-central-1 — it interpolates into the endpoint authority")
		}
		derived, err := normalizeBaseURL("https://api." + c.region + ".gravixlayer.ai")
		if err != nil {
			return nil, err
		}
		c.baseURL = derived
	}
	if c.apiKey == "" {
		return nil, invalidf("api key is required: pass WithAPIKey or set GRAVIXLAYER_API_KEY")
	}
	if c.baseURL.Scheme == "http" && !isLoopbackHost(c.baseURL.Hostname()) {
		return nil, invalidf("insecure http base URL is only allowed for loopback development endpoints")
	}
	c.Runtime = newRuntimeService(c)
	c.Templates = &TemplatesService{client: c}
	c.Snapshots = &SnapshotsService{client: c}
	c.Agents = &AgentsService{client: c}
	c.Identity = &IdentityService{
		client:      c,
		Providers:   &SecretProvidersService{client: c},
		Collections: &CollectionsService{client: c},
	}
	c.NetworkPolicies = &NetworkPoliciesService{client: c}
	c.Storage = newStorageService(c)
	c.Domains = &DomainsService{client: c}
	return c, nil
}

func normalizeBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, invalidf("base URL must not be empty")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, invalidf("invalid base URL %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, invalidf("base URL scheme must be http or https")
	}
	if u.User != nil {
		return nil, invalidf("base URL must not contain userinfo")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return u, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Close releases idle pooled connections. The client remains usable after
// Close; new connections are opened if it is used again.
func (c *Client) Close() error {
	c.httpClient.CloseIdleConnections()
	return nil
}

// Connect warms the control-plane connection pool and validates credentials.
// It performs DNS, TCP, and TLS establishment plus one authenticated request,
// removing cold-start latency from the first application operation.
func (c *Client) Connect(ctx context.Context, options ...CallOption) error {
	return c.do(ctx, http.MethodGet, "v1/agents", "runtime?limit=1&offset=0", nil, nil, options...)
}

// Warmup is an alias for Connect retained for parity with the other SDKs.
// It performs the same minimal authenticated request, establishing TCP/TLS
// and negotiating the application protocol before latency-sensitive work.
func (c *Client) Warmup(ctx context.Context, options ...CallOption) error {
	return c.Connect(ctx, options...)
}

type jsonBody struct{ value any }
type rawBody struct {
	contentType string
	body        []byte
}

func (c *Client) mergeCallOptions(options []CallOption) callOptions {
	merged := callOptions{timeout: c.timeout, maxRetries: c.maxRetries, headers: make(http.Header)}
	for _, option := range options {
		if option != nil {
			option(&merged)
		}
	}
	if merged.timeout < 0 {
		merged.timeout = 0
	}
	if merged.maxRetries < 0 {
		merged.maxRetries = 0
	}
	return merged
}

func (c *Client) endpoint(service, path string) (string, error) {
	if strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://") {
		return path, nil
	}
	base := *c.baseURL
	prefix := strings.TrimRight(base.Path, "/")
	if service != "" {
		prefix += "/" + strings.Trim(service, "/")
	}
	if strings.HasPrefix(path, "?") {
		base.Path = prefix
		base.RawQuery = strings.TrimPrefix(path, "?")
		return base.String(), nil
	}
	path = strings.TrimLeft(path, "/")
	// A collection root is addressed by the bare service prefix: joining an
	// empty path must not append a trailing slash, because API routes are
	// registered on the exact collection path and a trailing slash 404s.
	if path == "" {
		base.Path = prefix
		return base.String(), nil
	}
	base.Path = prefix + "/" + path
	if i := strings.IndexByte(path, '?'); i >= 0 {
		base.Path = prefix + "/" + path[:i]
		base.RawQuery = path[i+1:]
	}
	return base.String(), nil
}

// pacesByMethod reports whether the method carries mutation semantics. Reads
// (GET/HEAD/OPTIONS) never pace: they cost the server little and dominate
// high-rate small-request traffic.
func pacesByMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// paceFire spaces mutation fires at least gapNs apart on this client's
// transport. Go multiplexes concurrent streams onto shared HTTP/2 connections,
// so one token bucket per client is effectively per-connection pacing. A fire
// arriving after the gap has already elapsed never waits.
func paceFire(nextFree *int64, gapNs int64) {
	for {
		now := time.Now().UnixNano()
		next := atomic.LoadInt64(nextFree)
		fireAt := now
		if next > now {
			fireAt = next
		}
		if !atomic.CompareAndSwapInt64(nextFree, next, fireAt+gapNs) {
			continue
		}
		if wait := fireAt - now; wait > int64(500*time.Microsecond) {
			time.Sleep(time.Duration(wait))
		}
		return
	}
}

func (c *Client) do(ctx context.Context, method, service, path string, body any, out any, options ...CallOption) error {
	data, err := c.doBytes(ctx, method, service, path, body, options...)
	if err != nil {
		return err
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(out); err != nil {
		return connectionError(fmt.Errorf("decode response: %w", err))
	}
	return nil
}

func (c *Client) doBytes(ctx context.Context, method, service, path string, body any, options ...CallOption) ([]byte, error) {
	resp, err := c.roundTrip(ctx, method, service, path, body, false, options...)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, connectionError(err)
	}
	return data, nil
}

func (c *Client) stream(ctx context.Context, method, service, path string, body any, options ...CallOption) (*http.Response, error) {
	return c.roundTrip(ctx, method, service, path, body, true, options...)
}

func (c *Client) roundTrip(ctx context.Context, method, service, path string, body any, streaming bool, options ...CallOption) (*http.Response, error) {
	if ctx == nil {
		return nil, invalidf("context must not be nil")
	}
	if method == "" {
		return nil, invalidf("method must not be empty")
	}
	endpoint, err := c.endpoint(service, path)
	if err != nil {
		return nil, err
	}
	co := c.mergeCallOptions(options)
	// The timeout budget covers the complete unary exchange. For streams it
	// covers connection establishment and response headers only: once a stream
	// is established, server keepalives and activity may legitimately continue
	// far beyond the regular RPC deadline. Cancellation still propagates from
	// the caller's context, and closing the body releases the request context.
	requestCtx, cancelRequest := context.WithCancel(ctx)
	timedOut := &atomic.Bool{}
	var timer *time.Timer
	if co.timeout > 0 {
		timer = time.AfterFunc(co.timeout, func() {
			timedOut.Store(true)
			cancelRequest()
		})
	}
	var payload []byte
	contentType := ""
	switch b := body.(type) {
	case nil:
	case jsonBody:
		payload, err = json.Marshal(b.value)
		if err != nil {
			if timer != nil {
				timer.Stop()
			}
			cancelRequest()
			return nil, invalidf("encode request body: %v", err)
		}
		contentType = "application/json"
	case rawBody:
		payload = b.body
		contentType = b.contentType
	case []byte:
		payload = b
	default:
		payload, err = json.Marshal(b)
		if err != nil {
			if timer != nil {
				timer.Stop()
			}
			cancelRequest()
			return nil, invalidf("encode request body: %v", err)
		}
		contentType = "application/json"
	}

	_, replayable := replayableMethod[strings.ToUpper(method)]
	attempts := co.maxRetries + 1
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := retryDelay(lastErr, attempt)
			delayTimer := time.NewTimer(delay)
			select {
			case <-requestCtx.Done():
				delayTimer.Stop()
				if timer != nil {
					timer.Stop()
				}
				cancelRequest()
				return nil, classifyRequestError(requestCtx.Err(), co.timeout, timedOut.Load())
			case <-delayTimer.C:
			}
		}
		req, err := http.NewRequestWithContext(requestCtx, method, endpoint, bytes.NewReader(payload))
		if err != nil {
			if timer != nil {
				timer.Stop()
			}
			cancelRequest()
			return nil, invalidf("invalid request: %v", err)
		}
		req.Header.Set("User-Agent", userAgentPrefix+"/"+Version)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if streaming {
			req.Header.Set("Accept", "text/event-stream")
			req.Header.Set("Cache-Control", "no-cache")
			req.Header.Set("Accept-Encoding", "identity")
		} else {
			req.Header.Set("Accept", "application/json")
		}
		for name, values := range c.defaultHeaders {
			for _, value := range values {
				req.Header.Add(name, value)
			}
		}
		for name, values := range co.headers {
			req.Header.Del(name)
			for _, value := range values {
				req.Header.Add(name, value)
			}
		}
		if c.shouldAuthenticate(endpoint) {
			req.Header.Set("X-API-Key", c.apiKey)
			req.Header.Set("Authorization", "Bearer "+c.apiKey)
		}
		// Stream pacing: mutation fires are spaced by the gap so a burst does
		// not reach the server as one simultaneous clump. Reads are exempt —
		// they dominate high-rate small-request traffic — and the first fire
		// is exempt by construction since the bucket starts empty.
		if c.paceGapNs > 0 && pacesByMethod(method) {
			paceFire(&c.paceNextFree, c.paceGapNs)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = classifyRequestError(err, co.timeout, timedOut.Load())
			if !replayable || requestCtx.Err() != nil {
				if timer != nil {
					timer.Stop()
				}
				cancelRequest()
				return nil, classifyRequestError(err, co.timeout, timedOut.Load())
			}
			continue
		}
		if _, ok := successStatus[resp.StatusCode]; ok {
			body := &cancelReadCloser{ReadCloser: resp.Body, cancel: cancelRequest, timer: timer, timedOut: timedOut}
			resp.Body = io.ReadCloser(body)
			if streaming {
				if timer != nil {
					timer.Stop()
					body.timer = nil
				}
				resp.Body = newStreamIdleBody(body, cancelRequest, co.timeout)
			}
			return resp, nil
		}
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			if timer != nil {
				timer.Stop()
			}
			cancelRequest()
			return nil, connectionError(readErr)
		}
		apiErr := errorFromResponse(resp.StatusCode, bodyBytes, resp.Header)
		lastErr = apiErr
		_, retryable := retryableStatus[resp.StatusCode]
		if !retryable || (resp.StatusCode != 429 && !replayable) {
			if timer != nil {
				timer.Stop()
			}
			cancelRequest()
			return nil, apiErr
		}
	}
	if timer != nil {
		timer.Stop()
	}
	cancelRequest()
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, connectionError(errors.New("request failed"))
}

func classifyRequestError(err error, timeout time.Duration, timedOut bool) error {
	if timedOut {
		return timeoutError(err, timeout)
	}
	return classifyNetError(err, timeout)
}

// streamIdleBody enforces the read-idleness budget of an established stream.
// The server emits keepalives far more frequently than this budget; a dead
// peer or broken connection is therefore cancelled promptly without imposing
// a total-duration limit on legitimate long-running streams.
type streamIdleBody struct {
	*cancelReadCloser
	mu      sync.Mutex
	timer   *time.Timer
	idle    time.Duration
	expired atomic.Bool
}

func newStreamIdleBody(body *cancelReadCloser, cancel context.CancelFunc, timeout time.Duration) *streamIdleBody {
	idle := 45 * time.Second
	if timeout > idle {
		idle = timeout
	}
	b := &streamIdleBody{cancelReadCloser: body, idle: idle}
	b.timer = time.AfterFunc(idle, func() {
		b.expired.Store(true)
		cancel()
	})
	return b
}

func (b *streamIdleBody) Read(p []byte) (int, error) {
	n, err := b.cancelReadCloser.Read(p)
	b.mu.Lock()
	if err == nil || n > 0 {
		// Any bytes — including server keepalives — prove that the peer is alive.
		b.timer.Reset(b.idle)
	}
	b.mu.Unlock()
	if err != nil && err != io.EOF && b.expired.Load() {
		return n, fmt.Errorf("%w: %v", context.DeadlineExceeded, err)
	}
	return n, err
}

func (b *streamIdleBody) Close() error {
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
	}
	b.mu.Unlock()
	return b.cancelReadCloser.Close()
}

type cancelReadCloser struct {
	io.ReadCloser
	cancel   context.CancelFunc
	timer    *time.Timer
	timedOut *atomic.Bool
	once     atomic.Bool
}

func (b *cancelReadCloser) Close() error {
	err := b.ReadCloser.Close()
	b.finish()
	return err
}

func (b *cancelReadCloser) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.finish()
	}
	if err != nil && err != io.EOF && b.timedOut != nil && b.timedOut.Load() {
		return n, fmt.Errorf("%w: %v", context.DeadlineExceeded, err)
	}
	return n, err
}

func (b *cancelReadCloser) finish() {
	if b.once.CompareAndSwap(false, true) {
		if b.timer != nil {
			b.timer.Stop()
		}
		b.cancel()
	}
}

func ctxErr(err error, timeout time.Duration) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return timeoutError(err, timeout)
	}
	if errors.Is(err, context.Canceled) {
		return abortError(err)
	}
	return err
}

func classifyNetError(err error, timeout time.Duration) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return timeoutError(err, timeout)
	}
	if errors.Is(err, context.Canceled) {
		return abortError(err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return timeoutError(err, timeout)
	}
	return connectionError(err)
}

func clampRetryDuration(value float64, unit time.Duration) time.Duration {
	if math.IsNaN(value) || math.IsInf(value, -1) || value <= 0 {
		return 0
	}
	maxUnits := float64(maxRetryAfter / unit)
	if value >= maxUnits {
		return maxRetryAfter
	}
	return time.Duration(value * float64(unit))
}

func retryDelay(err error, attempt int) time.Duration {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		// The millisecond extension is more precise and takes precedence over
		// the standard seconds-valued header, matching the reference clients.
		if raw := apiErr.Headers["retry-after-ms"]; raw != "" {
			if n, convErr := strconv.ParseFloat(raw, 64); convErr == nil && n >= 0 {
				return clampRetryDuration(n, time.Millisecond)
			}
		}
		if seconds, ok := apiErr.RetryAfterSeconds(); ok {
			return clampRetryDuration(seconds, time.Second)
		}
	}
	// Normal retry budgets are small. Cap the exponent anyway so a caller cannot
	// shift a signed integer into negative or implementation-defined territory by
	// configuring an absurd retry count.
	shift := max(0, attempt-1)
	if shift > 5 {
		shift = 5
	}
	base := time.Duration(1<<shift) * time.Second
	jitter := time.Duration(rand.Int64N(int64(time.Second)))
	return base + jitter
}

func (c *Client) shouldAuthenticate(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme+"://"+u.Host, c.baseURL.Scheme+"://"+c.baseURL.Host)
}
