package gravixlayer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const agentsService = "v1/agents"

type RuntimeService struct {
	client *Client

	Files     *RuntimeFilesService
	PTY       *RuntimePTYService
	Git       *RuntimeGitService
	Services  *RuntimeServicesService
	Commands  *RuntimeCommandsService
	Templates *RuntimeTemplatesService
	Mounts    *RuntimeMountsService
	Browser   *RuntimeBrowserService
	Display   *RuntimeDisplayService
	Desktop   *RuntimeDesktopService
}

// RuntimeTemplatesService lists templates from which runtimes can boot.
type RuntimeTemplatesService struct{ client *Client }

func (s *RuntimeTemplatesService) List(ctx context.Context, limit, offset int, options ...CallOption) (*TemplateListResponse, error) {
	var out TemplateListResponse
	err := s.client.do(ctx, http.MethodGet, agentsService, listQuery("template", limit, offset, map[string]string{"kind": "sandbox"}), nil, &out, options...)
	if out.Limit == 0 {
		out.Limit = firstNonZero(limit, 100)
	}
	return &out, err
}

func newRuntimeService(c *Client) *RuntimeService {
	r := &RuntimeService{client: c}
	r.Files = &RuntimeFilesService{client: c}
	r.PTY = &RuntimePTYService{client: c}
	r.Git = &RuntimeGitService{client: c}
	r.Services = &RuntimeServicesService{client: c}
	r.Commands = &RuntimeCommandsService{client: c}
	r.Templates = &RuntimeTemplatesService{client: c}
	r.Mounts = &RuntimeMountsService{client: c}
	r.Browser = newRuntimeBrowserService(c)
	r.Display = &RuntimeDisplayService{client: c}
	r.Desktop = &RuntimeDesktopService{client: c}
	return r
}

// IdleConfig carries one idle auto-pause update. Nil fields are left
// unchanged server-side.
type IdleConfig struct {
	AutoPause        *bool
	IdlePauseSeconds *int
}

type CreateRuntimeOptions struct {
	Cloud            string            `json:"cloud,omitempty"`
	Region           string            `json:"region,omitempty"`
	Template         string            `json:"template,omitempty"`
	TimeoutSeconds   *int              `json:"timeout,omitempty"`
	EnvVars          map[string]string `json:"env_vars,omitempty"`
	Metadata         map[string]any    `json:"metadata,omitempty"`
	InternetAccess   *bool             `json:"internet_access,omitempty"`
	Providers        []string          `json:"providers,omitempty"`
	NetworkPolicyIDs []string          `json:"network_policy_ids,omitempty"`
	Mounts           []MountInput      `json:"mounts,omitempty"`
	Snapshot         string            `json:"snapshot,omitempty"`
	// MCP is the explicit MCP attach spec — an object of the shape
	// `{"servers": [{"server": "<key|uuid>", "allow": [...], "deny": [...],
	// "credential_id": ..., "enabled": ...}], "settings": {...}}`. An explicit
	// empty server list means "no MCP servers"; absent leaves the platform
	// default chain in place.
	MCP map[string]any `json:"mcp,omitempty"`
	// Wait selects the creation contract. The default (nil or true) blocks
	// until the runtime is running and returns its full record with 201.
	// false opts into the async contract: the API returns 202 as soon as the
	// durable creating row is committed, and the caller polls Get for the
	// transition to running or a terminal status.
	Wait *bool `json:"wait,omitempty"`
	// AutoPause selects whether the idle auto-pause sweep may convict this
	// runtime. Nil applies the platform posture (off — opt-in).
	AutoPause *bool `json:"auto_pause,omitempty"`
	// IdlePauseSeconds is the continuous verified-quiet idle window before
	// the sweep pauses the runtime — bounded 300–43200 server-side,
	// defaulting to 1800. This is not the sandbox lifetime
	// (TimeoutSeconds); it is how long the machine may sit idle before it
	// suspends.
	IdlePauseSeconds *int `json:"idle_pause_seconds,omitempty"`
}

func (o *CreateRuntimeOptions) body(defaultCloud, defaultRegion string) (map[string]any, error) {
	cloud := firstNonEmpty(o.Cloud, defaultCloud)
	region := firstNonEmpty(o.Region, defaultRegion)
	if o.Snapshot != "" && o.Template != "" && o.Template != "base-small" {
		return nil, invalidf("template and snapshot are mutually exclusive")
	}
	body := map[string]any{}
	// Cloud and region share one contract: carried only when the caller
	// chose one — the endpoint and the body then agree by construction.
	// Unset, the server resolves the platform default placement: the default
	// lives in one place and the client never hardcodes it.
	if cloud != "" {
		body["cloud"] = cloud
	}
	if region != "" {
		body["region"] = region
	}
	if o.Snapshot != "" {
		body["snapshot"] = o.Snapshot
	} else {
		body["template"] = firstNonEmpty(o.Template, "base-small")
	}
	if o.TimeoutSeconds != nil {
		if *o.TimeoutSeconds < 1 {
			return nil, invalidf("timeout must be a positive integer number of seconds")
		}
		body["timeout"] = *o.TimeoutSeconds
	}
	if o.EnvVars != nil {
		body["env_vars"] = o.EnvVars
	}
	if o.Metadata != nil {
		body["metadata"] = o.Metadata
	}
	if o.InternetAccess != nil {
		body["internet_access"] = *o.InternetAccess
	}
	if o.Providers != nil {
		body["providers"] = o.Providers
	}
	if o.NetworkPolicyIDs != nil {
		body["network_policy_ids"] = o.NetworkPolicyIDs
	}
	if o.Mounts != nil {
		if len(o.Mounts) > 8 {
			return nil, invalidf("at most 8 mounts per runtime, got %d", len(o.Mounts))
		}
		mounts := make([]map[string]any, len(o.Mounts))
		for i, mount := range o.Mounts {
			b, err := mount.body()
			if err != nil {
				return nil, err
			}
			mounts[i] = b
		}
		body["mounts"] = mounts
	}
	if o.MCP != nil {
		body["mcp"] = o.MCP
	}
	if o.AutoPause != nil {
		body["auto_pause"] = *o.AutoPause
	}
	if o.IdlePauseSeconds != nil {
		body["idle_pause_seconds"] = *o.IdlePauseSeconds
	}
	if o.Wait != nil {
		body["wait"] = *o.Wait
	}
	return body, nil
}

func (s *RuntimeService) Create(ctx context.Context, options CreateRuntimeOptions, callOptions ...CallOption) (*RuntimeInfo, error) {
	body, err := options.body(s.client.cloud, s.client.region)
	if err != nil {
		return nil, err
	}
	if options.Snapshot != "" {
		callOptions = append([]CallOption{WithRequestTimeout(180 * time.Second)}, callOptions...)
	}
	var out RuntimeInfo
	if err := s.client.do(ctx, http.MethodPost, agentsService, "runtime", jsonBody{body}, &out, callOptions...); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *RuntimeService) List(ctx context.Context, limit, offset int, options ...CallOption) (*RuntimeList, error) {
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	var response struct {
		Runtimes []RuntimeInfo `json:"runtimes"`
		Total    int           `json:"total"`
	}
	if err := s.client.do(ctx, http.MethodGet, agentsService, fmt.Sprintf("runtime?limit=%d&offset=%d", limit, offset), nil, &response, options...); err != nil {
		return nil, err
	}
	if response.Total == 0 && len(response.Runtimes) != 0 {
		response.Total = len(response.Runtimes)
	}
	return &RuntimeList{Runtimes: response.Runtimes, Total: response.Total}, nil
}

func (s *RuntimeService) Get(ctx context.Context, runtimeID string, options ...CallOption) (*RuntimeInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out RuntimeInfo
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID, nil, &out, options...)
	return &out, err
}

func (s *RuntimeService) Kill(ctx context.Context, runtimeID string, options ...CallOption) (*RuntimeKillResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out RuntimeKillResponse
	err := s.client.do(ctx, http.MethodDelete, agentsService, "runtime/"+runtimeID, nil, &out, options...)
	if out.RuntimeID == "" {
		out.RuntimeID = runtimeID
	}
	return &out, err
}

func (s *RuntimeService) Connect(ctx context.Context, runtimeID string, options ...CallOption) (*RuntimeInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/connect", nil, nil, options...); err != nil {
		return nil, err
	}
	return s.Get(ctx, runtimeID, options...)
}

func (s *RuntimeService) SetTimeout(ctx context.Context, runtimeID string, timeoutSeconds int, options ...CallOption) (*RuntimeTimeoutResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if timeoutSeconds < 1 {
		return nil, invalidf("timeout must be a positive integer number of seconds")
	}
	var out RuntimeTimeoutResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/timeout", jsonBody{map[string]any{"timeout": timeoutSeconds}}, &out, options...)
	return &out, err
}

// SetIdleConfig updates a running runtime's idle auto-pause configuration.
// At least one field must be non-nil — an empty update fails client-side
// rather than round-tripping a guaranteed 400. A nil field keeps its
// current value; the new posture takes effect on the next sweep cycle.
func (s *RuntimeService) SetIdleConfig(ctx context.Context, runtimeID string, config IdleConfig, options ...CallOption) (*RuntimeIdleResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if config.AutoPause == nil && config.IdlePauseSeconds == nil {
		return nil, invalidf("at least one of AutoPause or IdlePauseSeconds is required")
	}
	body := map[string]any{}
	if config.AutoPause != nil {
		body["auto_pause"] = *config.AutoPause
	}
	if config.IdlePauseSeconds != nil {
		body["idle_pause_seconds"] = *config.IdlePauseSeconds
	}
	var out RuntimeIdleResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/idle", jsonBody{body}, &out, options...)
	return &out, err
}

func (s *RuntimeService) Metrics(ctx context.Context, runtimeID string, options ...CallOption) (*RuntimeMetrics, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out RuntimeMetrics
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/metrics", nil, &out, options...)
	return &out, err
}

// MetricsLive reads point-in-time telemetry straight from the guest agent:
// byte-accurate memory, disk, and network counters plus load average, file
// descriptor usage, process count, uptime, and kernel version.
func (s *RuntimeService) MetricsLive(ctx context.Context, runtimeID string, options ...CallOption) (*RuntimeLiveMetrics, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out RuntimeLiveMetrics
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/metrics/live", nil, &out, options...)
	return &out, err
}

func (s *RuntimeService) Pause(ctx context.Context, runtimeID string, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/pause", nil, nil, options...)
}

func (s *RuntimeService) Resume(ctx context.Context, runtimeID string, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/resume", nil, nil, options...)
}

type ForkRuntimeOptions struct {
	Count           int
	TimeoutSeconds  *int
	PersistSnapshot bool
	Name            string
	EnvVars         map[string]string
	Metadata        map[string]any
	// AutoPause overrides the inherited idle auto-pause posture for the
	// children; nil inherits the parent runtime's setting.
	AutoPause *bool
	// IdlePauseSeconds overrides the inherited idle window for the children
	// (300–43200 server-side); nil inherits the parent's window.
	IdlePauseSeconds *int
}

type ForkError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

type ForkChild struct {
	Runtime *RuntimeInfo
	Error   *ForkError
}

type ForkResponse struct {
	Children          []ForkChild
	SnapshotID        string
	SnapshotPersisted bool
	ParentRuntimeID   string
}

func (r *ForkResponse) Succeeded() int {
	n := 0
	for _, child := range r.Children {
		if child.Error == nil {
			n++
		}
	}
	return n
}
func (r *ForkResponse) Failed() int { return len(r.Children) - r.Succeeded() }

func parseForkResponse(data []byte) (*ForkResponse, error) {
	var raw struct {
		Children          []json.RawMessage `json:"children"`
		SnapshotID        string            `json:"snapshot_id"`
		SnapshotPersisted bool              `json:"snapshot_persisted"`
		ParentRuntimeID   string            `json:"parent_runtime_id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := &ForkResponse{SnapshotID: raw.SnapshotID, SnapshotPersisted: raw.SnapshotPersisted, ParentRuntimeID: raw.ParentRuntimeID}
	for _, item := range raw.Children {
		var shape struct {
			Runtime json.RawMessage `json:"runtime"`
			Error   string          `json:"error"`
			Code    string          `json:"code"`
		}
		if err := json.Unmarshal(item, &shape); err != nil {
			out.Children = append(out.Children, ForkChild{Error: &ForkError{Error: string(item), Code: "unknown"}})
			continue
		}
		if len(shape.Runtime) != 0 && string(shape.Runtime) != "null" {
			var runtime RuntimeInfo
			if err := json.Unmarshal(shape.Runtime, &runtime); err != nil {
				return nil, err
			}
			out.Children = append(out.Children, ForkChild{Runtime: &runtime})
		} else {
			out.Children = append(out.Children, ForkChild{Error: &ForkError{Error: shape.Error, Code: firstNonEmpty(shape.Code, "unknown")}})
		}
	}
	return out, nil
}

func (s *RuntimeService) Fork(ctx context.Context, runtimeID string, options ForkRuntimeOptions, callOptions ...CallOption) (*ForkResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	count := options.Count
	if count == 0 {
		count = 1
	}
	if count < 1 || count > 100 {
		return nil, invalidf("fork count must be between 1 and 100, got %d", count)
	}
	body := map[string]any{"count": count}
	if options.TimeoutSeconds != nil {
		body["timeout_seconds"] = *options.TimeoutSeconds
	}
	if options.PersistSnapshot {
		body["persist_snapshot"] = true
	}
	if options.Name != "" {
		body["name"] = options.Name
	}
	if options.EnvVars != nil {
		body["env_vars"] = options.EnvVars
	}
	if options.Metadata != nil {
		body["metadata"] = options.Metadata
	}
	if options.AutoPause != nil {
		body["auto_pause"] = *options.AutoPause
	}
	if options.IdlePauseSeconds != nil {
		body["idle_pause_seconds"] = *options.IdlePauseSeconds
	}
	callOptions = append([]CallOption{WithRequestTimeout(10 * time.Minute)}, callOptions...)
	data, err := s.client.doBytes(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/fork", jsonBody{body}, callOptions...)
	if err != nil {
		return nil, err
	}
	parsed, err := parseForkResponse(data)
	if err != nil {
		return nil, connectionError(fmt.Errorf("decode fork response: %w", err))
	}
	return parsed, nil
}

func (s *RuntimeService) EnableSSH(ctx context.Context, runtimeID string, regenerateKeys bool, options ...CallOption) (*SSHInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	endpoint := "runtime/" + runtimeID + "/ssh/enable"
	if regenerateKeys {
		endpoint += "?regenerate_keys=true"
	}
	var payload map[string]any
	err := s.client.do(ctx, http.MethodPost, agentsService, endpoint, nil, &payload, options...)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if _, ok := payload["runtime_id"]; !ok {
		payload["runtime_id"] = runtimeID
	}
	if _, ok := payload["enabled"]; !ok {
		payload["enabled"] = true
	}
	data, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		return nil, connectionError(marshalErr)
	}
	var out SSHInfo
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, connectionError(err)
	}
	return &out, nil
}

func (s *RuntimeService) DisableSSH(ctx context.Context, runtimeID string, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/ssh/disable", nil, nil, options...)
}

func (s *RuntimeService) SSHStatus(ctx context.Context, runtimeID string, options ...CallOption) (*SSHStatus, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out SSHStatus
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/ssh/status", nil, &out, options...)
	if out.RuntimeID == "" {
		out.RuntimeID = runtimeID
	}
	return &out, err
}

// ---- commands ----

type RunCommandOptions struct {
	Command        string
	Args           []string
	WorkingDir     string
	Environment    map[string]string
	TimeoutSeconds *int
	User           string
}

func (o RunCommandOptions) body() (map[string]any, error) {
	if o.Command == "" {
		return nil, invalidf("command must not be empty")
	}
	body := map[string]any{"command": o.Command}
	if o.Args != nil {
		body["args"] = o.Args
	}
	if o.WorkingDir != "" {
		body["working_dir"] = o.WorkingDir
	}
	if o.Environment != nil {
		body["environment"] = o.Environment
	}
	if o.TimeoutSeconds != nil {
		if err := validateCommandTimeoutSeconds(*o.TimeoutSeconds); err != nil {
			return nil, err
		}
		body["timeout"] = *o.TimeoutSeconds * 1000
	}
	if o.User != "" {
		body["user"] = o.User
	}
	return body, nil
}

func validateCommandTimeoutSeconds(seconds int) error {
	if seconds < 0 {
		return invalidf("timeout must be a non-negative integer number of seconds")
	}
	maxInt := int64(^uint(0) >> 1)
	if int64(seconds) > maxInt/1000 {
		return invalidf("timeout is too large to represent in milliseconds")
	}
	maxDurationSeconds := int64(math.MaxInt64 / int64(time.Second))
	if int64(seconds)+30 > maxDurationSeconds {
		return invalidf("timeout is too large to represent as a request deadline")
	}
	return nil
}

func commandCallOptions(timeoutSeconds *int, callOptions []CallOption) []CallOption {
	if timeoutSeconds != nil && *timeoutSeconds > 0 {
		return append([]CallOption{WithRequestTimeout(time.Duration(*timeoutSeconds+30) * time.Second)}, callOptions...)
	}
	return callOptions
}

func (s *RuntimeService) RunCommand(ctx context.Context, runtimeID string, options RunCommandOptions, callOptions ...CallOption) (*CommandRunResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body, err := options.body()
	if err != nil {
		return nil, err
	}
	var out CommandRunResponse
	err = s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/commands/run", jsonBody{body}, &out, commandCallOptions(options.TimeoutSeconds, callOptions)...)
	return &out, err
}

type CommandEvent struct {
	Type       string `json:"type"`
	Data       string `json:"data,omitempty"`
	ExitCode   int    `json:"exit_code,omitempty"`
	DurationMS *int64 `json:"duration_ms,omitempty"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	Error      string `json:"error,omitempty"`
	Message    string `json:"message,omitempty"`
}

type CommandStream struct {
	body     io.Closer
	decoder  *SSEDecoder
	finished bool
}

func (s *CommandStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	return s.body.Close()
}

func (s *CommandStream) Recv() (*CommandEvent, error) {
	if s == nil || s.decoder == nil {
		return nil, connectionError(fmt.Errorf("nil command stream"))
	}
	if s.finished {
		return nil, io.EOF
	}
	for {
		raw, err := s.decoder.Next()
		if err != nil {
			if err == io.EOF {
				return nil, connectionError(fmt.Errorf("command stream ended before the command finished"))
			}
			return nil, connectionError(err)
		}
		if strings.TrimSpace(raw.Data) == "" {
			continue
		}
		if raw.Data == "[DONE]" {
			return nil, connectionError(fmt.Errorf("command stream ended before the command finished"))
		}
		var event CommandEvent
		if err := json.Unmarshal([]byte(raw.Data), &event); err != nil {
			continue
		}
		if event.Type == "" {
			continue
		}
		if event.Type == "end" || event.Type == "error" {
			s.finished = true
		}
		return &event, nil
	}
}

func (s *RuntimeService) StreamCommand(ctx context.Context, runtimeID string, options RunCommandOptions, callOptions ...CallOption) (*CommandStream, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body, err := options.body()
	if err != nil {
		return nil, err
	}
	resp, err := s.client.stream(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/commands/run?stream=true", jsonBody{body}, commandCallOptions(options.TimeoutSeconds, callOptions)...)
	if err != nil {
		return nil, err
	}
	return &CommandStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}

type CommandHandlers struct {
	OnStdout func(string)
	OnStderr func(string)
	OnExit   func(int)
}

func (s *RuntimeService) RunCommandStreaming(ctx context.Context, runtimeID string, options RunCommandOptions, handlers CommandHandlers, callOptions ...CallOption) (*CommandRunResponse, error) {
	stream, err := s.StreamCommand(ctx, runtimeID, options, callOptions...)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	started := time.Now()
	var stdout, stderr strings.Builder
	var out CommandRunResponse
	for {
		event, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		switch event.Type {
		case "stdout":
			stdout.WriteString(event.Data)
			if handlers.OnStdout != nil {
				handlers.OnStdout(event.Data)
			}
		case "stderr":
			stderr.WriteString(event.Data)
			if handlers.OnStderr != nil {
				handlers.OnStderr(event.Data)
			}
		case "error":
			stderr.WriteString(event.Message)
			if handlers.OnStderr != nil {
				handlers.OnStderr(event.Message)
			}
			out.ExitCode = 1
			if handlers.OnExit != nil {
				handlers.OnExit(1)
			}
		case "end":
			out.ExitCode = event.ExitCode
			out.TimedOut = event.TimedOut
			out.Error = event.Error
			if event.DurationMS != nil {
				out.DurationMS = *event.DurationMS
			}
			if handlers.OnExit != nil {
				handlers.OnExit(event.ExitCode)
			}
		}
		if stream.finished {
			out.Stdout = stdout.String()
			out.Stderr = stderr.String()
			if out.DurationMS == 0 {
				out.DurationMS = time.Since(started).Milliseconds()
			}
			out.Success = out.ExitCode == 0
			return &out, nil
		}
	}
}

type StartCommandOptions struct {
	RunCommandOptions
}

type CommandHandle struct {
	service    *RuntimeService
	RuntimeID  string
	PID        *int
	result     *CommandRunResponse
	command    string
	args       []string
	workingDir string
	mu         sync.Mutex
	streams    map[*CommandStream]struct{}
}

func (s *RuntimeService) StartCommand(ctx context.Context, runtimeID string, options StartCommandOptions, callOptions ...CallOption) (*CommandHandle, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body, err := options.RunCommandOptions.body()
	if err != nil {
		return nil, err
	}
	body["background"] = true
	data, err := s.client.doBytes(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/commands/run", jsonBody{body}, commandCallOptions(options.TimeoutSeconds, callOptions)...)
	if err != nil {
		return nil, err
	}
	var payload struct {
		PID any `json:"pid"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, connectionError(fmt.Errorf("decode command response: %w", err))
	}
	h := &CommandHandle{service: s, RuntimeID: runtimeID, command: options.Command, args: append([]string(nil), options.Args...), workingDir: options.WorkingDir, streams: make(map[*CommandStream]struct{})}
	pid := positivePID(payload.PID)
	if pid == nil {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(data, &probe); err != nil {
			return nil, connectionError(fmt.Errorf("decode command response: %w", err))
		}
		if _, ok := probe["exit_code"]; !ok {
			return nil, connectionError(fmt.Errorf("background command finished without an exit code"))
		}
		var result CommandRunResponse
		if err := json.Unmarshal(data, &result); err != nil {
			return nil, connectionError(fmt.Errorf("decode finished command: %w", err))
		}
		h.result = &result
	} else {
		h.PID = pid
	}
	return h, nil
}

func positivePID(v any) *int {
	maxInt := int64(^uint(0) >> 1)
	switch x := v.(type) {
	case float64:
		if x > 0 && x < float64(maxInt) && math.Trunc(x) == x {
			n := int(x)
			return &n
		}
	case json.Number:
		if n, err := x.Int64(); err == nil && n > 0 && n <= maxInt {
			m := int(n)
			return &m
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil && n > 0 {
			return &n
		}
	}
	return nil
}

func (h *CommandHandle) Wait(ctx context.Context, handlers CommandHandlers, options ...CallOption) (*CommandRunResponse, error) {
	if h == nil {
		return nil, invalidf("nil command handle")
	}
	if h.result != nil {
		if handlers.OnStdout != nil {
			handlers.OnStdout(h.result.Stdout)
		}
		if handlers.OnStderr != nil {
			handlers.OnStderr(h.result.Stderr)
		}
		if handlers.OnExit != nil {
			handlers.OnExit(h.result.ExitCode)
		}
		return h.result, nil
	}
	if h.PID == nil {
		return nil, connectionError(fmt.Errorf("background command finished without an exit code"))
	}
	resp, err := h.service.client.stream(ctx, http.MethodGet, agentsService, fmt.Sprintf("runtime/%s/commands/%d/stream", h.RuntimeID, *h.PID), nil, options...)
	if err != nil {
		return nil, err
	}
	stream := &CommandStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}
	h.mu.Lock()
	h.streams[stream] = struct{}{}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.streams, stream); h.mu.Unlock(); stream.Close() }()
	started := time.Now()
	var stdout, stderr strings.Builder
	var out CommandRunResponse
	for {
		event, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		switch event.Type {
		case "stdout":
			stdout.WriteString(event.Data)
			if handlers.OnStdout != nil {
				handlers.OnStdout(event.Data)
			}
		case "stderr":
			stderr.WriteString(event.Data)
			if handlers.OnStderr != nil {
				handlers.OnStderr(event.Data)
			}
		case "error":
			// A detached process can outlive this event stream, so stream
			// failure does not describe process failure and must be surfaced
			// as a transport error rather than as command stderr.
			return nil, connectionError(fmt.Errorf("command stream error: %s", event.Message))
		case "end":
			out.ExitCode = event.ExitCode
			out.TimedOut = event.TimedOut
			out.Error = event.Error
			if event.DurationMS != nil {
				out.DurationMS = *event.DurationMS
			}
			if handlers.OnExit != nil {
				handlers.OnExit(event.ExitCode)
			}
		}
		if stream.finished {
			out.Stdout = stdout.String()
			out.Stderr = stderr.String()
			if out.DurationMS == 0 {
				out.DurationMS = time.Since(started).Milliseconds()
			}
			out.Success = out.ExitCode == 0
			return &out, nil
		}
	}
}

func (h *CommandHandle) Disconnect() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for stream := range h.streams {
		_ = stream.Close()
	}
}

func (h *CommandHandle) Refresh(ctx context.Context, options ...CallOption) (*CommandInfo, error) {
	if h.result != nil {
		return finishedCommandInfo(h), nil
	}
	if h.PID == nil {
		return nil, connectionError(fmt.Errorf("background command finished without an exit code"))
	}
	return h.service.Commands.Get(ctx, h.RuntimeID, *h.PID, options...)
}

func (h *CommandHandle) Kill(ctx context.Context, signal string, options ...CallOption) (*CommandInfo, error) {
	if h.result != nil {
		return finishedCommandInfo(h), nil
	}
	if h.PID == nil {
		return nil, connectionError(fmt.Errorf("background command finished without an exit code"))
	}
	return h.service.Commands.Kill(ctx, h.RuntimeID, *h.PID, signal, options...)
}

func finishedCommandInfo(h *CommandHandle) *CommandInfo {
	status := "exited"
	if h.result.TimedOut {
		status = "timed_out"
	}
	return &CommandInfo{PID: nil, Command: h.command, Args: append([]string(nil), h.args...), WorkingDir: firstNonEmpty(h.workingDir, "/workspace"), Background: true, Status: status, ExitCode: &h.result.ExitCode, DurationMS: &h.result.DurationMS, TimedOut: h.result.TimedOut}
}

type RuntimeCommandsService struct{ client *Client }

func (s *RuntimeCommandsService) List(ctx context.Context, runtimeID string, options ...CallOption) ([]CommandInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var response struct {
		Commands []CommandInfo `json:"commands"`
	}
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/commands", nil, &response, options...)
	return response.Commands, err
}
func (s *RuntimeCommandsService) Get(ctx context.Context, runtimeID string, pid int, options ...CallOption) (*CommandInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if pid <= 0 {
		return nil, invalidf("pid must be positive")
	}
	var out CommandInfo
	err := s.client.do(ctx, http.MethodGet, agentsService, fmt.Sprintf("runtime/%s/commands/%d", runtimeID, pid), nil, &out, options...)
	return &out, err
}
func (s *RuntimeCommandsService) Kill(ctx context.Context, runtimeID string, pid int, signal string, options ...CallOption) (*CommandInfo, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if pid <= 0 {
		return nil, invalidf("pid must be positive")
	}
	if signal != "" && signal != "KILL" && signal != "TERM" && signal != "INT" && signal != "HUP" {
		return nil, invalidf("signal must be KILL, TERM, INT, or HUP")
	}
	endpoint := fmt.Sprintf("runtime/%s/commands/%d", runtimeID, pid)
	if signal != "" {
		endpoint += "?signal=" + url.QueryEscape(signal)
	}
	var out CommandInfo
	err := s.client.do(ctx, http.MethodDelete, agentsService, endpoint, nil, &out, options...)
	return &out, err
}
func (s *RuntimeCommandsService) Stream(ctx context.Context, runtimeID string, pid int, options ...CallOption) (*CommandStream, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if pid <= 0 {
		return nil, invalidf("pid must be positive")
	}
	resp, err := s.client.stream(ctx, http.MethodGet, agentsService, fmt.Sprintf("runtime/%s/commands/%d/stream", runtimeID, pid), nil, options...)
	if err != nil {
		return nil, err
	}
	return &CommandStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}

// Wait attaches to a running background command and folds its output into the
// final process result. Stream failures are detached-command transport
// failures, matching the reference SDK semantics.
// Connect attaches to an existing background command and waits for it to finish.
func (s *RuntimeCommandsService) Connect(ctx context.Context, runtimeID string, pid int, handlers CommandHandlers, options ...CallOption) (*CommandRunResponse, error) {
	return s.Wait(ctx, runtimeID, pid, handlers, options...)
}

func (s *RuntimeCommandsService) Wait(ctx context.Context, runtimeID string, pid int, handlers CommandHandlers, options ...CallOption) (*CommandRunResponse, error) {
	stream, err := s.Stream(ctx, runtimeID, pid, options...)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	started := time.Now()
	var stdout, stderr strings.Builder
	var out CommandRunResponse
	for {
		event, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		switch event.Type {
		case "stdout":
			stdout.WriteString(event.Data)
			if handlers.OnStdout != nil {
				handlers.OnStdout(event.Data)
			}
		case "stderr":
			stderr.WriteString(event.Data)
			if handlers.OnStderr != nil {
				handlers.OnStderr(event.Data)
			}
		case "error":
			return nil, connectionError(fmt.Errorf("command stream error: %s", event.Message))
		case "end":
			out.ExitCode = event.ExitCode
			out.TimedOut = event.TimedOut
			out.Error = event.Error
			if event.DurationMS != nil {
				out.DurationMS = *event.DurationMS
			}
			if handlers.OnExit != nil {
				handlers.OnExit(event.ExitCode)
			}
		}
		if stream.finished {
			out.Stdout = stdout.String()
			out.Stderr = stderr.String()
			if out.DurationMS == 0 {
				out.DurationMS = time.Since(started).Milliseconds()
			}
			out.Success = out.ExitCode == 0
			return &out, nil
		}
	}
}

// ---- code execution ----

type RunCodeOptions struct {
	Code           string
	Language       string
	ContextID      string
	Environment    map[string]string
	TimeoutSeconds *int
}

func (o RunCodeOptions) body() (map[string]any, error) {
	if o.Code == "" {
		return nil, invalidf("code must not be empty")
	}
	body := map[string]any{"code": o.Code}
	if o.Language != "" {
		body["language"] = o.Language
	} else {
		body["language"] = "python"
	}
	if o.ContextID != "" {
		body["context_id"] = o.ContextID
	}
	if o.Environment != nil {
		body["environment"] = o.Environment
	}
	if o.TimeoutSeconds != nil {
		if *o.TimeoutSeconds < 1 {
			return nil, invalidf("timeout must be a positive integer number of seconds")
		}
		body["timeout"] = *o.TimeoutSeconds
	}
	return body, nil
}

func (s *RuntimeService) RunCode(ctx context.Context, runtimeID string, options RunCodeOptions, callOptions ...CallOption) (*CodeRunResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body, err := options.body()
	if err != nil {
		return nil, err
	}
	var out CodeRunResponse
	err = s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/code/run", jsonBody{body}, &out, commandCallOptions(options.TimeoutSeconds, callOptions)...)
	return &out, err
}

type CodeEvent struct {
	Type    string           `json:"type"`
	Text    string           `json:"text,omitempty"`
	Result  *ExecutionResult `json:"result,omitempty"`
	Error   *ExecutionError  `json:"error,omitempty"`
	Message string           `json:"message,omitempty"`
}

type CodeStream struct {
	body     io.Closer
	decoder  *SSEDecoder
	finished bool
}

func (s *CodeStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	return s.body.Close()
}
func (s *CodeStream) Recv() (*CodeEvent, error) {
	if s == nil || s.decoder == nil {
		return nil, connectionError(fmt.Errorf("nil code stream"))
	}
	if s.finished {
		return nil, io.EOF
	}
	for {
		raw, err := s.decoder.Next()
		if err != nil {
			if err == io.EOF {
				return nil, connectionError(fmt.Errorf("code stream ended before the run finished"))
			}
			return nil, connectionError(err)
		}
		if strings.TrimSpace(raw.Data) == "" {
			continue
		}
		if raw.Data == "[DONE]" {
			return nil, connectionError(fmt.Errorf("code stream ended before the execution finished"))
		}
		var event CodeEvent
		if err := json.Unmarshal([]byte(raw.Data), &event); err != nil {
			continue
		}
		if event.Type == "" {
			continue
		}
		if event.Type == "end" {
			s.finished = true
		}
		return &event, nil
	}
}
func (s *RuntimeService) StreamCode(ctx context.Context, runtimeID string, options RunCodeOptions, callOptions ...CallOption) (*CodeStream, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body, err := options.body()
	if err != nil {
		return nil, err
	}
	resp, err := s.client.stream(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/code/run?stream=true", jsonBody{body}, commandCallOptions(options.TimeoutSeconds, callOptions)...)
	if err != nil {
		return nil, err
	}
	return &CodeStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}

type CodeHandlers struct {
	OnStdout func(string)
	OnStderr func(string)
	OnResult func(*ExecutionResult)
	OnError  func(*ExecutionError)
}

func (s *RuntimeService) RunCodeStreaming(ctx context.Context, runtimeID string, options RunCodeOptions, handlers CodeHandlers, callOptions ...CallOption) (*CodeRunResponse, error) {
	stream, err := s.StreamCode(ctx, runtimeID, options, callOptions...)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	out := &CodeRunResponse{Logs: ExecutionLogs{Stdout: []string{}, Stderr: []string{}}, Results: []ExecutionResult{}}
	for {
		event, err := stream.Recv()
		if err != nil {
			if err == io.EOF && stream.finished {
				break
			}
			return nil, err
		}
		switch event.Type {
		case "stdout":
			out.Logs.Stdout = append(out.Logs.Stdout, event.Text)
			if handlers.OnStdout != nil {
				handlers.OnStdout(event.Text)
			}
		case "stderr":
			out.Logs.Stderr = append(out.Logs.Stderr, event.Text)
			if handlers.OnStderr != nil {
				handlers.OnStderr(event.Text)
			}
		case "result":
			if event.Result != nil {
				out.Results = append(out.Results, *event.Result)
				if handlers.OnResult != nil {
					handlers.OnResult(event.Result)
				}
			}
		case "error":
			if event.Error != nil {
				out.Error = event.Error
				if handlers.OnError != nil {
					handlers.OnError(event.Error)
				}
			} else {
				out.Error = &ExecutionError{Value: event.Message}
				if handlers.OnError != nil {
					handlers.OnError(out.Error)
				}
			}
		}
		if stream.finished {
			return out, nil
		}
	}
	return out, nil
}
func (s *RuntimeService) CreateCodeContext(ctx context.Context, runtimeID, language, cwd string, options ...CallOption) (*CodeContext, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body := map[string]any{}
	if language != "" {
		body["language"] = language
	} else {
		body["language"] = "python"
	}
	if cwd != "" {
		body["cwd"] = cwd
	}
	var out CodeContext
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/code/contexts", jsonBody{body}, &out, options...)
	if out.Language == "" {
		out.Language = "python"
	}
	if out.CWD == "" {
		out.CWD = firstNonEmpty(cwd, "/workspace")
	}
	return &out, err
}
func (s *RuntimeService) GetCodeContext(ctx context.Context, runtimeID, contextID string, options ...CallOption) (*CodeContext, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(contextID, "context_id"); err != nil {
		return nil, err
	}
	var out CodeContext
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/code/contexts/"+url.PathEscape(contextID), nil, &out, options...)
	return &out, err
}
func (s *RuntimeService) DeleteCodeContext(ctx context.Context, runtimeID, contextID string, options ...CallOption) (*CodeContextDeleteResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(contextID, "context_id"); err != nil {
		return nil, err
	}
	var out CodeContextDeleteResponse
	err := s.client.do(ctx, http.MethodDelete, agentsService, "runtime/"+runtimeID+"/code/contexts/"+url.PathEscape(contextID), nil, &out, options...)
	return &out, err
}
