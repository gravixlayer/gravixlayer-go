package gravixlayer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ---- templates ----

type TemplateBuildStatus struct {
	BuildID         string `json:"build_id"`
	TemplateID      string `json:"template_id"`
	Status          string `json:"status"`
	Phase           string `json:"phase"`
	ProgressPercent int    `json:"progress_percent"`
	Error           string `json:"error,omitempty"`
	StartedAt       string `json:"started_at,omitempty"`
	CompletedAt     string `json:"completed_at,omitempty"`
}
type TemplateBuildResponse struct {
	BuildID    string `json:"build_id"`
	TemplateID string `json:"template_id"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}
type TemplateInfo struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Description       string `json:"description"`
	VCPUCount         int    `json:"vcpu_count"`
	MemoryMB          int    `json:"memory_mb"`
	DiskSizeMB        int    `json:"disk_size_mb"`
	Visibility        string `json:"visibility"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
	Cloud             string `json:"cloud,omitempty"`
	Region            string `json:"region,omitempty"`
	Kind              string `json:"kind,omitempty"`
	IsActive          *bool  `json:"is_active,omitempty"`
	LatestBuildID     string `json:"latest_build_id,omitempty"`
	LatestBuildStatus string `json:"latest_build_status,omitempty"`
}
type TemplateSnapshot struct {
	TemplateID        string `json:"template_id"`
	Name              string `json:"name"`
	Description       string `json:"description"`
	HasSnapshot       bool   `json:"has_snapshot"`
	VCPUCount         int    `json:"vcpu_count"`
	MemoryMB          int    `json:"memory_mb"`
	CreatedAt         string `json:"created_at"`
	GuestAgentVersion string `json:"guest_agent_version,omitempty"`
	SnapshotSizeBytes int64  `json:"snapshot_size_bytes,omitempty"`
}
type TemplateListResponse struct {
	Templates []TemplateInfo `json:"templates"`
	Limit     int            `json:"limit"`
	Offset    int            `json:"offset"`
}
type TemplateDeleteResponse struct {
	TemplateID string
	Deleted    bool
}
type TemplateBuildEvent struct {
	Seq      int64  `json:"seq"`
	Kind     string `json:"kind"`
	Step     string `json:"step,omitempty"`
	Status   string `json:"status,omitempty"`
	Message  string `json:"message,omitempty"`
	Progress int    `json:"progress,omitempty"`
}

type TemplatesService struct{ client *Client }

func (s *TemplatesService) Build(ctx context.Context, spec any, cloud, region string, options ...CallOption) (*TemplateBuildResponse, error) {
	body, err := TemplateBuilderPayload(spec)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, invalidf("template specification must not be empty")
	}
	if cloud == "" {
		if existing, ok := body["cloud"].(string); ok && strings.TrimSpace(existing) != "" {
			cloud = existing
		} else {
			cloud = s.client.cloud
		}
	}
	if region == "" {
		if existing, ok := body["region"].(string); ok && strings.TrimSpace(existing) != "" {
			region = existing
		} else {
			region = s.client.region
		}
	}
	// Same contract as runtime create: either dimension only when chosen —
	// unset, the server resolves the platform default placement.
	if cloud != "" {
		body["cloud"] = cloud
	} else {
		delete(body, "cloud")
	}
	if region != "" {
		body["region"] = region
	} else {
		delete(body, "region")
	}
	var out TemplateBuildResponse
	err = s.client.do(ctx, http.MethodPost, agentsService, "template/build", jsonBody{body}, &out, options...)
	return &out, err
}
func (s *TemplatesService) GetBuildStatus(ctx context.Context, buildID string, options ...CallOption) (*TemplateBuildStatus, error) {
	if err := validateNonEmpty(buildID, "build_id"); err != nil {
		return nil, err
	}
	var out TemplateBuildStatus
	err := s.client.do(ctx, http.MethodGet, agentsService, "template/builds/"+url.PathEscape(buildID)+"/status", nil, &out, options...)
	return &out, err
}

// RetryBuild re-runs a failed or cancelled build from its original spec. The
// retry starts a NEW build — the response carries the new build's id — which
// then progresses through the same phases as a fresh build, so GetBuildStatus
// and StreamBuildEvents track it exactly like the original.
func (s *TemplatesService) RetryBuild(ctx context.Context, buildID string, options ...CallOption) (*TemplateBuildResponse, error) {
	if err := validateNonEmpty(buildID, "build_id"); err != nil {
		return nil, err
	}
	var out TemplateBuildResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "template/builds/"+url.PathEscape(buildID)+"/retry", nil, &out, options...)
	return &out, err
}

type TemplateBuildEventStream struct {
	body    io.Closer
	decoder *SSEDecoder
}

func (s *TemplateBuildEventStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	return s.body.Close()
}
func (s *TemplateBuildEventStream) Recv() (*TemplateBuildEvent, error) {
	for {
		raw, err := s.decoder.Next()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(raw.Data) == "" {
			continue
		}
		if raw.Data == "[DONE]" {
			return nil, io.EOF
		}
		var out TemplateBuildEvent
		if json.Unmarshal([]byte(raw.Data), &out) != nil {
			continue
		}
		if out.Seq == 0 && raw.ID != "" {
			if seq, err := strconv.ParseInt(raw.ID, 10, 64); err == nil {
				out.Seq = seq
			}
		}
		return &out, nil
	}
}
func (s *TemplatesService) StreamBuildEvents(ctx context.Context, buildID string, afterSeq int64, options ...CallOption) (*TemplateBuildEventStream, error) {
	if err := validateNonEmpty(buildID, "build_id"); err != nil {
		return nil, err
	}
	q := url.Values{"after_seq": []string{strconv.FormatInt(afterSeq, 10)}}
	resp, err := s.client.stream(ctx, http.MethodGet, agentsService, "template/builds/"+url.PathEscape(buildID)+"/events?"+q.Encode(), nil, options...)
	if err != nil {
		return nil, err
	}
	return &TemplateBuildEventStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}
func (s *TemplatesService) BuildAndWait(ctx context.Context, spec any, cloud, region string, pollInterval, timeout time.Duration, onPhase func(*TemplateBuildStatus), options ...CallOption) (*TemplateBuildStatus, error) {
	started, err := s.Build(ctx, spec, cloud, region, options...)
	if err != nil {
		return nil, err
	}
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	deadline := time.Now().Add(timeout)
	lastPhase := ""
	for {
		status, err := s.GetBuildStatus(ctx, started.BuildID, options...)
		if err != nil {
			return nil, err
		}
		if status.Phase != lastPhase {
			lastPhase = status.Phase
			if onPhase != nil {
				onPhase(status)
			}
		}
		if status.Status == "completed" || status.Status == "ready" {
			return status, nil
		}
		if status.Status == "failed" || status.Status == "cancelled" || status.Status == "canceled" {
			message := firstNonEmpty(status.Error, "The build failed.")
			return status, &Error{Kind: ErrorKindAPI, Message: "Template build " + started.BuildID + " failed: " + message}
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

type ListTemplatesOptions struct {
	ProjectID       string
	Limit           int
	Offset          int
	Search          string
	IncludeInactive bool
}

func (s *TemplatesService) List(ctx context.Context, options ListTemplatesOptions, callOptions ...CallOption) (*TemplateListResponse, error) {
	extra := map[string]string{"kind": "sandbox", "project_id": options.ProjectID, "search": options.Search}
	if options.IncludeInactive {
		extra["include_inactive"] = "true"
	}
	var out TemplateListResponse
	err := s.client.do(ctx, http.MethodGet, agentsService, listQuery("template", options.Limit, options.Offset, extra), nil, &out, callOptions...)
	if out.Limit == 0 {
		out.Limit = firstNonZero(options.Limit, 100)
	}
	return &out, err
}
func firstNonZero(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}
func (s *TemplatesService) Get(ctx context.Context, templateID string, options ...CallOption) (*TemplateInfo, error) {
	if err := validateNonEmpty(templateID, "template_id"); err != nil {
		return nil, err
	}
	var out TemplateInfo
	err := s.client.do(ctx, http.MethodGet, agentsService, "template/"+url.PathEscape(templateID), nil, &out, options...)
	return &out, err
}
func (s *TemplatesService) GetSnapshot(ctx context.Context, templateID string, options ...CallOption) (*TemplateSnapshot, error) {
	if err := validateNonEmpty(templateID, "template_id"); err != nil {
		return nil, err
	}
	var out TemplateSnapshot
	err := s.client.do(ctx, http.MethodGet, agentsService, "template/"+url.PathEscape(templateID)+"/snapshot", nil, &out, options...)
	return &out, err
}
func (s *TemplatesService) Delete(ctx context.Context, templateID string, options ...CallOption) (*TemplateDeleteResponse, error) {
	if err := validateNonEmpty(templateID, "template_id"); err != nil {
		return nil, err
	}
	if err := s.client.do(ctx, http.MethodDelete, agentsService, "template/"+url.PathEscape(templateID), nil, nil, options...); err != nil {
		return nil, err
	}
	return &TemplateDeleteResponse{TemplateID: templateID, Deleted: true}, nil
}

// ---- snapshots ----

type Snapshot struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Description        string `json:"description"`
	Kind               string `json:"kind"`
	State              string `json:"state"`
	Cloud              string `json:"cloud"`
	Region             string `json:"region"`
	VCPUCount          int    `json:"vcpu_count"`
	MemoryMB           int    `json:"memory_mb"`
	DiskSizeMB         int    `json:"disk_size_mb"`
	Visibility         string `json:"visibility"`
	IsActive           bool   `json:"is_active"`
	Source             string `json:"source"`
	SourceTemplateID   string `json:"source_template_id"`
	SourceRuntimeID    string `json:"source_runtime_id,omitempty"`
	DistributionStatus string `json:"distribution_status"`
	SizeBytes          int64  `json:"size_bytes"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	LastUsedAt         string `json:"last_used_at,omitempty"`
}
type SnapshotListResponse struct {
	Snapshots []Snapshot `json:"snapshots"`
	Limit     int        `json:"limit"`
	Offset    int        `json:"offset"`
	Total     int        `json:"total"`
}
type SnapshotDeleteResponse struct {
	SnapshotID string
	Deleted    bool
}
type SnapshotsService struct{ client *Client }
type CreateSnapshotOptions struct {
	Description string
	Kind        string
}

func (s *SnapshotsService) Create(ctx context.Context, runtimeID, name string, options CreateSnapshotOptions, callOptions ...CallOption) (*Snapshot, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(name, "name"); err != nil {
		return nil, err
	}
	kind := firstNonEmpty(options.Kind, "cold")
	if kind != "cold" && kind != "hot" {
		return nil, invalidf("snapshot kind must be cold or hot")
	}
	body := map[string]any{"runtime_id": runtimeID, "name": name, "kind": kind}
	if options.Description != "" {
		body["description"] = options.Description
	}
	var out Snapshot
	callOptions = append([]CallOption{WithRequestTimeout(10 * time.Minute)}, callOptions...)
	err := s.client.do(ctx, http.MethodPost, agentsService, "snapshots", jsonBody{body}, &out, callOptions...)
	return &out, err
}

type ListSnapshotsOptions struct {
	Limit     int
	Offset    int
	Kind      string
	RuntimeID string
	State     string
	Source    string
	ProjectID string
}

func (s *SnapshotsService) List(ctx context.Context, options ListSnapshotsOptions, callOptions ...CallOption) (*SnapshotListResponse, error) {
	extra := map[string]string{"kind": options.Kind, "runtime_id": options.RuntimeID, "state": options.State, "source": options.Source, "project_id": options.ProjectID}
	limit := options.Limit
	if limit <= 0 {
		limit = 20
	}
	var out SnapshotListResponse
	err := s.client.do(ctx, http.MethodGet, agentsService, listQuery("snapshots", limit, options.Offset, extra), nil, &out, callOptions...)
	if out.Total == 0 {
		out.Total = len(out.Snapshots)
	}
	return &out, err
}
func snapshotPath(snapshot string) (string, error) {
	if err := validateNonEmpty(snapshot, "snapshot"); err != nil {
		return "", err
	}
	return "snapshots/" + url.PathEscape(snapshot), nil
}

func (s *SnapshotsService) Get(ctx context.Context, snapshot string, options ...CallOption) (*Snapshot, error) {
	p, err := snapshotPath(snapshot)
	if err != nil {
		return nil, err
	}
	var out Snapshot
	err = s.client.do(ctx, http.MethodGet, agentsService, p, nil, &out, options...)
	return &out, err
}
func (s *SnapshotsService) Activate(ctx context.Context, snapshot string, options ...CallOption) (*Snapshot, error) {
	p, err := snapshotPath(snapshot)
	if err != nil {
		return nil, err
	}
	var out Snapshot
	err = s.client.do(ctx, http.MethodPost, agentsService, p+"/activate", nil, &out, options...)
	return &out, err
}
func (s *SnapshotsService) Deactivate(ctx context.Context, snapshot string, options ...CallOption) (*Snapshot, error) {
	p, err := snapshotPath(snapshot)
	if err != nil {
		return nil, err
	}
	var out Snapshot
	err = s.client.do(ctx, http.MethodPost, agentsService, p+"/deactivate", nil, &out, options...)
	return &out, err
}
func (s *SnapshotsService) Delete(ctx context.Context, snapshot string, options ...CallOption) (*SnapshotDeleteResponse, error) {
	p, err := snapshotPath(snapshot)
	if err != nil {
		return nil, err
	}
	if err = s.client.do(ctx, http.MethodDelete, agentsService, p, nil, nil, options...); err != nil {
		return nil, err
	}
	return &SnapshotDeleteResponse{SnapshotID: snapshot, Deleted: true}, nil
}

type ForkSnapshotOptions struct {
	Count          int
	TimeoutSeconds *int
	EnvVars        map[string]string
	Metadata       map[string]any
}

func (s *SnapshotsService) Fork(ctx context.Context, snapshot string, options ForkSnapshotOptions, callOptions ...CallOption) (*ForkResponse, error) {
	p, err := snapshotPath(snapshot)
	if err != nil {
		return nil, err
	}
	count := options.Count
	if count == 0 {
		count = 1
	}
	if count < 1 || count > 100 {
		return nil, invalidf("fork count must be between 1 and 100")
	}
	body := map[string]any{"count": count}
	if options.TimeoutSeconds != nil {
		body["timeout_seconds"] = *options.TimeoutSeconds
	}
	if options.EnvVars != nil {
		body["env_vars"] = options.EnvVars
	}
	if options.Metadata != nil {
		body["metadata"] = options.Metadata
	}
	callOptions = append([]CallOption{WithRequestTimeout(10 * time.Minute)}, callOptions...)
	data, err := s.client.doBytes(ctx, http.MethodPost, agentsService, p+"/fork", jsonBody{body}, callOptions...)
	if err != nil {
		return nil, err
	}
	return parseForkResponse(data)
}
