package gravixlayer

import "encoding/json"

// Ptr returns a pointer to v and is convenient for optional request fields.
func Ptr[T any](v T) *T { return &v }

// RuntimeInfo describes one runtime.
type RuntimeInfo struct {
	RuntimeID  string         `json:"runtime_id"`
	Status     string         `json:"status"`
	Template   string         `json:"template,omitempty"`
	TemplateID string         `json:"template_id,omitempty"`
	Cloud      string         `json:"cloud,omitempty"`
	Region     string         `json:"region,omitempty"`
	StartedAt  string         `json:"started_at,omitempty"`
	TimeoutAt  string         `json:"timeout_at,omitempty"`
	EndedAt    string         `json:"ended_at,omitempty"`
	CPUCount   int            `json:"cpu_count,omitempty"`
	MemoryMB   int            `json:"memory_mb,omitempty"`
	DiskSizeMB int            `json:"disk_size_mb,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	IPAddress  string         `json:"ip_address,omitempty"`
	SSHEnabled bool           `json:"ssh_enabled,omitempty"`
}

// UnmarshalJSON accepts both the current public field names and legacy API
// field aliases while exposing one stable Go representation.
func (r *RuntimeInfo) UnmarshalJSON(data []byte) error {
	type wire RuntimeInfo
	var x wire
	if err := json.Unmarshal(data, &x); err != nil {
		return err
	}
	var legacy struct {
		ID              string         `json:"id"`
		Provider        string         `json:"provider"`
		ComputeProvider string         `json:"compute_provider"`
		ComputeRegion   string         `json:"compute_region"`
		Tags            map[string]any `json:"tags"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	if x.RuntimeID == "" {
		x.RuntimeID = legacy.ID
	}
	if x.Cloud == "" {
		x.Cloud = firstNonEmpty(legacy.ComputeProvider, legacy.Provider)
	}
	if x.Region == "" {
		x.Region = legacy.ComputeRegion
	}
	if x.Metadata == nil {
		x.Metadata = legacy.Tags
	}
	*r = RuntimeInfo(x)
	return nil
}

type RuntimeList struct {
	Runtimes []RuntimeInfo `json:"runtimes"`
	Total    int           `json:"total"`
}

type RuntimeKillResponse struct {
	Message   string `json:"message"`
	RuntimeID string `json:"runtime_id,omitempty"`
}

type RuntimeTimeoutResponse struct {
	Message   string `json:"message"`
	Timeout   int    `json:"timeout,omitempty"`
	TimeoutAt string `json:"timeout_at,omitempty"`
}

// RuntimeMetrics carries point-in-time resource measurements. All numeric
// fields are float64 because the platform reports fractional values (for
// example memory in fractional mebibytes); integer-typed fields would fail
// to decode them.
type RuntimeMetrics struct {
	Timestamp   string  `json:"timestamp"`
	CPUUsage    float64 `json:"cpu_usage"`
	MemoryUsage float64 `json:"memory_usage"`
	MemoryTotal float64 `json:"memory_total"`
	DiskRead    float64 `json:"disk_read"`
	DiskWrite   float64 `json:"disk_write"`
	NetworkRx   float64 `json:"network_rx"`
	NetworkTx   float64 `json:"network_tx"`
}

type SSHInfo struct {
	RuntimeID  string `json:"runtime_id"`
	Enabled    bool   `json:"enabled"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	ConnectCmd string `json:"connect_cmd"`
	PrivateKey string `json:"private_key,omitempty"`
	PublicKey  string `json:"public_key,omitempty"`
	SSHConfig  string `json:"ssh_config,omitempty"`
	Message    string `json:"message,omitempty"`
}

type SSHStatus struct {
	RuntimeID     string `json:"runtime_id"`
	Enabled       bool   `json:"enabled"`
	Port          int    `json:"port"`
	Username      string `json:"username"`
	DaemonRunning bool   `json:"daemon_running"`
}

type CommandRunResponse struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMS int64  `json:"duration_ms"`
	Success    bool   `json:"success"`
	TimedOut   bool   `json:"timed_out"`
	Error      string `json:"error,omitempty"`
}

// UnmarshalJSON implements the SDK compatibility rule that a missing success
// field means exit_code == 0.
func (r *CommandRunResponse) UnmarshalJSON(data []byte) error {
	type wire CommandRunResponse
	var x wire
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &x); err != nil {
		return err
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if _, ok := raw["success"]; !ok {
		x.Success = x.ExitCode == 0
	}
	*r = CommandRunResponse(x)
	return nil
}

type CommandInfo struct {
	PID        *int     `json:"pid"`
	Command    string   `json:"command"`
	Args       []string `json:"args"`
	WorkingDir string   `json:"working_dir"`
	Background bool     `json:"background"`
	Status     string   `json:"status"`
	ExitCode   *int     `json:"exit_code"`
	StartedAt  *string  `json:"started_at"`
	EndedAt    *string  `json:"ended_at"`
	DurationMS *int64   `json:"duration_ms"`
	TimedOut   bool     `json:"timed_out"`
}

type ExecutionResult struct {
	Text     string         `json:"text"`
	HTML     string         `json:"html"`
	JSON     any            `json:"json,omitempty"`
	PNG      string         `json:"png"`
	JPEG     string         `json:"jpeg"`
	SVG      string         `json:"svg"`
	Markdown string         `json:"markdown"`
	Chart    map[string]any `json:"chart,omitempty"`
}

type ExecutionError struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Traceback string `json:"traceback"`
}

// UnmarshalJSON accepts both the structured object form and the legacy bare
// string form used by older execution agents.
func (e *ExecutionError) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		e.Name, e.Value, e.Traceback = "", text, ""
		return nil
	}
	type wire ExecutionError
	var value wire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*e = ExecutionError(value)
	return nil
}

type ExecutionLogs struct {
	Stdout []string `json:"stdout"`
	Stderr []string `json:"stderr"`
}

type CodeRunResponse struct {
	Results []ExecutionResult `json:"results"`
	Logs    ExecutionLogs     `json:"logs"`
	Error   *ExecutionError   `json:"error,omitempty"`
}

type CodeContext struct {
	ContextID string `json:"context_id"`
	Language  string `json:"language"`
	CWD       string `json:"cwd"`
}

// UnmarshalJSON accepts the API's id field as context_id.
func (c *CodeContext) UnmarshalJSON(data []byte) error {
	type wire CodeContext
	var x wire
	if err := json.Unmarshal(data, &x); err != nil {
		return err
	}
	var legacy struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	if x.ContextID == "" {
		x.ContextID = legacy.ID
	}
	*c = CodeContext(x)
	return nil
}

type CodeContextDeleteResponse struct {
	Message string `json:"message"`
	Success bool   `json:"success"`
}

type SuccessResponse struct {
	Success bool `json:"success"`
}

type MessageResponse struct {
	Message string `json:"message"`
	Success bool   `json:"success,omitempty"`
}
