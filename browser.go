package gravixlayer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

type BrowserTargetInfo struct {
	TargetID  string `json:"target_id"`
	URL       string `json:"url"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Active    bool   `json:"active"`
	Loading   bool   `json:"loading"`
	ContextID string `json:"context_id,omitempty"`
}
type Presence struct {
	ID   string `json:"id,omitempty"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
	Mode string `json:"mode,omitempty"`
}
type BrowserInfo struct {
	BrowserID   string              `json:"browser_id"`
	Engine      string              `json:"engine"`
	Version     string              `json:"version"`
	Headless    bool                `json:"headless"`
	State       string              `json:"state"`
	Targets     []BrowserTargetInfo `json:"targets"`
	ControlMode string              `json:"control_mode,omitempty"`
	Viewers     []Presence          `json:"viewers,omitempty"`
}
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}
type SnapshotElement struct {
	Ref       string `json:"ref"`
	Tag       string `json:"tag"`
	Role      string `json:"role"`
	Name      string `json:"name"`
	Rect      Rect   `json:"rect"`
	Enabled   bool   `json:"enabled"`
	Visible   bool   `json:"visible"`
	Href      string `json:"href"`
	InputType string `json:"input_type"`
	Text      string `json:"text"`
}
type BrowserSnapshot struct {
	URL      string `json:"url"`
	Title    string `json:"title"`
	Viewport struct {
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	} `json:"viewport"`
	Rev      string            `json:"rev"`
	Elements []SnapshotElement `json:"elements"`
}
type BrowserActionResult struct {
	OK        bool   `json:"ok"`
	Navigated bool   `json:"navigated"`
	Settled   bool   `json:"settled"`
	URL       string `json:"url"`
	Reason    string `json:"reason"`
	// InterruptedBy names what stopped a multi-step input early ("dialog") —
	// empty when the batch ran to completion. Progress/ProgressTotal carry
	// how far it got.
	InterruptedBy string `json:"interrupted_by,omitempty"`
	Progress      int    `json:"progress,omitempty"`
	ProgressTotal int    `json:"progress_total,omitempty"`
	// FieldResults carries per-field outcomes of a fill_form batch.
	FieldResults []BrowserFieldResult `json:"field_results,omitempty"`
	// CommandID is the exactly-once command handle (the idempotency key);
	// State is running|done|error for async execution.
	CommandID string `json:"command_id,omitempty"`
	State     string `json:"state,omitempty"`
}

// BrowserFieldResult is the per-field outcome of a fill_form batch entry.
type BrowserFieldResult struct {
	Field int    `json:"field"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// BrowserFieldFill is one entry of a FillForm batch: the target plus the
// value semantics of a lone fill.
type BrowserFieldFill struct {
	Target         ElementTarget `json:"target"`
	Text           string        `json:"text,omitempty"`
	SecretValue    bool          `json:"secret_value,omitempty"`
	AllowedOrigins []string      `json:"allowed_origins,omitempty"`
	TotpSeed       string        `json:"totp_seed,omitempty"`
}
type BrowserDownload struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	State    string `json:"state"`
	MIME     string `json:"mime"`
	URL      string `json:"url"`
}
type BrowserEvent struct {
	Seq      int64          `json:"seq"`
	Kind     string         `json:"kind"`
	TargetID string         `json:"target_id"`
	Usec     int64          `json:"usec"`
	Detail   map[string]any `json:"detail"`
}
type BrowserContext struct {
	ContextID   string `json:"context_id"`
	Proxy       string `json:"proxy"`
	TargetCount int    `json:"target_count"`
	CreatedUsec int64  `json:"created_usec"`
}

// ElementTarget identifies an element. Use BrowserRef, BrowserSelector, or
// BrowserCoords rather than populating the union-shaped fields manually.
type ElementTarget struct {
	By     string            `json:"by"`
	Value  string            `json:"value,omitempty"`
	Attrs  map[string]string `json:"attrs,omitempty"`
	Exact  bool              `json:"exact,omitempty"`
	Inner  *ElementTarget    `json:"inner,omitempty"`
	Pierce bool              `json:"pierce,omitempty"`
}

func BrowserRef(ref string) ElementTarget            { return ElementTarget{By: "ref", Value: ref} }
func BrowserSelector(by, value string) ElementTarget { return ElementTarget{By: by, Value: value} }
func BrowserCoords(x, y float64) ElementTarget {
	return ElementTarget{By: "coords", Attrs: map[string]string{"x": strconv.FormatFloat(x, 'f', -1, 64), "y": strconv.FormatFloat(y, 'f', -1, 64)}}
}

// BrowserFingerprint carries coherent device-persona claims for the
// browser's default context. Every field is optional — zero values are
// omitted from the wire, which is correct semantics because a zero claim
// (screen width 0, zero cores) is never a valid persona. Generated personas
// (the Persona seed) draw the hardware block as one correlated tuple;
// explicit claims override per field.
type BrowserFingerprint struct {
	UserAgent           string  `json:"user_agent,omitempty"`
	Platform            string  `json:"platform,omitempty"`
	UAFullVersion       string  `json:"ua_full_version,omitempty"`
	Locale              string  `json:"locale,omitempty"`
	TimezoneID          string  `json:"timezone_id,omitempty"`
	GeolocationLat      float64 `json:"geolocation_lat,omitempty"`
	GeolocationLon      float64 `json:"geolocation_lon,omitempty"`
	GeolocationAccuracy float64 `json:"geolocation_accuracy,omitempty"`
	Mobile              bool    `json:"mobile,omitempty"`
	ScreenWidth         int     `json:"screen_width,omitempty"`
	ScreenHeight        int     `json:"screen_height,omitempty"`
	DevicePixelRatio    float64 `json:"device_pixel_ratio,omitempty"`
	HardwareConcurrency int     `json:"hardware_concurrency,omitempty"`
	DeviceMemoryGB      int     `json:"device_memory_gb,omitempty"`
	WebGLVendor         string  `json:"webgl_vendor,omitempty"`
	WebGLRenderer       string  `json:"webgl_renderer,omitempty"`
	ColorDepth          int     `json:"color_depth,omitempty"`
}

// CaptchaSolverConfig arms autonomous captcha solving for the browser's
// lifetime. KeySecretRef is a vault secret reference — never the key
// material itself. Set either a vendor preset or an explicit endpoint.
type CaptchaSolverConfig struct {
	KeySecretRef string `json:"key_secret_ref"`
	Vendor       string `json:"vendor,omitempty"`
	Endpoint     string `json:"endpoint,omitempty"`
}

type BrowserOpenOptions struct {
	Engine        string
	Headless      *bool
	ProfileDir    string
	Args          []string
	URL           string
	CaptchaPolicy string
	// CaptchaSolver arms autonomous captcha solving for the browser's lifetime.
	CaptchaSolver *CaptchaSolverConfig
	Fingerprint   *BrowserFingerprint
	// BlockResources drops heavy passive resource classes
	// (image|media|font|stylesheet) for the browser's lifetime — proxied
	// egress is metered bandwidth, so this is the largest cost lever a
	// session has.
	BlockResources []string
	// SignAgentURL opts the browser into HTTP message-signatures identity:
	// every outbound request carries verifiable automation-identity
	// signature headers. The URL is where the deployment publishes its key
	// directory.
	SignAgentURL string
	// SignKeySeed is the ed25519 signing seed (base64, 32 bytes). Empty
	// means ephemeral — a keypair is generated for the browser's lifetime
	// and the public key is reported on the browser info.
	SignKeySeed string
	// Persona deterministically generates a coherent device persona from
	// any nonempty seed. Same seed, same persona; explicit fingerprint
	// fields win over generated values.
	Persona string
	// Stealth installs the automation-surface hygiene init script on
	// every document.
	Stealth bool
	// AllowedDomains is a comma-separated main-frame navigation allowlist —
	// empty means unrestricted.
	AllowedDomains string
	// IgnoreCertErrors accepts invalid certificates — test environments
	// only, never production.
	IgnoreCertErrors bool
	// Metadata attaches operator key-value labels to the browser.
	Metadata map[string]string
}

// RuntimeBrowserService is the semantic browser-control surface — lifecycle,
// navigation, actions, contexts, downloads, recordings, and the
// async-execution control plane.
//
// Design note — the POST .../browser/{bid}/mcp endpoint is deliberately not
// exposed here. That route is a protocol adaptation of the browser tool
// surface for MCP-native clients (agent runtimes speaking JSON-RPC), not a
// capability: every one of its tools maps 1:1 onto operations this service
// already exposes in typed, first-class form. Calling through it would give
// SDK users strictly less — untyped JSON-RPC envelopes instead of typed
// methods, presence semantics, and validation. SDKs model capabilities, not
// protocol bindings. A raw passthrough for users building MCP gateways is a
// documented deferred decision, not an oversight.
type RuntimeBrowserService struct {
	client          *Client
	mu              sync.Mutex
	defaultBrowsers map[string]string
}

func newRuntimeBrowserService(c *Client) *RuntimeBrowserService {
	return &RuntimeBrowserService{client: c, defaultBrowsers: make(map[string]string)}
}
func (s *RuntimeBrowserService) path(runtimeID, browserID, suffix string) string {
	return "runtime/" + runtimeID + "/browser/" + url.PathEscape(browserID) + suffix
}
func validateBrowserIDs(runtimeID, browserID string) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return validateNonEmpty(browserID, "browser_id")
}

func (s *RuntimeBrowserService) post(ctx context.Context, runtimeID, browserID, suffix string, body any, out any, options ...CallOption) error {
	if err := validateBrowserIDs(runtimeID, browserID); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodPost, agentsService, s.path(runtimeID, browserID, suffix), jsonBody{body}, out, options...)
}
func (s *RuntimeBrowserService) Open(ctx context.Context, runtimeID string, options BrowserOpenOptions, callOptions ...CallOption) (*BrowserInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body := map[string]any{"engine": firstNonEmpty(options.Engine, "chromium"), "headless": false}
	if options.Headless != nil {
		body["headless"] = *options.Headless
	}
	if options.ProfileDir != "" {
		body["profile_dir"] = options.ProfileDir
	}
	if options.Args != nil {
		body["args"] = options.Args
	}
	if options.URL != "" {
		body["url"] = options.URL
	}
	if options.CaptchaPolicy != "" {
		body["captcha_policy"] = options.CaptchaPolicy
	}
	if options.CaptchaSolver != nil {
		body["captcha_solver"] = options.CaptchaSolver
	}
	if options.Fingerprint != nil {
		body["fingerprint"] = options.Fingerprint
	}
	if len(options.BlockResources) > 0 {
		body["block_resources"] = options.BlockResources
	}
	if options.SignAgentURL != "" {
		body["sign_agent_url"] = options.SignAgentURL
	}
	if options.SignKeySeed != "" {
		body["sign_key_seed"] = options.SignKeySeed
	}
	if options.Persona != "" {
		body["persona"] = options.Persona
	}
	if options.Stealth {
		body["stealth"] = true
	}
	if options.AllowedDomains != "" {
		body["allowed_domains"] = options.AllowedDomains
	}
	if options.IgnoreCertErrors {
		body["ignore_cert_errors"] = true
	}
	if len(options.Metadata) > 0 {
		body["metadata"] = options.Metadata
	}
	var out BrowserInfo
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/browser/open", jsonBody{body}, &out, callOptions...)
	return &out, err
}
func (s *RuntimeBrowserService) ensure(ctx context.Context, runtimeID string) (string, error) {
	s.mu.Lock()
	bid := s.defaultBrowsers[runtimeID]
	s.mu.Unlock()
	if bid != "" {
		return bid, nil
	}
	info, err := s.Open(ctx, runtimeID, BrowserOpenOptions{})
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.defaultBrowsers[runtimeID] = info.BrowserID
	s.mu.Unlock()
	return info.BrowserID, nil
}
func (s *RuntimeBrowserService) Goto(ctx context.Context, runtimeID, pageURL string, options NavigateOptions, callOptions ...CallOption) (*NavigateResult, error) {
	bid, err := s.ensure(ctx, runtimeID)
	if err != nil {
		return nil, err
	}
	out, err := s.Navigate(ctx, runtimeID, bid, pageURL, options, callOptions...)
	if err != nil {
		var apiErr *Error
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			s.mu.Lock()
			delete(s.defaultBrowsers, runtimeID)
			s.mu.Unlock()
		}
	}
	return out, err
}
func (s *RuntimeBrowserService) Close(ctx context.Context, runtimeID, browserID string, options ...CallOption) error {
	s.mu.Lock()
	if s.defaultBrowsers[runtimeID] == browserID {
		delete(s.defaultBrowsers, runtimeID)
	}
	s.mu.Unlock()
	return s.post(ctx, runtimeID, browserID, "/close", nil, nil, options...)
}
func (s *RuntimeBrowserService) List(ctx context.Context, runtimeID string, options ...CallOption) ([]BrowserInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var response struct {
		Browsers []BrowserInfo `json:"browsers"`
	}
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/browser", nil, &response, options...)
	return response.Browsers, err
}
func (s *RuntimeBrowserService) Status(ctx context.Context, runtimeID, browserID string, options ...CallOption) (*BrowserInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(browserID, "browser_id"); err != nil {
		return nil, err
	}
	var out BrowserInfo
	err := s.client.do(ctx, http.MethodGet, agentsService, s.path(runtimeID, browserID, "/status"), nil, &out, options...)
	return &out, err
}

type NavigateOptions struct {
	TargetID  string
	WaitUntil string
	TimeoutMS int
}
type NavigateResult struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Navigated bool   `json:"navigated"`
	Settled   bool   `json:"settled"`
}

func (s *RuntimeBrowserService) Navigate(ctx context.Context, runtimeID, browserID, pageURL string, options NavigateOptions, callOptions ...CallOption) (*NavigateResult, error) {
	if err := validateNonEmpty(pageURL, "url"); err != nil {
		return nil, err
	}
	body := map[string]any{"target_id": options.TargetID, "url": pageURL, "wait_until": firstNonEmpty(options.WaitUntil, "load")}
	if options.TimeoutMS > 0 {
		body["timeout_ms"] = options.TimeoutMS
	}
	var out NavigateResult
	err := s.post(ctx, runtimeID, browserID, "/navigate", body, &out, callOptions...)
	return &out, err
}
func (s *RuntimeBrowserService) Command(ctx context.Context, runtimeID, browserID, verb, targetID string, options ...CallOption) (*BrowserTargetInfo, error) {
	if verb != "back" && verb != "forward" && verb != "reload" && verb != "activate" {
		return nil, invalidf("invalid browser command %q", verb)
	}
	var out BrowserTargetInfo
	err := s.post(ctx, runtimeID, browserID, "/"+url.PathEscape(verb), map[string]any{"target_id": targetID}, &out, options...)
	return &out, err
}
func (s *RuntimeBrowserService) Back(ctx context.Context, r, b string, options ...CallOption) (*BrowserTargetInfo, error) {
	return s.Command(ctx, r, b, "back", "", options...)
}
func (s *RuntimeBrowserService) Forward(ctx context.Context, r, b string, options ...CallOption) (*BrowserTargetInfo, error) {
	return s.Command(ctx, r, b, "forward", "", options...)
}
func (s *RuntimeBrowserService) Reload(ctx context.Context, r, b string, options ...CallOption) (*BrowserTargetInfo, error) {
	return s.Command(ctx, r, b, "reload", "", options...)
}
func (s *RuntimeBrowserService) Activate(ctx context.Context, r, b, targetID string, options ...CallOption) (*BrowserTargetInfo, error) {
	return s.Command(ctx, r, b, "activate", targetID, options...)
}

type BrowserScreenshotOptions struct {
	TargetID     string
	Format       string
	FullPage     bool
	Element      *ElementTarget
	Quality      int
	WaitStableMS int
	TimeoutMS    int
}
type BrowserImage struct {
	Data   string `json:"data"`
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (s *RuntimeBrowserService) Screenshot(ctx context.Context, runtimeID, browserID string, options BrowserScreenshotOptions, callOptions ...CallOption) (*BrowserImage, error) {
	body := map[string]any{"target_id": options.TargetID, "format": firstNonEmpty(options.Format, "png"), "full_page": options.FullPage}
	if options.Element != nil {
		body["element"] = *options.Element
	}
	if options.Quality > 0 {
		body["quality"] = options.Quality
	}
	if options.WaitStableMS > 0 {
		body["wait_stable_ms"] = options.WaitStableMS
	}
	if options.TimeoutMS > 0 {
		body["timeout_ms"] = options.TimeoutMS
	}
	var out BrowserImage
	err := s.post(ctx, runtimeID, browserID, "/screenshot", body, &out, callOptions...)
	return &out, err
}

type BrowserSnapshotOptions struct {
	TargetID     string
	ViewportOnly *bool
	Diff         string
	FilterRole   string
	FilterName   string
}

func (s *RuntimeBrowserService) Snapshot(ctx context.Context, runtimeID, browserID string, options BrowserSnapshotOptions, callOptions ...CallOption) (*BrowserSnapshot, error) {
	viewportOnly := true
	if options.ViewportOnly != nil {
		viewportOnly = *options.ViewportOnly
	}
	body := map[string]any{"target_id": options.TargetID, "viewport_only": viewportOnly, "diff": options.Diff, "filter_role": options.FilterRole, "filter_name": options.FilterName}
	var out BrowserSnapshot
	err := s.post(ctx, runtimeID, browserID, "/snapshot", body, &out, callOptions...)
	return &out, err
}

type EvaluateOptions struct {
	TargetID     string
	AwaitPromise *bool
	TimeoutMS    int
	World        string
}
type EvaluateResult struct {
	Value   any    `json:"value"`
	Error   string `json:"error"`
	IsError bool   `json:"is_error"`
}

func (s *RuntimeBrowserService) Evaluate(ctx context.Context, runtimeID, browserID, expression string, options EvaluateOptions, callOptions ...CallOption) (*EvaluateResult, error) {
	await := true
	if options.AwaitPromise != nil {
		await = *options.AwaitPromise
	}
	timeout := options.TimeoutMS
	if timeout == 0 {
		timeout = 30000
	}
	body := map[string]any{"target_id": options.TargetID, "expression": expression, "await_promise": await, "timeout_ms": timeout, "world": firstNonEmpty(options.World, "isolated")}
	var out EvaluateResult
	err := s.post(ctx, runtimeID, browserID, "/evaluate", body, &out, callOptions...)
	return &out, err
}

type BrowserActionOptions struct {
	Key             string
	TargetID        string
	Settle          *bool
	SettleTimeoutMS int
	Force           bool
	TargetTimeoutMS int
	Button          string
	ClickCount      int
	Text            string
	SecretRef       string
	// TotpSeed is an RFC 6238 seed (base32) — the time-stepped code is
	// derived at the point of use and never appears in any response.
	TotpSeed string
	// IdempotencyKey dedupes retries browser-scope: a duplicate delivery
	// returns the original outcome instead of re-executing; retried with
	// different parameters the key fails loudly.
	IdempotencyKey string
	// Wait is presence-tracked — nil preserves legacy synchronous behavior;
	// an explicit non-nil false opts into async execution whose outcome is
	// collected through ActionStatus. Async requires an IdempotencyKey.
	Wait       *bool
	DelayMS    int
	DX         int
	DY         int
	Option     string
	DropTarget *ElementTarget
	Paths      []string
}

func (s *RuntimeBrowserService) act(ctx context.Context, runtimeID, browserID, verb string, target *ElementTarget, options BrowserActionOptions, callOptions ...CallOption) (*BrowserActionResult, error) {
	if target != nil && target.By == "" && target.Value == "" {
		return nil, invalidf("element target is required")
	}
	body := map[string]any{"verb": verb, "target_id": options.TargetID, "settle": true, "force": options.Force}
	if options.Settle != nil {
		body["settle"] = *options.Settle
	}
	if options.SettleTimeoutMS > 0 {
		body["settle_timeout_ms"] = options.SettleTimeoutMS
	}
	if options.TargetTimeoutMS > 0 {
		body["target_timeout_ms"] = options.TargetTimeoutMS
	}
	if target != nil {
		body["target"] = *target
	}
	if options.Key != "" {
		body["key"] = options.Key
	}
	if options.Button != "" {
		body["button"] = options.Button
	}
	if options.ClickCount > 0 {
		body["click_count"] = options.ClickCount
	}
	if options.SecretRef != "" {
		body["secret_ref"] = options.SecretRef
	} else if options.Text != "" {
		body["text"] = options.Text
	}
	if options.DelayMS > 0 {
		body["delay_ms"] = options.DelayMS
	}
	if options.DX != 0 {
		body["dx"] = options.DX
	}
	if options.DY != 0 {
		body["dy"] = options.DY
	}
	if options.Option != "" {
		body["option"] = options.Option
	}
	if options.DropTarget != nil {
		body["drop_target"] = *options.DropTarget
	}
	if options.Paths != nil {
		body["paths"] = options.Paths
	}
	if options.TotpSeed != "" {
		body["totp_seed"] = options.TotpSeed
	}
	if options.IdempotencyKey != "" {
		body["idempotency_key"] = options.IdempotencyKey
	}
	if options.Wait != nil {
		body["wait"] = *options.Wait
	}
	var out BrowserActionResult
	err := s.post(ctx, runtimeID, browserID, "/actions/"+url.PathEscape(verb), body, &out, callOptions...)
	return &out, err
}
func (s *RuntimeBrowserService) Click(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	if o.Button == "" {
		o.Button = "left"
	}
	if o.ClickCount == 0 {
		o.ClickCount = 1
	}
	return s.act(ctx, r, b, "click", &t, o, c...)
}
func (s *RuntimeBrowserService) DoubleClick(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	if o.Button == "" {
		o.Button = "left"
	}
	return s.act(ctx, r, b, "dblclick", &t, o, c...)
}
func (s *RuntimeBrowserService) Hover(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	return s.act(ctx, r, b, "hover", &t, o, c...)
}
func (s *RuntimeBrowserService) Fill(ctx context.Context, r, b string, t ElementTarget, text string, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	if text == "" {
		return nil, invalidf("text must not be empty")
	}
	o.Text = text
	return s.act(ctx, r, b, "fill", &t, o, c...)
}
func (s *RuntimeBrowserService) FillSecret(ctx context.Context, r, b string, t ElementTarget, secretRef string, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	o.SecretRef = secretRef
	return s.act(ctx, r, b, "fill", &t, o, c...)
}
func (s *RuntimeBrowserService) Type(ctx context.Context, r, b string, t ElementTarget, text string, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	o.Text = text
	return s.act(ctx, r, b, "type", &t, o, c...)
}
func (s *RuntimeBrowserService) Press(ctx context.Context, r, b, key string, t *ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	if key == "" {
		return nil, invalidf("key must not be empty")
	}
	o.Key = key
	return s.act(ctx, r, b, "press", t, o, c...)
}

func (s *RuntimeBrowserService) Hotkey(ctx context.Context, r, b string, keys []string, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	if len(keys) == 0 {
		return nil, invalidf("keys must not be empty")
	}
	body := mergeMaps(map[string]any{"keys": keys}, actionBase(o))
	var out BrowserActionResult
	err := s.post(ctx, r, b, "/actions/hotkey", body, &out, c...)
	return &out, err
}
func (s *RuntimeBrowserService) Scroll(ctx context.Context, r, b string, t *ElementTarget, dx, dy int, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	o.DX = dx
	o.DY = dy
	return s.act(ctx, r, b, "scroll", t, o, c...)
}
func (s *RuntimeBrowserService) Select(ctx context.Context, r, b string, t ElementTarget, option string, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	if option == "" {
		return nil, invalidf("option must not be empty")
	}
	o.Option = option
	return s.act(ctx, r, b, "select", &t, o, c...)
}
func (s *RuntimeBrowserService) Check(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	return s.act(ctx, r, b, "check", &t, o, c...)
}
func (s *RuntimeBrowserService) Uncheck(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	return s.act(ctx, r, b, "uncheck", &t, o, c...)
}
func (s *RuntimeBrowserService) Focus(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	return s.act(ctx, r, b, "focus", &t, o, c...)
}
func (s *RuntimeBrowserService) Blur(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	return s.act(ctx, r, b, "blur", &t, o, c...)
}
func (s *RuntimeBrowserService) ScrollIntoView(ctx context.Context, r, b string, t ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	return s.act(ctx, r, b, "scroll_into_view", &t, o, c...)
}
func (s *RuntimeBrowserService) DragTo(ctx context.Context, r, b string, t, drop ElementTarget, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	o.DropTarget = &drop
	return s.act(ctx, r, b, "drag_to", &t, o, c...)
}
func (s *RuntimeBrowserService) Upload(ctx context.Context, r, b string, t ElementTarget, paths []string, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	if len(paths) == 0 {
		return nil, invalidf("paths must not be empty")
	}
	o.Paths = paths
	return s.act(ctx, r, b, "upload", &t, o, c...)
}
func actionBase(o BrowserActionOptions) map[string]any {
	body := map[string]any{"target_id": o.TargetID, "settle": true, "force": o.Force}
	if o.Settle != nil {
		body["settle"] = *o.Settle
	}
	if o.SettleTimeoutMS > 0 {
		body["settle_timeout_ms"] = o.SettleTimeoutMS
	}
	if o.TargetTimeoutMS > 0 {
		body["target_timeout_ms"] = o.TargetTimeoutMS
	}
	return body
}
func mergeMaps(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range b {
		out[k] = v
	}
	for k, v := range a {
		out[k] = v
	}
	return out
}

func (s *RuntimeBrowserService) Dialog(ctx context.Context, r, b string, accept bool, promptText string, autoDismiss bool, targetID string, options ...CallOption) error {
	return s.post(ctx, r, b, "/dialog", map[string]any{"target_id": targetID, "accept": accept, "prompt_text": promptText, "auto_dismiss": autoDismiss}, nil, options...)
}

type BrowserTargetsResult struct {
	TargetID string              `json:"target_id"`
	Targets  []BrowserTargetInfo `json:"targets"`
}

func (s *RuntimeBrowserService) Targets(ctx context.Context, r, b, pageURL string, activate bool, contextID string, options ...CallOption) (*BrowserTargetsResult, error) {
	body := map[string]any{"url": pageURL, "activate": activate}
	if contextID != "" {
		body["context_id"] = contextID
	}
	var out BrowserTargetsResult
	err := s.post(ctx, r, b, "/targets", body, &out, options...)
	return &out, err
}

// BrowserDownloadsOptions tunes a downloads listing — WaitName blocks until
// that file lands (TimeoutMS bounds the wait), Filter substring-matches
// filename/url, State selects in_progress|completed|canceled (empty = all),
// Limit/Offset paginate (Limit 0 = all).
type BrowserDownloadsOptions struct {
	WaitName  string
	TimeoutMS int
	Filter    string
	State     string
	Limit     int
	Offset    int
}

func (s *RuntimeBrowserService) Downloads(ctx context.Context, r, b string, list BrowserDownloadsOptions, options ...CallOption) ([]BrowserDownload, error) {
	var response struct {
		Downloads []BrowserDownload `json:"downloads"`
	}
	body := map[string]any{"wait_name": list.WaitName, "timeout_ms": list.TimeoutMS}
	if list.Filter != "" {
		body["filter"] = list.Filter
	}
	if list.State != "" {
		body["state"] = list.State
	}
	if list.Limit != 0 {
		body["limit"] = list.Limit
	}
	if list.Offset != 0 {
		body["offset"] = list.Offset
	}
	err := s.post(ctx, r, b, "/downloads", body, &response, options...)
	return response.Downloads, err
}

type BrowserDownloadResult struct {
	Entry *BrowserDownload
	Data  string
	// Sha256 is the file's hex digest — present only when the fetch asked
	// for it (BrowserDownloadGetOptions.WantChecksum) and the file was
	// readable server-side.
	Sha256 string
}

// BrowserDownloadGetOptions tunes a download fetch — MetaOnly returns the
// entry without bytes; WantChecksum includes the file's SHA-256 so callers
// can verify integrity without trusting the transport.
type BrowserDownloadGetOptions struct {
	MetaOnly     bool
	WantChecksum bool
}

func (s *RuntimeBrowserService) Download(ctx context.Context, r, b, downloadID string, get BrowserDownloadGetOptions, options ...CallOption) (*BrowserDownloadResult, error) {
	if err := validateBrowserIDs(r, b); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(downloadID, "download_id"); err != nil {
		return nil, err
	}
	endpoint := s.path(r, b, "/downloads/"+url.PathEscape(downloadID))
	qs := make([]string, 0, 2)
	if get.MetaOnly {
		qs = append(qs, "meta_only=true")
	}
	if get.WantChecksum {
		qs = append(qs, "want_checksum=true")
	}
	if len(qs) > 0 {
		endpoint += "?" + strings.Join(qs, "&")
	}
	var raw struct {
		Entry  *BrowserDownload `json:"entry"`
		Data   string           `json:"data"`
		Sha256 string           `json:"sha256"`
	}
	err := s.client.do(ctx, http.MethodGet, agentsService, endpoint, nil, &raw, options...)
	return &BrowserDownloadResult{Entry: raw.Entry, Data: raw.Data, Sha256: raw.Sha256}, err
}
func (s *RuntimeBrowserService) DeleteDownload(ctx context.Context, r, b, downloadID string, deleteFile bool, options ...CallOption) (map[string]any, error) {
	if err := validateBrowserIDs(r, b); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(downloadID, "download_id"); err != nil {
		return nil, err
	}
	endpoint := s.path(r, b, "/downloads/"+url.PathEscape(downloadID))
	if deleteFile {
		endpoint += "?delete_file=true"
	}
	var out map[string]any
	err := s.client.do(ctx, http.MethodDelete, agentsService, endpoint, nil, &out, options...)
	return out, err
}

type BrowserPDFMargins struct {
	Top    float64
	Bottom float64
	Left   float64
	Right  float64
}

type BrowserPDFOptions struct {
	Landscape       bool
	PrintBackground *bool
	PageRanges      string
	PaperWidthIn    float64
	PaperHeightIn   float64
	MarginsIn       BrowserPDFMargins
}

type BrowserPDF struct {
	Data   string `json:"data"`
	Format string `json:"format"`
}

func (s *RuntimeBrowserService) PDF(ctx context.Context, r, b, targetID string, params BrowserPDFOptions, options ...CallOption) (*BrowserPDF, error) {
	if err := validateNonEmpty(targetID, "target_id"); err != nil {
		return nil, err
	}
	printBackground := true
	if params.PrintBackground != nil {
		printBackground = *params.PrintBackground
	}
	body := map[string]any{
		"landscape":        params.Landscape,
		"print_background": printBackground,
		"page_ranges":      params.PageRanges,
		"paper_width_in":   params.PaperWidthIn,
		"paper_height_in":  params.PaperHeightIn,
		"margin_top_in":    params.MarginsIn.Top,
		"margin_bottom_in": params.MarginsIn.Bottom,
		"margin_left_in":   params.MarginsIn.Left,
		"margin_right_in":  params.MarginsIn.Right,
	}
	var out BrowserPDF
	err := s.post(ctx, r, b, "/targets/"+url.PathEscape(targetID)+"/pdf", body, &out, options...)
	return &out, err
}
func (s *RuntimeBrowserService) Raw(ctx context.Context, method, r, b, suffix string, body map[string]any, out any, options ...CallOption) error {
	if err := validateBrowserIDs(r, b); err != nil {
		return err
	}
	if !strings.HasPrefix(suffix, "/") || strings.ContainsRune(suffix, 0) {
		return invalidf("browser raw suffix must be an absolute path suffix")
	}
	pathPart := strings.SplitN(suffix, "?", 2)[0]
	for _, part := range strings.Split(pathPart, "/") {
		if part == ".." {
			return invalidf("browser raw suffix must not contain directory traversal")
		}
	}
	return s.client.do(ctx, method, agentsService, s.path(r, b, suffix), jsonBody{body}, out, options...)
}

type BrowserViewResult map[string]any

func (s *RuntimeBrowserService) View(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (BrowserViewResult, error) {
	var out BrowserViewResult
	err := s.post(ctx, r, b, "/view", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) ViewControl(ctx context.Context, r, b, mode string, options ...CallOption) error {
	if mode != "shared" && mode != "human" && mode != "agent" {
		return invalidf("invalid browser control mode %q", mode)
	}
	return s.post(ctx, r, b, "/view/control", map[string]any{"mode": mode}, nil, options...)
}

type BrowserEventStream struct {
	body    io.Closer
	decoder *SSEDecoder
}

func (s *BrowserEventStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	return s.body.Close()
}
func (s *BrowserEventStream) Recv() (*BrowserEvent, error) {
	for {
		raw, err := s.decoder.Next()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(raw.Data) == "" {
			continue
		}
		var out BrowserEvent
		if json.Unmarshal([]byte(raw.Data), &out) != nil {
			continue
		}
		return &out, nil
	}
}
func (s *RuntimeBrowserService) Events(ctx context.Context, r, b string, since int64, lastEventID string, waitMS int, options ...CallOption) (*BrowserEventStream, error) {
	if err := validateBrowserIDs(r, b); err != nil {
		return nil, err
	}
	q := url.Values{}
	if since != 0 {
		q.Set("since", strconv.FormatInt(since, 10))
	}
	if waitMS > 0 {
		q.Set("wait_ms", strconv.Itoa(waitMS))
	}
	endpoint := s.path(r, b, "/events")
	if len(q) > 0 {
		endpoint += "?" + q.Encode()
	}
	if lastEventID != "" {
		options = append([]CallOption{WithCallHeader("Last-Event-ID", lastEventID)}, options...)
	}
	resp, err := s.client.stream(ctx, http.MethodGet, agentsService, endpoint, nil, options...)
	if err != nil {
		return nil, err
	}
	return &BrowserEventStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}
func (s *RuntimeBrowserService) ContextCreate(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (*BrowserContext, error) {
	var out BrowserContext
	err := s.post(ctx, r, b, "/context", params, &out, options...)
	return &out, err
}
func (s *RuntimeBrowserService) Contexts(ctx context.Context, r, b string, options ...CallOption) ([]BrowserContext, error) {
	if err := validateBrowserIDs(r, b); err != nil {
		return nil, err
	}
	var response struct {
		Contexts []BrowserContext `json:"contexts"`
	}
	err := s.client.do(ctx, http.MethodGet, agentsService, s.path(r, b, "/contexts"), nil, &response, options...)
	return response.Contexts, err
}
func (s *RuntimeBrowserService) ContextDelete(ctx context.Context, r, b, contextID string, options ...CallOption) error {
	if err := validateBrowserIDs(r, b); err != nil {
		return err
	}
	if err := validateNonEmpty(contextID, "context_id"); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodDelete, agentsService, s.path(r, b, "/context/"+url.PathEscape(contextID)), nil, nil, options...)
}
func (s *RuntimeBrowserService) StorageExport(ctx context.Context, r, b, contextID string, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"context_id": contextID}
	var out map[string]any
	err := s.post(ctx, r, b, "/storage/export", body, &out, options...)
	if err != nil {
		return nil, err
	}
	if state, ok := out["storage_state"].(map[string]any); ok {
		return state, nil
	}
	return out, nil
}
func (s *RuntimeBrowserService) StorageImport(ctx context.Context, r, b string, state map[string]any, contextID string, options ...CallOption) error {
	body := map[string]any{"context_id": contextID, "storage_state": state}
	return s.post(ctx, r, b, "/storage/import", body, nil, options...)
}
func (s *RuntimeBrowserService) Emulate(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/emulate", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) Intercept(ctx context.Context, r, b string, rules []map[string]any, targetID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/intercept", map[string]any{"target_id": targetID, "rules": rules}, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) InterceptClear(ctx context.Context, r, b string, ruleIDs []string, targetID string, options ...CallOption) (map[string]any, error) {
	body := map[string]any{}
	if targetID != "" {
		body["target_id"] = targetID
	}
	if len(ruleIDs) > 0 {
		body["rule_ids"] = ruleIDs
	}
	var out map[string]any
	err := s.post(ctx, r, b, "/intercept/clear", body, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) Auth(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/auth", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) ExtensionLoad(ctx context.Context, r, b, path string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/extensions/load", map[string]any{"path": path}, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) ExtensionUnload(ctx context.Context, r, b, extensionID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/extensions/unload", map[string]any{"extension_id": extensionID}, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) CDPEndpoint(ctx context.Context, r, b string, port int, token string, options ...CallOption) (map[string]any, error) {
	body := map[string]any{}
	if port > 0 {
		body["port"] = port
	}
	if token != "" {
		body["token"] = token
	}
	var out map[string]any
	err := s.post(ctx, r, b, "/cdp_endpoint", body, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) CDPEndpointStop(ctx context.Context, r, b string, options ...CallOption) error {
	return s.post(ctx, r, b, "/cdp_endpoint/stop", nil, nil, options...)
}

// BiDiEndpoint starts a tokened WebDriver-BiDi WebSocket endpoint — the
// attach point for BiDi-speaking drivers. Same endpoint mechanics as
// CDPEndpoint: token-gated, loopback on the runtime. A zero token mints one
// server-side; the returned map carries port, path, and token.
func (s *RuntimeBrowserService) BiDiEndpoint(ctx context.Context, r, b string, port int, token string, options ...CallOption) (map[string]any, error) {
	body := map[string]any{}
	if port != 0 {
		body["port"] = port
	}
	if token != "" {
		body["token"] = token
	}
	var out map[string]any
	err := s.post(ctx, r, b, "/bidi_endpoint", body, &out, options...)
	return out, err
}

// BiDiEndpointStop tears down the BiDi endpoint.
func (s *RuntimeBrowserService) BiDiEndpointStop(ctx context.Context, r, b string, options ...CallOption) error {
	return s.post(ctx, r, b, "/bidi_endpoint/stop", nil, nil, options...)
}

// WaitControl blocks until the browser's control mode becomes the requested
// one (shared|human|agent) — the wait half of the human-handoff loop: a
// captcha handoff or an operator taking control pauses agent input, and this
// call is how the driver learns the operator finished. timeoutMS 0 uses the
// server default (120s, capped 1h); a timeout returns the live mode rather
// than an error.
func (s *RuntimeBrowserService) WaitControl(ctx context.Context, r, b, mode string, timeoutMS int, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"mode": mode}
	if timeoutMS > 0 {
		body["timeout_ms"] = timeoutMS
	}
	var out map[string]any
	err := s.post(ctx, r, b, "/wait_control", body, &out, options...)
	return out, err
}

// CaptchaSolve injects a solver-issued challenge token into the detected
// widget — the guest half of the solve loop. Obtain the token from your
// solver service for the sitekey/provider carried on the captcha event;
// tokens are short-lived secrets and never appear in any response. Unknown
// providers are refused — use the human-handoff loop instead.
func (s *RuntimeBrowserService) CaptchaSolve(ctx context.Context, r, b, token, targetID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/captcha_solve", map[string]any{"token": token, "target_id": targetID}, &out, options...)
	return out, err
}

// ActionStatus polls or long-polls an async command handle — the companion
// to actions run with Wait set false. waitMS 0 is a non-blocking poll;
// otherwise the call blocks to terminal state or the deadline. The result
// carries the same shape the action itself returns, with State
// running|done|error|canceled.
func (s *RuntimeBrowserService) ActionStatus(ctx context.Context, r, b, commandID string, waitMS int, options ...CallOption) (*BrowserActionResult, error) {
	body := map[string]any{"command_id": commandID}
	if waitMS > 0 {
		body["wait_ms"] = waitMS
	}
	var out BrowserActionResult
	err := s.post(ctx, r, b, "/action_status", body, &out, options...)
	return &out, err
}

// ActionCancel cooperatively cancels a running command — cancellation is
// observed at input-safe checkpoints, partial progress reports honestly, and
// the terminal record reads State canceled. Canceling a finished command
// replays its terminal outcome; unknown handles error.
func (s *RuntimeBrowserService) ActionCancel(ctx context.Context, r, b, commandID string, graceMS int, options ...CallOption) (*BrowserActionResult, error) {
	body := map[string]any{"command_id": commandID}
	if graceMS > 0 {
		body["grace_ms"] = graceMS
	}
	var out BrowserActionResult
	err := s.post(ctx, r, b, "/action_cancel", body, &out, options...)
	return &out, err
}

// BrowserFetchResult is the outcome of an HTTP GET through the browser's
// own network stack.
type BrowserFetchResult struct {
	Success    bool              `json:"success"`
	Status     int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	BodyBase64 string            `json:"body_base64"`
	Truncated  bool              `json:"truncated"`
	Error      string            `json:"error"`
	BytesTotal int64             `json:"bytes_total"`
}

// Fetch issues an HTTP GET through the browser's own network stack — the
// browser's TLS fingerprint, the context's cookie jar, and the proxy chain
// apply exactly as they do to navigation.
func (s *RuntimeBrowserService) Fetch(ctx context.Context, r, b, url, targetID string, timeoutMS, maxBytes int, disableCache bool, options ...CallOption) (*BrowserFetchResult, error) {
	body := map[string]any{"method": "GET", "url": url, "target_id": targetID}
	if timeoutMS > 0 {
		body["timeout_ms"] = timeoutMS
	}
	if maxBytes > 0 {
		body["max_bytes"] = maxBytes
	}
	if disableCache {
		body["disable_cache"] = true
	}
	var out BrowserFetchResult
	err := s.post(ctx, r, b, "/fetch", body, &out, options...)
	return &out, err
}

// BrowserPauseRule is one declarative human-handoff trigger — Kind is
// captcha, dialog, url, or selector; Pattern carries the url substring or
// css selector for those kinds.
type BrowserPauseRule struct {
	Kind    string `json:"kind"`
	Pattern string `json:"pattern,omitempty"`
}

// PauseRules sets declarative human-handoff triggers — the first match
// flips control to human and disarms (one-shot). Replace semantics; an
// empty slice clears.
func (s *RuntimeBrowserService) PauseRules(ctx context.Context, r, b string, rules []BrowserPauseRule, options ...CallOption) error {
	body := map[string]any{"rules": rules}
	var out map[string]any
	err := s.post(ctx, r, b, "/pause_rules", body, &out, options...)
	return err
}

// FillForm fills many fields in one call — every field resolved,
// actionability-gated, and filled sharing a single settle. Per-field
// outcomes ride FieldResults in the result: one bad field does not block
// the rest; a dialog interruption stops the batch honestly with partial
// progress.
func (s *RuntimeBrowserService) FillForm(ctx context.Context, r, b string, fields []BrowserFieldFill, o BrowserActionOptions, c ...CallOption) (*BrowserActionResult, error) {
	body := map[string]any{"verb": "fill_form", "target_id": o.TargetID, "settle": true, "fields": fields}
	if o.Settle != nil {
		body["settle"] = *o.Settle
	}
	if o.SettleTimeoutMS > 0 {
		body["settle_timeout_ms"] = o.SettleTimeoutMS
	}
	if o.TargetTimeoutMS > 0 {
		body["target_timeout_ms"] = o.TargetTimeoutMS
	}
	if o.IdempotencyKey != "" {
		body["idempotency_key"] = o.IdempotencyKey
	}
	if o.Wait != nil {
		body["wait"] = *o.Wait
	}
	var out BrowserActionResult
	err := s.post(ctx, r, b, "/actions/fill_form", body, &out, c...)
	return &out, err
}
func (s *RuntimeBrowserService) ApprovalRequest(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/approvals", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) ApprovalResolve(ctx context.Context, r, b, approvalID string, approved bool, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/approvals/"+url.PathEscape(approvalID)+"/resolve", map[string]any{"approved": approved}, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) Content(ctx context.Context, r, b, targetID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/content", map[string]any{"target_id": targetID}, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) Cookies(ctx context.Context, r, b string, op map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/cookies", op, &out, options...)
	return out, err
}

// BrowserCookieOptions scopes a cookie operation.
type BrowserCookieOptions struct {
	URL       string
	ContextID string
	Attrs     map[string]any
}

func (s *RuntimeBrowserService) SetCookie(ctx context.Context, r, b, name, value string, cookie BrowserCookieOptions, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"op": "set", "name": name, "value": value}
	if cookie.URL != "" {
		body["url"] = cookie.URL
	}
	if cookie.ContextID != "" {
		body["context_id"] = cookie.ContextID
	}
	if cookie.Attrs != nil {
		body["attrs"] = cookie.Attrs
	}
	return s.Cookies(ctx, r, b, body, options...)
}
func (s *RuntimeBrowserService) DeleteCookie(ctx context.Context, r, b, name string, cookie BrowserCookieOptions, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"op": "delete", "name": name}
	if cookie.URL != "" {
		body["url"] = cookie.URL
	}
	if cookie.ContextID != "" {
		body["context_id"] = cookie.ContextID
	}
	return s.Cookies(ctx, r, b, body, options...)
}
func (s *RuntimeBrowserService) ClearCookies(ctx context.Context, r, b, contextID string, options ...CallOption) (map[string]any, error) {
	body := map[string]any{"op": "clear"}
	if contextID != "" {
		body["context_id"] = contextID
	}
	return s.Cookies(ctx, r, b, body, options...)
}

// BrowserRecordingOptions tunes a per-target recording start. Format is
// "mp4" (default — the single-file archival form) or "hls" (the
// keyframe-aligned segment package for streaming playback), fixed for the
// recording's life.
type BrowserRecordingOptions struct {
	Fps     int
	Quality int
	Format  string
}

func (s *RuntimeBrowserService) RecordingStart(ctx context.Context, r, b, targetID string, rec BrowserRecordingOptions, options ...CallOption) (map[string]any, error) {
	params := map[string]any{}
	if rec.Fps != 0 {
		params["fps"] = rec.Fps
	}
	if rec.Quality != 0 {
		params["quality"] = rec.Quality
	}
	if rec.Format != "" {
		params["format"] = rec.Format
	}
	var out map[string]any
	err := s.post(ctx, r, b, "/targets/"+url.PathEscape(targetID)+"/recording/start", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) RecordingStop(ctx context.Context, r, b, targetID string, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/targets/"+url.PathEscape(targetID)+"/recording/stop", nil, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) RecordingExport(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/recordings/export", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) ProfileExport(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/profile/export", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) ProfileImport(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/profile/import", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) Replay(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/replay", params, &out, options...)
	return out, err
}
func (s *RuntimeBrowserService) Fork(ctx context.Context, r, b string, params map[string]any, options ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.post(ctx, r, b, "/fork", params, &out, options...)
	return out, err
}
