package gravixlayer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type AgentBuildStatusResponse struct {
	BuildID         string `json:"build_id"`
	TemplateID      string `json:"template_id"`
	Status          string `json:"status"`
	Phase           string `json:"phase"`
	ProgressPercent int    `json:"progress_percent"`
	Error           string `json:"error,omitempty"`
	StartedAt       string `json:"started_at,omitempty"`
	CompletedAt     string `json:"completed_at,omitempty"`
}
type AgentBuildResponse struct {
	BuildID    string `json:"build_id"`
	TemplateID string `json:"template_id"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}
type AgentDeployResponse struct {
	AgentID          string `json:"agent_id"`
	RuntimeID        string `json:"runtime_id"`
	Endpoint         string `json:"endpoint"`
	A2AEndpoint      string `json:"a2a_endpoint"`
	MCPEndpoint      string `json:"mcp_endpoint"`
	AgentCardURL     string `json:"agent_card_url"`
	InternalEndpoint string `json:"internal_endpoint"`
	Status           string `json:"status"`
	DNSStatus        string `json:"dns_status"`
	Name             string `json:"name"`
	Framework        string `json:"framework"`
	CreatedAt        string `json:"created_at"`
}
type AgentEndpoint struct {
	AgentID          string            `json:"agent_id"`
	Endpoint         string            `json:"endpoint"`
	InternalEndpoint string            `json:"internal_endpoint"`
	Protocols        map[string]string `json:"protocols"`
	AgentCardURL     string            `json:"agent_card_url"`
	Health           string            `json:"health"`
	DNSStatus        string            `json:"dns_status"`
	Name             string            `json:"name"`
	Framework        string            `json:"framework"`
	A2AEndpoint      string            `json:"a2a_endpoint"`
	MCPEndpoint      string            `json:"mcp_endpoint"`
	Status           string            `json:"status"`
	CreatedAt        string            `json:"created_at"`
	UpdatedAt        string            `json:"updated_at"`
}
type AgentDestroyResponse struct {
	AgentID string `json:"agent_id"`
	Status  string `json:"status"`
}

type AgentBuildConfig struct {
	Name                string
	Description         string
	Entrypoint          string
	PythonVersion       string
	Framework           string
	Ports               []int
	VCPUCount           int
	MemoryMB            int
	DiskMB              int
	Environment         map[string]string
	StartCmd            string
	StartUser           string
	ReadyCmd            string
	ReadyTimeoutSeconds int
	Tags                map[string]string
}
type AgentDeployConfig struct {
	Framework      string
	EntryPoint     string
	HTTPPort       int
	A2APort        int
	MCPPort        int
	Protocols      []string
	IsPublic       bool
	Environment    map[string]string
	TimeoutSeconds int
	AgentCard      map[string]any
}
type AgentInvokeParams struct {
	Input     any            `json:"input,omitempty"`
	SessionID string         `json:"session_id,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	Resume    any            `json:"resume,omitempty"`
}

type AgentFile struct {
	Name string
	Data []byte
	Mode int64
}
type AgentSource struct {
	Directory string
	Files     []AgentFile
}

type AgentsService struct {
	client    *Client
	mu        sync.Mutex
	endpoints map[string]string
}

func (s *AgentsService) endpointCache() map[string]string {
	if s.endpoints == nil {
		s.endpoints = make(map[string]string)
	}
	return s.endpoints
}

// GetQuota returns the account's resource limits and current usage: vCPU,
// memory, and disk caps with live consumption, plus the per-minute rate
// limits the control plane enforces on API requests and runtime lifecycle
// operations.
func (s *AgentsService) GetQuota(ctx context.Context, options ...CallOption) (*Quota, error) {
	var out Quota
	err := s.client.do(ctx, http.MethodGet, agentsService, "quota", nil, &out, options...)
	return &out, err
}

// GetBillingSummary reads the account's usage and cost rollup for one
// billing period — cpu/ram/storage hours and costs, runtime counts, and the
// per-cloud and per-region breakdowns.
func (s *AgentsService) GetBillingSummary(ctx context.Context, options BillingSummaryOptions, callOptions ...CallOption) (*BillingSummary, error) {
	q := url.Values{}
	if options.Month != "" {
		q.Set("month", options.Month)
	}
	if options.ProjectID != "" {
		q.Set("project_id", options.ProjectID)
	}
	path := "billing/summary"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out BillingSummary
	err := s.client.do(ctx, http.MethodGet, agentsService, path, nil, &out, callOptions...)
	return &out, err
}

// GetBillingHistory reads one page of the account's metered runtime sessions.
func (s *AgentsService) GetBillingHistory(ctx context.Context, options BillingHistoryOptions, callOptions ...CallOption) (*BillingHistory, error) {
	q := url.Values{}
	if options.Page > 0 {
		q.Set("page", strconv.FormatInt(options.Page, 10))
	}
	if options.PageSize > 0 {
		q.Set("page_size", strconv.FormatInt(options.PageSize, 10))
	}
	if options.StartTime != "" {
		q.Set("start_time", options.StartTime)
	}
	if options.EndTime != "" {
		q.Set("end_time", options.EndTime)
	}
	if options.RuntimeID != "" {
		q.Set("runtime_id", options.RuntimeID)
	}
	if options.Status != "" {
		q.Set("status", options.Status)
	}
	if options.ProjectID != "" {
		q.Set("project_id", options.ProjectID)
	}
	path := "billing/history"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out BillingHistory
	err := s.client.do(ctx, http.MethodGet, agentsService, path, nil, &out, callOptions...)
	return &out, err
}

// GetUsageChart reads a time-bucketed usage series. Kind is one of
// `runtimes`, `cpu-hours`, `ram-hours`, `storage`, or `costs`.
func (s *AgentsService) GetUsageChart(ctx context.Context, kind string, options UsageChartOptions, callOptions ...CallOption) (*UsageChart, error) {
	if err := validateNonEmpty(kind, "kind"); err != nil {
		return nil, err
	}
	q := url.Values{}
	if options.Granularity != "" {
		q.Set("granularity", options.Granularity)
	}
	if options.StartTime != "" {
		q.Set("start_time", options.StartTime)
	}
	if options.EndTime != "" {
		q.Set("end_time", options.EndTime)
	}
	if options.ProjectID != "" {
		q.Set("project_id", options.ProjectID)
	}
	path := "usage/charts/" + url.PathEscape(kind)
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out UsageChart
	err := s.client.do(ctx, http.MethodGet, agentsService, path, nil, &out, callOptions...)
	return &out, err
}

func serializeAgentBuildConfig(c AgentBuildConfig) (map[string]any, error) {
	if strings.TrimSpace(c.Framework) != "" {
		var err error
		c.Framework, err = normalizeFramework(c.Framework)
		if err != nil {
			return nil, err
		}
	}
	body := map[string]any{"name": c.Name, "ports": c.Ports}
	if len(body["ports"].([]int)) == 0 {
		body["ports"] = []int{8000}
	}
	if c.Description != "" {
		body["description"] = c.Description
	}
	if c.Entrypoint != "" {
		body["entrypoint"] = c.Entrypoint
	}
	if c.PythonVersion != "" {
		body["python_version"] = c.PythonVersion
	}
	if c.Framework != "" {
		body["framework"] = c.Framework
	}
	if c.VCPUCount > 0 {
		body["vcpu_count"] = c.VCPUCount
	}
	if c.MemoryMB > 0 {
		body["memory_mb"] = c.MemoryMB
	}
	if c.DiskMB > 0 {
		body["disk_mb"] = c.DiskMB
	}
	if len(c.Environment) > 0 {
		body["environment"] = c.Environment
	}
	if c.StartCmd != "" {
		body["start_cmd"] = c.StartCmd
	}
	if c.StartUser != "" {
		body["start_user"] = c.StartUser
	}
	if c.ReadyCmd != "" {
		body["ready_cmd"] = c.ReadyCmd
	}
	if c.ReadyTimeoutSeconds > 0 {
		body["ready_timeout_secs"] = c.ReadyTimeoutSeconds
	}
	if len(c.Tags) > 0 {
		body["tags"] = c.Tags
	}
	return body, nil
}
func normalizeFramework(v string) (string, error) {
	n := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(v, "_", "-")))
	if n == "a2a" || n == "a2a-native" {
		return "", invalidf("agent-to-agent is a protocol, not a framework; choose a framework and enable the a2a protocol separately")
	}
	switch n {
	case "openai":
		return "openai-agents", nil
	case "claude", "claude-agent", "claude-agent-sdk":
		return "anthropic", nil
	case "strands-agents":
		return "strands", nil
	}
	return n, nil
}

func readAgentSource(source AgentSource) ([]AgentFile, error) {
	if source.Directory != "" {
		return readProjectDirectory(source.Directory)
	}
	files := append([]AgentFile(nil), source.Files...)
	if len(files) == 0 {
		return nil, invalidf("the agent source is empty")
	}
	for _, f := range files {
		if f.Name == "" || strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") {
			return nil, invalidf("invalid archive file name %q", f.Name)
		}
	}
	return files, nil
}

var defaultArchiveExcludes = map[string]bool{
	"__pycache__": true, ".git": true, ".venv": true, "venv": true, "env": true,
	"node_modules": true, ".mypy_cache": true, ".pytest_cache": true, ".ruff_cache": true,
	".tox": true, "dist": true, "build": true, ".DS_Store": true,
}

var excludedArchiveSuffixes = []string{".egg-info", ".pyc", ".pyo"}

func excludedArchiveName(name string) bool {
	if defaultArchiveExcludes[name] || name == ".env" || strings.HasPrefix(name, ".env.") || name == ".envrc" {
		return true
	}
	for _, suffix := range excludedArchiveSuffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func readProjectDirectory(root string) ([]AgentFile, error) {
	root = filepath.Clean(root)
	var files []AgentFile
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		for _, part := range parts {
			if excludedArchiveName(part) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, AgentFile{Name: filepath.ToSlash(rel), Data: data, Mode: int64(info.Mode().Perm())})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, invalidf("project directory %q has no files", root)
	}
	return files, nil
}
func mustJSONBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func createTarGz(files []AgentFile) ([]byte, error) {
	files = append([]AgentFile(nil), files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, file := range files {
		if file.Mode == 0 {
			file.Mode = 0o644
		}
		hdr := &tar.Header{Name: file.Name, Mode: file.Mode, Size: int64(len(file.Data)), Format: tar.FormatUSTAR}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(file.Data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
func multipartArchive(metadata map[string]any, archive []byte) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("metadata", string(mustJSONBytes(metadata))); err != nil {
		return nil, "", err
	}
	part, err := w.CreateFormFile("archive", "project.tar.gz")
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(archive); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

type BuildAgentOptions struct {
	Config    AgentBuildConfig
	Target    string
	Protocols []string
}

func (s *AgentsService) buildResolved(ctx context.Context, files []AgentFile, config AgentBuildConfig, callOptions ...CallOption) (*AgentBuildResponse, error) {
	archive, err := createTarGz(files)
	if err != nil {
		return nil, invalidf("create source archive: %v", err)
	}
	metadata, err := serializeAgentBuildConfig(config)
	if err != nil {
		return nil, err
	}
	body, ct, err := multipartArchive(metadata, archive)
	if err != nil {
		return nil, invalidf("encode build upload: %v", err)
	}
	var out AgentBuildResponse
	err = s.client.do(ctx, http.MethodPost, agentsService, "template/build-agent", rawBody{ct, body}, &out, callOptions...)
	return &out, err
}

func (s *AgentsService) Build(ctx context.Context, source AgentSource, options BuildAgentOptions, callOptions ...CallOption) (*AgentBuildResponse, error) {
	if err := validateNonEmpty(options.Config.Name, "name"); err != nil {
		return nil, err
	}
	files, resolvedConfig, err := resolveAgentBuildConfig(source, options)
	if err != nil {
		return nil, err
	}
	return s.buildResolved(ctx, files, resolvedConfig, callOptions...)
}
func (s *AgentsService) GetBuildStatus(ctx context.Context, buildID string, options ...CallOption) (*AgentBuildStatusResponse, error) {
	if err := validateNonEmpty(buildID, "build_id"); err != nil {
		return nil, err
	}
	var out AgentBuildStatusResponse
	err := s.client.do(ctx, http.MethodGet, agentsService, "template/builds/"+url.PathEscape(buildID)+"/status", nil, &out, options...)
	return &out, err
}
func (s *AgentsService) WaitForBuild(ctx context.Context, buildID string, pollInterval, timeout time.Duration, onPhase func(*AgentBuildStatusResponse), options ...CallOption) (*AgentBuildStatusResponse, error) {
	if pollInterval <= 0 {
		pollInterval = 5 * time.Second
	}
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	deadline := time.Now().Add(timeout)
	last := ""
	for {
		status, err := s.GetBuildStatus(ctx, buildID, options...)
		if err != nil {
			return nil, err
		}
		if status.Phase != last {
			last = status.Phase
			if onPhase != nil {
				onPhase(status)
			}
		}
		switch status.Status {
		case "ready", "completed", "success":
			return status, nil
		case "failed", "cancelled", "canceled":
			return status, &Error{Kind: ErrorKindAPI, Message: "agent build " + buildID + " failed: " + status.Error}
		}
		if time.Now().After(deadline) {
			return status, timeoutError(nil, timeout)
		}
		select {
		case <-ctx.Done():
			return status, ctxErr(ctx.Err(), timeout)
		case <-time.After(pollInterval):
		}
	}
}

type DeployAgentOptions struct {
	Source            AgentSource
	TemplateID        string
	Build             AgentBuildConfig
	Deploy            AgentDeployConfig
	Target            string
	DeployEnvironment map[string]string
	PollInterval      time.Duration
	BuildTimeout      time.Duration
}

func serializeAgentDeploy(templateID string, c AgentDeployConfig) (map[string]any, error) {
	if strings.TrimSpace(c.Framework) != "" {
		var err error
		c.Framework, err = normalizeFramework(c.Framework)
		if err != nil {
			return nil, err
		}
	}
	body := map[string]any{"template_id": templateID}
	if c.Framework != "" {
		body["framework"] = c.Framework
	}
	if c.EntryPoint != "" {
		body["entry_point"] = c.EntryPoint
	}
	if c.HTTPPort > 0 {
		body["http_port"] = c.HTTPPort
	}
	if c.A2APort > 0 {
		body["a2a_port"] = c.A2APort
	}
	if c.MCPPort > 0 {
		body["mcp_port"] = c.MCPPort
	}
	if len(c.Protocols) > 0 {
		body["protocols"] = c.Protocols
	}
	if c.IsPublic {
		body["is_public"] = true
	}
	if len(c.Environment) > 0 {
		body["environment"] = c.Environment
	}
	if c.TimeoutSeconds > 0 {
		body["timeout"] = c.TimeoutSeconds
	}
	if c.AgentCard != nil {
		body["agent_card"] = c.AgentCard
	}
	return body, nil
}
func (s *AgentsService) Deploy(ctx context.Context, options DeployAgentOptions, callOptions ...CallOption) (*AgentDeployResponse, error) {
	if options.Source.Directory != "" || len(options.Source.Files) > 0 {
		if options.TemplateID != "" {
			return nil, invalidf("provide either source or templateID, not both")
		}
		if options.Build.Name == "" {
			return nil, invalidf("name is required when building from source")
		}
		buildOptions := BuildAgentOptions{Config: options.Build, Target: options.Target, Protocols: options.Deploy.Protocols}
		files, resolvedConfig, err := resolveAgentBuildConfig(options.Source, buildOptions)
		if err != nil {
			return nil, err
		}
		started, err := s.buildResolved(ctx, files, resolvedConfig, callOptions...)
		if err != nil {
			return nil, err
		}
		status, err := s.WaitForBuild(ctx, started.BuildID, options.PollInterval, options.BuildTimeout, nil, callOptions...)
		if err != nil {
			return nil, err
		}
		options.TemplateID = status.TemplateID
		if options.Deploy.Framework == "" {
			options.Deploy.Framework = resolvedConfig.Framework
		}
		if options.Deploy.EntryPoint == "" {
			options.Deploy.EntryPoint = resolvedConfig.Entrypoint
		}
		if options.Deploy.HTTPPort == 0 {
			options.Deploy.HTTPPort = resolveAgentHTTPPort(0, resolvedConfig.Ports)
		}
		if options.DeployEnvironment == nil && options.Deploy.Environment == nil && len(resolvedConfig.Environment) > 0 {
			options.Deploy.Environment = copyStringMap(resolvedConfig.Environment)
		}
	}
	if options.TemplateID == "" {
		return nil, invalidf("provide source or templateID")
	}
	deploy := options.Deploy
	if options.DeployEnvironment != nil {
		deploy.Environment = options.DeployEnvironment
	}
	var out AgentDeployResponse
	deployBody, err := serializeAgentDeploy(options.TemplateID, deploy)
	if err != nil {
		return nil, err
	}
	err = s.client.do(ctx, http.MethodPost, agentsService, "deploy", jsonBody{deployBody}, &out, callOptions...)
	if err == nil && out.Endpoint != "" {
		s.remember(out.AgentID, strings.TrimRight(out.Endpoint, "/"))
	}
	return &out, err
}
func (s *AgentsService) remember(agentID, endpoint string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cache := s.endpointCache()
	if len(cache) >= 1024 {
		for k := range cache {
			delete(cache, k)
			break
		}
	}
	cache[agentID] = endpoint
}
func (s *AgentsService) forget(agentID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.endpointCache(), agentID)
}
func (s *AgentsService) ListTemplates(ctx context.Context, projectID string, limit, offset int, options ...CallOption) (*TemplateListResponse, error) {
	var out TemplateListResponse
	err := s.client.do(ctx, http.MethodGet, agentsService, listQuery("template", limit, offset, map[string]string{"kind": "agent", "project_id": projectID}), nil, &out, options...)
	return &out, err
}
func (s *AgentsService) Get(ctx context.Context, agentID string, options ...CallOption) (*AgentEndpoint, error) {
	if err := validateNonEmpty(agentID, "agent_id"); err != nil {
		return nil, err
	}
	var out AgentEndpoint
	err := s.client.do(ctx, http.MethodGet, agentsService, url.PathEscape(agentID)+"/endpoint", nil, &out, options...)
	if err == nil && out.Endpoint != "" {
		s.remember(agentID, strings.TrimRight(out.Endpoint, "/"))
	}
	return &out, err
}
func (s *AgentsService) Destroy(ctx context.Context, agentID string, options ...CallOption) (*AgentDestroyResponse, error) {
	if err := validateNonEmpty(agentID, "agent_id"); err != nil {
		return nil, err
	}
	s.forget(agentID)
	var out AgentDestroyResponse
	err := s.client.do(ctx, http.MethodDelete, agentsService, url.PathEscape(agentID), nil, &out, options...)
	if out.AgentID == "" {
		out.AgentID = agentID
	}
	if out.Status == "" {
		out.Status = "deleted"
	}
	return &out, err
}
func (s *AgentsService) endpointFor(ctx context.Context, agentID string, options ...CallOption) (string, error) {
	s.mu.Lock()
	endpoint := s.endpointCache()[agentID]
	s.mu.Unlock()
	if endpoint != "" {
		return endpoint, nil
	}
	info, err := s.Get(ctx, agentID, options...)
	if err != nil {
		return "", err
	}
	if info.Endpoint == "" {
		return "", connectionError(errAgentEndpointMissing{})
	}
	return strings.TrimRight(info.Endpoint, "/"), nil
}

type errAgentEndpointMissing struct{}

func (errAgentEndpointMissing) Error() string { return "agent endpoint missing" }
func (s *AgentsService) Invoke(ctx context.Context, agentID string, params AgentInvokeParams, out any, options ...CallOption) error {
	base, err := s.endpointFor(ctx, agentID, options...)
	if err != nil {
		return err
	}
	err = s.client.do(ctx, http.MethodPost, "", base+"/invoke", jsonBody{params}, out, options...)
	if err != nil {
		s.forget(agentID)
	}
	return err
}

type AgentEventStream struct {
	body    io.Closer
	decoder *SSEDecoder
}

func (s *AgentEventStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	return s.body.Close()
}
func (s *AgentEventStream) Recv() (*SSEEvent, error) {
	for {
		e, err := s.decoder.Next()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(e.Data) == "" {
			continue
		}
		if e.Data == "[DONE]" {
			return nil, io.EOF
		}
		return e, nil
	}
}
func (s *AgentsService) Stream(ctx context.Context, agentID string, params AgentInvokeParams, options ...CallOption) (*AgentEventStream, error) {
	base, err := s.endpointFor(ctx, agentID, options...)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.stream(ctx, http.MethodPost, "", base+"/stream", jsonBody{params}, options...)
	if err != nil {
		s.forget(agentID)
		return nil, err
	}
	return &AgentEventStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}
