package gravixlayer

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Parity-surface tests: async create, mcp attach, extended runtime record
// fields, live metrics, quota, build retry, provider by-type, API-key listing.

func TestCreateRuntimeWaitAndMCPWireShape(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/v1/agents/runtime") {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		body := decodeBody(t, r)
		if body["wait"] != false {
			t.Fatalf("wait field missing or wrong: %v", body["wait"])
		}
		mcp, ok := body["mcp"].(map[string]any)
		if !ok {
			t.Fatalf("mcp field missing or wrong type: %v", body["mcp"])
		}
		servers, ok := mcp["servers"].([]any)
		if !ok || len(servers) != 1 {
			t.Fatalf("mcp.servers wrong: %v", mcp["servers"])
		}
		writeJSON(t, w, 202, map[string]any{"id": testRuntimeID, "status": "creating"})
	})
	defer closeServer()

	wait := false
	info, err := client.Runtime.Create(context.Background(), CreateRuntimeOptions{
		Cloud:  "aws",
		Region: "us-east-1",
		Wait:   &wait,
		MCP: map[string]any{
			"servers": []any{map[string]any{"server": "my-server", "allow": []string{"*"}}},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if info.RuntimeID != testRuntimeID {
		t.Fatalf("async create id not parsed from legacy field: %q", info.RuntimeID)
	}
	if info.Status != "creating" {
		t.Fatalf("async create status: %q", info.Status)
	}
}

func TestCreateRuntimeOmitsWaitAndMCPWhenUnset(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := decodeBody(t, r)
		if _, present := body["wait"]; present {
			t.Fatal("wait must be absent when not set")
		}
		if _, present := body["mcp"]; present {
			t.Fatal("mcp must be absent when not set")
		}
		writeJSON(t, w, 201, map[string]any{"runtime_id": testRuntimeID, "status": "running"})
	})
	defer closeServer()

	if _, err := client.Runtime.Create(context.Background(), CreateRuntimeOptions{Cloud: "aws", Region: "us-east-1"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
}

func TestRuntimeInfoExtendedFields(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"runtime_id":    testRuntimeID,
			"status":        "error",
			"os":            "linux",
			"arch":          "x86_64",
			"error_message": "guest kernel panic during boot",
		})
	})
	defer closeServer()

	info, err := client.Runtime.Get(context.Background(), testRuntimeID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if info.OS != "linux" || info.Arch != "x86_64" {
		t.Fatalf("os/arch not parsed: %q %q", info.OS, info.Arch)
	}
	if info.ErrorMessage != "guest kernel panic during boot" {
		t.Fatalf("error_message not parsed: %q", info.ErrorMessage)
	}
}

func TestMetricsLiveDecoding(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/metrics/live") {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		writeJSON(t, w, 200, map[string]any{
			"cpu_usage_percent":     12.5,
			"memory_total_bytes":    1073741824,
			"memory_used_bytes":     134217728,
			"memory_buffers_bytes":  1024,
			"memory_cached_bytes":   2048,
			"disk_total_bytes":      4294967296,
			"disk_used_bytes":       268435456,
			"disk_reads_completed":  42,
			"disk_writes_completed": 43,
			"disk_read_bytes":       4096,
			"disk_write_bytes":      8192,
			"network_rx_bytes":      1000,
			"network_tx_bytes":      2000,
			"network_rx_packets":    10,
			"network_tx_packets":    20,
			"process_count":         8,
			"open_fds":              16,
			"max_fds":               1024,
			"uptime_seconds":        3600.5,
			"load_avg_1m":           0.25,
			"load_avg_5m":           0.5,
			"load_avg_15m":          0.75,
			"iowait_percent":        1.5,
			"kernel_version":        "6.1.0",
		})
	})
	defer closeServer()

	m, err := client.Runtime.MetricsLive(context.Background(), testRuntimeID)
	if err != nil {
		t.Fatalf("MetricsLive: %v", err)
	}
	if m.CPUUsagePercent != 12.5 || m.MemoryTotalBytes != 1073741824 || m.MemoryUsedBytes != 134217728 {
		t.Fatalf("cpu/memory wrong: %+v", m)
	}
	if m.DiskReadsCompleted != 42 || m.DiskWritesCompleted != 43 || m.DiskReadBytes != 4096 {
		t.Fatalf("disk counters wrong: %+v", m)
	}
	if m.NetworkRxPackets != 10 || m.NetworkTxPackets != 20 {
		t.Fatalf("network packets wrong: %+v", m)
	}
	if m.OpenFDs != 16 || m.MaxFDs != 1024 || m.ProcessCount != 8 {
		t.Fatalf("fd/process wrong: %+v", m)
	}
	if m.UptimeSeconds != 3600.5 || m.LoadAvg1m != 0.25 || m.LoadAvg15m != 0.75 || m.IOWaitPercent != 1.5 {
		t.Fatalf("load/uptime wrong: %+v", m)
	}
	if m.KernelVersion != "6.1.0" {
		t.Fatalf("kernel version wrong: %q", m.KernelVersion)
	}
}

func TestMetricsExtendedFields(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"timestamp":      "2026-01-01T00:00:00Z",
			"cpu_usage":      5.5,
			"memory_usage":   100,
			"memory_total":   200,
			"disk_read":      1,
			"disk_write":     2,
			"network_rx":     3,
			"network_tx":     4,
			"load_avg_1m":    0.1,
			"load_avg_5m":    0.2,
			"load_avg_15m":   0.3,
			"uptime_seconds": 60,
			"process_count":  12,
			"iowait_percent": 0.5,
		})
	})
	defer closeServer()

	m, err := client.Runtime.Metrics(context.Background(), testRuntimeID)
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	if m.LoadAvg1m != 0.1 || m.LoadAvg5m != 0.2 || m.LoadAvg15m != 0.3 {
		t.Fatalf("load averages not parsed: %+v", m)
	}
	if m.UptimeSeconds != 60 || m.ProcessCount != 12 || m.IOWaitPercent != 0.5 {
		t.Fatalf("uptime/process/iowait not parsed: %+v", m)
	}
}

func TestQuotaDecoding(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/v1/agents/quota") {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		writeJSON(t, w, 200, map[string]any{
			"account_id":                "acct-1",
			"tier_id":                   "tier-0",
			"tier_name":                 "tier-0",
			"tier_display_name":         "Tier 0",
			"is_custom_override":        true,
			"vcpu_limit":                50000,
			"vcpu_used":                 10,
			"ram_gb_limit":              50000,
			"ram_mb_used":               2048,
			"disk_gb_limit":             500000,
			"disk_mb_used":              196608,
			"disk_mb_runtimes":          1024,
			"disk_mb_snapshots":         2048,
			"disk_mb_templates":         193536,
			"api_requests_per_min":      10000,
			"runtime_creation_per_min":  10000,
			"runtime_lifecycle_per_min": 10000,
			"created_at":                "2026-01-01T00:00:00Z",
			"updated_at":                "2026-01-02T00:00:00Z",
		})
	})
	defer closeServer()

	q, err := client.Agents.GetQuota(context.Background())
	if err != nil {
		t.Fatalf("GetQuota: %v", err)
	}
	if q.VCPULimit != 50000 || q.VCPUUsed != 10 || q.RAMMBUsed != 2048 {
		t.Fatalf("vcpu/ram wrong: %+v", q)
	}
	if q.DiskMBTemplates != 193536 || q.DiskMBRuntimes != 1024 || q.DiskMBSnapshots != 2048 {
		t.Fatalf("disk split wrong: %+v", q)
	}
	if !q.IsCustomOverride || q.TierDisplayName != "Tier 0" {
		t.Fatalf("tier fields wrong: %+v", q)
	}
	if q.APIRequestsPerMin != 10000 || q.RuntimeCreationPerMin != 10000 || q.RuntimeLifecyclePerMin != 10000 {
		t.Fatalf("rate limits wrong: %+v", q)
	}
}

func TestRetryBuildWireShape(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/template/builds/build-1/retry") {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		writeJSON(t, w, 202, map[string]any{
			"build_id":    "build-2",
			"template_id": "tmpl-1",
			"status":      "started",
			"message":     "Template build started.",
		})
	})
	defer closeServer()

	out, err := client.Templates.RetryBuild(context.Background(), "build-1")
	if err != nil {
		t.Fatalf("RetryBuild: %v", err)
	}
	if out.BuildID != "build-2" {
		t.Fatalf("retry must return the NEW build id: %q", out.BuildID)
	}
	if out.Status != "started" {
		t.Fatalf("status: %q", out.Status)
	}
}

func TestListProvidersByType(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/v1/identity/providers/by-type/api_key") {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("limit") != "50" {
			t.Fatalf("limit query missing: %s", r.URL.RawQuery)
		}
		writeJSON(t, w, 200, map[string]any{
			"providers": []map[string]any{{"id": "p1", "name": "keys", "provider_type": "api_key", "is_active": true}},
			"total":     1,
			"limit":     50,
			"offset":    0,
		})
	})
	defer closeServer()

	out, err := client.Identity.Providers.ListByType(context.Background(), "api_key", 50, 0)
	if err != nil {
		t.Fatalf("ListByType: %v", err)
	}
	if len(out.Providers) != 1 || out.Providers[0].ID != "p1" {
		t.Fatalf("providers wrong: %+v", out)
	}
}

func TestListProvidersByTypeValidatesType(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not be hit with an empty type")
	})
	defer closeServer()
	if _, err := client.Identity.Providers.ListByType(context.Background(), "", 0, 0); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("expected invalid argument, got %v", err)
	}
}

func TestListAPIKeysWireShape(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/v1/identity/api-keys") {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("provider_id") != "prov-1" || q.Get("include_revoked") != "true" || q.Get("limit") != "25" {
			t.Fatalf("query wrong: %s", r.URL.RawQuery)
		}
		writeJSON(t, w, 200, map[string]any{
			"api_keys": []map[string]any{{
				"id":           "k1",
				"provider_id":  "prov-1",
				"account_id":   "acct-1",
				"accessor":     "acc",
				"display_hint": "gl_sk_...xyz",
				"name":         "ci-key",
				"is_active":    true,
				"use_count":    7,
				"created_at":   "2026-01-01T00:00:00Z",
			}},
			"total":  1,
			"limit":  25,
			"offset": 0,
		})
	})
	defer closeServer()

	out, err := client.Identity.Providers.ListAPIKeys(context.Background(), ListAPIKeysOptions{
		ProviderID:     "prov-1",
		IncludeRevoked: true,
		Limit:          25,
	})
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(out.APIKeys) != 1 {
		t.Fatalf("api_keys wrong: %+v", out)
	}
	k := out.APIKeys[0]
	if k.ID != "k1" || k.DisplayHint != "gl_sk_...xyz" || k.UseCount != 7 || !k.IsActive {
		t.Fatalf("key fields wrong: %+v", k)
	}
	if out.Total != 1 || out.Limit != 25 {
		t.Fatalf("pagination wrong: %+v", out)
	}
}

func TestListAPIKeysRequiresScope(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not be hit without a scope")
	})
	defer closeServer()
	if _, err := client.Identity.Providers.ListAPIKeys(context.Background(), ListAPIKeysOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("expected invalid argument, got %v", err)
	}
}

func TestBillingSummaryDecoding(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/agents/billing/summary") {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("month") != "2026-01" || r.URL.Query().Get("project_id") != "proj-1" {
			t.Fatalf("query wrong: %s", r.URL.RawQuery)
		}
		writeJSON(t, w, 200, map[string]any{
			"account_id":             "acct-1",
			"month":                  "2026-01",
			"period_start":           "2026-01-01T00:00:00Z",
			"period_end":             "2026-02-01T00:00:00Z",
			"total_cpu_hours":        12.5,
			"total_ram_gb_hours":     25.5,
			"total_storage_gb_hours": 30.5,
			"cpu_cost":               1.5,
			"ram_cost":               2.5,
			"storage_cost":           3.5,
			"total_cost":             7.5,
			"total_runtimes":         42,
			"active_runtimes":        3,
			"cloud_breakdown":        map[string]any{"gravix": 7.5},
			"region_breakdown":       map[string]any{"us-central-1": 7.5},
			"template_breakdown":     map[string]any{},
		})
	})
	defer closeServer()

	summary, err := client.Agents.GetBillingSummary(context.Background(), BillingSummaryOptions{Month: "2026-01", ProjectID: "proj-1"})
	if err != nil {
		t.Fatalf("GetBillingSummary: %v", err)
	}
	if summary.TotalCPUHours != 12.5 || summary.TotalCost != 7.5 || summary.TotalRuntimes != 42 {
		t.Fatalf("summary wrong: %+v", summary)
	}
	if summary.ActiveRuntimes != 3 || summary.CloudBreakdown["gravix"] != 7.5 {
		t.Fatalf("breakdown wrong: %+v", summary)
	}
}

func TestBillingHistoryDecoding(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/agents/billing/history") {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("page") != "2" || q.Get("page_size") != "25" || q.Get("status") != "billed" {
			t.Fatalf("query wrong: %s", r.URL.RawQuery)
		}
		writeJSON(t, w, 200, map[string]any{
			"records": []map[string]any{{
				"billing_id":           "b1",
				"runtime_id":           testRuntimeID,
				"account_id":           "acct-1",
				"session_start":        "2026-01-01T00:00:00Z",
				"duration_seconds":     3600,
				"vcpu_count":           2,
				"memory_mb":            2048,
				"storage_gb":           8.5,
				"avg_cpu_percent":      12.5,
				"avg_memory_percent":   30.0,
				"total_cpu_seconds":    450.0,
				"total_ram_gb_seconds": 900.0,
				"storage_gb_months":    0.01,
				"cpu_cost":             0.5,
				"ram_cost":             0.25,
				"storage_cost":         0.05,
				"total_cost":           0.8,
				"billing_status":       "billed",
			}},
			"page":      2,
			"page_size": 25,
			"total":     51,
			"pages":     3,
		})
	})
	defer closeServer()

	history, err := client.Agents.GetBillingHistory(context.Background(), BillingHistoryOptions{Page: 2, PageSize: 25, Status: "billed"})
	if err != nil {
		t.Fatalf("GetBillingHistory: %v", err)
	}
	if len(history.Records) != 1 || history.Total != 51 || history.Pages != 3 {
		t.Fatalf("history wrong: %+v", history)
	}
	rec := history.Records[0]
	if rec.BillingID != "b1" || rec.DurationSeconds != 3600 || rec.TotalCost != 0.8 || rec.BillingStatus != "billed" {
		t.Fatalf("record wrong: %+v", rec)
	}
}

func TestUsageChartDecoding(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/v1/agents/usage/charts/runtimes") {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("granularity") != "hourly" {
			t.Fatalf("query wrong: %s", r.URL.RawQuery)
		}
		writeJSON(t, w, 200, map[string]any{
			"period_start": "2026-01-01T00:00:00Z",
			"period_end":   "2026-01-02T00:00:00Z",
			"granularity":  "hourly",
			"data_points": []map[string]any{
				{"timestamp": "2026-01-01T01:00:00Z", "value": 3.0, "breakdown": map[string]any{"total": 3, "started": 2}},
				{"timestamp": "2026-01-01T02:00:00Z", "value": 5.0},
			},
			"summary": map[string]any{
				"total_runtimes": 8,
				"total_started":  8,
				"peak_active":    5,
			},
		})
	})
	defer closeServer()

	chart, err := client.Agents.GetUsageChart(context.Background(), "runtimes", UsageChartOptions{Granularity: "hourly"})
	if err != nil {
		t.Fatalf("GetUsageChart: %v", err)
	}
	if chart.Granularity != "hourly" || len(chart.DataPoints) != 2 {
		t.Fatalf("chart wrong: %+v", chart)
	}
	if chart.DataPoints[0].Value != 3.0 || chart.DataPoints[0].Breakdown["started"] != 2 {
		t.Fatalf("data point wrong: %+v", chart.DataPoints[0])
	}
	if chart.Summary.TotalRuntimes != 8 || chart.Summary.PeakActive != 5 {
		t.Fatalf("summary wrong: %+v", chart.Summary)
	}
}

func TestUsageChartValidatesKind(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not be hit with an empty kind")
	})
	defer closeServer()
	if _, err := client.Agents.GetUsageChart(context.Background(), "", UsageChartOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("expected invalid argument, got %v", err)
	}
}

func TestParityWalletPausedAndEgressDrops(t *testing.T) {
	var info RuntimeInfo
	if err := json.Unmarshal([]byte(`{"runtime_id":"r","status":"paused","wallet_paused":true}`), &info); err != nil {
		t.Fatal(err)
	}
	if !info.WalletPaused {
		t.Fatal("wallet_paused not decoded")
	}
	var absent RuntimeInfo
	if err := json.Unmarshal([]byte(`{"runtime_id":"r","status":"running"}`), &absent); err != nil {
		t.Fatal(err)
	}
	if absent.WalletPaused {
		t.Fatal("wallet_paused should default false")
	}
	var m RuntimeLiveMetrics
	if err := json.Unmarshal([]byte(`{"network_egress_drops":42,"kernel_version":"7.3.5"}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.NetworkEgressDrops != 42 {
		t.Fatalf("network_egress_drops = %d, want 42", m.NetworkEgressDrops)
	}
}
