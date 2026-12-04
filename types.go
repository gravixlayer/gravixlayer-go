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
	// OS is the guest operating system family the runtime's template boots
	// (for example "linux").
	OS string `json:"os,omitempty"`
	// Arch is the guest CPU architecture (for example "x86_64" or "aarch64").
	Arch string `json:"arch,omitempty"`
	// ErrorMessage carries the failure detail when the runtime reaches a
	// terminal error state, such as a failed boot or a failed restore.
	ErrorMessage string `json:"error_message,omitempty"`
	// WalletPaused reports whether the runtime was paused by wallet
	// enforcement rather than by an explicit lifecycle call.
	WalletPaused bool `json:"wallet_paused,omitempty"`
	// AutoPause reports whether the idle auto-pause sweep may convict this
	// runtime.
	AutoPause bool `json:"auto_pause,omitempty"`
	// IdlePauseSeconds is the continuous verified-quiet idle window after
	// which the sweep pauses the runtime.
	IdlePauseSeconds int `json:"idle_pause_seconds,omitempty"`
	// IdlePaused reports whether the runtime was paused by the idle sweep
	// rather than by an explicit lifecycle call.
	IdlePaused bool `json:"idle_paused,omitempty"`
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

// RuntimeIdleResponse is the result of updating a runtime's idle auto-pause
// configuration.
type RuntimeIdleResponse struct {
	Message          string `json:"message"`
	AutoPause        bool   `json:"auto_pause,omitempty"`
	IdlePauseSeconds int    `json:"idle_pause_seconds,omitempty"`
}

// RuntimeMetrics carries point-in-time resource measurements. All numeric
// fields are float64 because the platform reports fractional values (for
// example memory in fractional mebibytes); integer-typed fields would fail
// to decode them.
type RuntimeMetrics struct {
	Timestamp     string  `json:"timestamp"`
	CPUUsage      float64 `json:"cpu_usage"`
	MemoryUsage   float64 `json:"memory_usage"`
	MemoryTotal   float64 `json:"memory_total"`
	DiskRead      float64 `json:"disk_read"`
	DiskWrite     float64 `json:"disk_write"`
	NetworkRx     float64 `json:"network_rx"`
	NetworkTx     float64 `json:"network_tx"`
	LoadAvg1m     float64 `json:"load_avg_1m,omitempty"`
	LoadAvg5m     float64 `json:"load_avg_5m,omitempty"`
	LoadAvg15m    float64 `json:"load_avg_15m,omitempty"`
	UptimeSeconds float64 `json:"uptime_seconds,omitempty"`
	ProcessCount  float64 `json:"process_count,omitempty"`
	IOWaitPercent float64 `json:"iowait_percent,omitempty"`
}

// RuntimeLiveMetrics is the point-in-time guest telemetry returned by
// `GET /v1/agents/runtime/{id}/metrics/live`. Unlike the historical metrics
// sample it is read straight from the guest agent and reports byte-accurate
// counters plus host-level detail (file descriptors, load average, kernel).
type RuntimeLiveMetrics struct {
	CPUUsagePercent     float64 `json:"cpu_usage_percent"`
	MemoryTotalBytes    int64   `json:"memory_total_bytes"`
	MemoryUsedBytes     int64   `json:"memory_used_bytes"`
	MemoryBuffersBytes  int64   `json:"memory_buffers_bytes"`
	MemoryCachedBytes   int64   `json:"memory_cached_bytes"`
	DiskTotalBytes      int64   `json:"disk_total_bytes"`
	DiskUsedBytes       int64   `json:"disk_used_bytes"`
	DiskReadsCompleted  int64   `json:"disk_reads_completed"`
	DiskWritesCompleted int64   `json:"disk_writes_completed"`
	DiskReadBytes       int64   `json:"disk_read_bytes"`
	DiskWriteBytes      int64   `json:"disk_write_bytes"`
	NetworkRxBytes      int64   `json:"network_rx_bytes"`
	NetworkTxBytes      int64   `json:"network_tx_bytes"`
	NetworkRxPackets    int64   `json:"network_rx_packets"`
	NetworkTxPackets    int64   `json:"network_tx_packets"`
	ProcessCount        int64   `json:"process_count"`
	OpenFDs             int64   `json:"open_fds"`
	MaxFDs              int64   `json:"max_fds"`
	UptimeSeconds       float64 `json:"uptime_seconds"`
	LoadAvg1m           float64 `json:"load_avg_1m"`
	LoadAvg5m           float64 `json:"load_avg_5m"`
	LoadAvg15m          float64 `json:"load_avg_15m"`
	IOWaitPercent       float64 `json:"iowait_percent"`
	KernelVersion       string  `json:"kernel_version,omitempty"`
	NetworkEgressDrops  int64   `json:"network_egress_drops"`
}

// Quota describes the account's resource limits and current usage as returned
// by `GET /v1/agents/quota`.
type Quota struct {
	AccountID              string `json:"account_id"`
	TierID                 string `json:"tier_id"`
	TierName               string `json:"tier_name"`
	TierDisplayName        string `json:"tier_display_name"`
	IsCustomOverride       bool   `json:"is_custom_override"`
	VCPULimit              int64  `json:"vcpu_limit"`
	VCPUUsed               int64  `json:"vcpu_used"`
	RAMGBLimit             int64  `json:"ram_gb_limit"`
	RAMMBUsed              int64  `json:"ram_mb_used"`
	DiskGBLimit            int64  `json:"disk_gb_limit"`
	DiskMBUsed             int64  `json:"disk_mb_used"`
	DiskMBRuntimes         int64  `json:"disk_mb_runtimes"`
	DiskMBSnapshots        int64  `json:"disk_mb_snapshots"`
	DiskMBTemplates        int64  `json:"disk_mb_templates"`
	APIRequestsPerMin      int64  `json:"api_requests_per_min"`
	RuntimeCreationPerMin  int64  `json:"runtime_creation_per_min"`
	RuntimeLifecyclePerMin int64  `json:"runtime_lifecycle_per_min"`
	CreatedAt              string `json:"created_at,omitempty"`
	UpdatedAt              string `json:"updated_at,omitempty"`
}

// BillingSummary is the account's usage and cost rollup for one billing
// period, returned by GET /v1/agents/billing/summary.
type BillingSummary struct {
	AccountID           string             `json:"account_id"`
	Month               string             `json:"month,omitempty"`
	PeriodStart         string             `json:"period_start"`
	PeriodEnd           string             `json:"period_end"`
	TotalCPUHours       float64            `json:"total_cpu_hours"`
	TotalRAMGBHours     float64            `json:"total_ram_gb_hours"`
	TotalStorageGBHours float64            `json:"total_storage_gb_hours"`
	CPUCost             float64            `json:"cpu_cost"`
	RAMCost             float64            `json:"ram_cost"`
	StorageCost         float64            `json:"storage_cost"`
	TotalCost           float64            `json:"total_cost"`
	TotalRuntimes       int64              `json:"total_runtimes"`
	ActiveRuntimes      int64              `json:"active_runtimes"`
	CloudBreakdown      map[string]float64 `json:"cloud_breakdown,omitempty"`
	RegionBreakdown     map[string]float64 `json:"region_breakdown,omitempty"`
	TemplateBreakdown   map[string]float64 `json:"template_breakdown,omitempty"`
}

// BillingRecord is one runtime's metered session within the billing history.
type BillingRecord struct {
	BillingID         string  `json:"billing_id"`
	RuntimeID         string  `json:"runtime_id"`
	AccountID         string  `json:"account_id"`
	SessionStart      string  `json:"session_start,omitempty"`
	SessionEnd        string  `json:"session_end,omitempty"`
	DurationSeconds   int64   `json:"duration_seconds"`
	VCPUCount         int64   `json:"vcpu_count"`
	MemoryMB          int64   `json:"memory_mb"`
	StorageGB         float64 `json:"storage_gb"`
	AvgCPUPercent     float64 `json:"avg_cpu_percent"`
	AvgMemoryPercent  float64 `json:"avg_memory_percent"`
	TotalCPUSeconds   float64 `json:"total_cpu_seconds"`
	TotalRAMGBSeconds float64 `json:"total_ram_gb_seconds"`
	StorageGBMonths   float64 `json:"storage_gb_months"`
	CPUCost           float64 `json:"cpu_cost"`
	RAMCost           float64 `json:"ram_cost"`
	StorageCost       float64 `json:"storage_cost"`
	TotalCost         float64 `json:"total_cost"`
	BillingStatus     string  `json:"billing_status"`
	ErrorMessage      string  `json:"error_message,omitempty"`
	CreatedAt         string  `json:"created_at,omitempty"`
	UpdatedAt         string  `json:"updated_at,omitempty"`
}

// BillingHistory is one page of metered runtime sessions.
type BillingHistory struct {
	Records  []BillingRecord `json:"records"`
	Page     int64           `json:"page"`
	PageSize int64           `json:"page_size"`
	Total    int64           `json:"total"`
	Pages    int64           `json:"pages"`
}

// UsageChartPoint is one time-bucketed measurement in a usage chart. The
// breakdown object is present for the `runtimes` and `costs` kinds and
// carries the composition of the bucket's value.
type UsageChartPoint struct {
	Timestamp string             `json:"timestamp"`
	Value     float64            `json:"value"`
	Breakdown map[string]float64 `json:"breakdown,omitempty"`
}

// UsageChartSummary rolls the chart window up into totals. Which fields are
// populated depends on the chart kind: runtime counts for `runtimes`, hours
// for `cpu-hours`/`ram-hours`/`storage`, and costs for `costs`.
type UsageChartSummary struct {
	TotalRuntimes       int64   `json:"total_runtimes,omitempty"`
	TotalStarted        int64   `json:"total_started,omitempty"`
	TotalTerminated     int64   `json:"total_terminated,omitempty"`
	TotalTimedOut       int64   `json:"total_timed_out,omitempty"`
	PeakActive          int64   `json:"peak_active,omitempty"`
	TotalCPUHours       float64 `json:"total_cpu_hours,omitempty"`
	TotalRAMGBHours     float64 `json:"total_ram_gb_hours,omitempty"`
	TotalStorageGBHours float64 `json:"total_storage_gb_hours,omitempty"`
	PeakStorageGB       float64 `json:"peak_storage_gb,omitempty"`
	TotalCPUCost        float64 `json:"total_cpu_cost,omitempty"`
	TotalRAMCost        float64 `json:"total_ram_cost,omitempty"`
	TotalStorageCost    float64 `json:"total_storage_cost,omitempty"`
	TotalCost           float64 `json:"total_cost,omitempty"`
}

// UsageChart is a time-bucketed usage series, returned by
// GET /v1/agents/usage/charts/{kind}.
type UsageChart struct {
	PeriodStart string            `json:"period_start"`
	PeriodEnd   string            `json:"period_end"`
	Granularity string            `json:"granularity"`
	DataPoints  []UsageChartPoint `json:"data_points"`
	Summary     UsageChartSummary `json:"summary"`
}

// BillingSummaryOptions filters the billing summary read.
type BillingSummaryOptions struct {
	// Month selects the billing period in YYYY-MM form. Empty means the
	// current period.
	Month string
	// ProjectID scopes the rollup to one project.
	ProjectID string
}

// BillingHistoryOptions filters and pages the billing history read.
type BillingHistoryOptions struct {
	Page      int64
	PageSize  int64
	StartTime string
	EndTime   string
	RuntimeID string
	Status    string
	ProjectID string
}

// UsageChartOptions filters the usage chart read.
type UsageChartOptions struct {
	// Granularity is one of 15m, 30m, hourly, daily, weekly, monthly,
	// quarterly. Empty means daily.
	Granularity string
	StartTime   string
	EndTime     string
	ProjectID   string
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
