package gravixlayer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

type StorageBucket struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Source         string `json:"source"`
	Provider       string `json:"provider"`
	Region         string `json:"region"`
	Bucket         string `json:"bucket"`
	Prefix         string `json:"prefix,omitempty"`
	Endpoint       string `json:"endpoint,omitempty"`
	PathStyle      *bool  `json:"path_style,omitempty"`
	AuthMode       string `json:"auth_mode,omitempty"`
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
	VerifyError    string `json:"verify_error,omitempty"`
	LastVerifiedAt string `json:"last_verified_at,omitempty"`
	CreatedAt      string `json:"created_at,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}
type StorageBucketList struct {
	Buckets []StorageBucket `json:"buckets"`
	Total   int             `json:"total"`
}
type RuntimeMount struct {
	ID         string `json:"id"`
	RuntimeID  string `json:"runtime_id"`
	Kind       string `json:"kind"`
	TargetID   string `json:"target_id,omitempty"`
	MountPath  string `json:"mount_path"`
	Mode       string `json:"mode"`
	State      string `json:"state"`
	Error      string `json:"error,omitempty"`
	Provenance string `json:"provenance,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
	DetachedAt string `json:"detached_at,omitempty"`
}
type RuntimeMountList struct {
	Mounts []RuntimeMount `json:"mounts"`
}

type MountInput struct {
	Kind               string
	Path               string
	Mode               string
	Required           *bool
	Bucket             string
	URL                string
	Ref                string
	Depth              *int
	RefreshSeconds     *int
	CredentialProvider string
	CredentialSecret   string
}

func (m MountInput) body() (map[string]any, error) {
	kind := m.Kind
	if kind == "" {
		return nil, invalidf("mount.kind is required")
	}
	if kind != "bucket" && kind != "git" {
		return nil, invalidf("mount.kind must be bucket or git")
	}
	if err := validateRemotePath(m.Path); err != nil {
		return nil, invalidf("mount.path: %v", err)
	}
	if !strings.HasPrefix(m.Path, "/") || m.Path == "/" || strings.HasSuffix(m.Path, "/") || strings.Contains(m.Path, "//") {
		return nil, invalidf("mount.path must be a normalized absolute path below the guest root")
	}
	body := map[string]any{"kind": kind, "path": m.Path}
	if m.Mode != "" {
		if m.Mode != "ro" && m.Mode != "rw" {
			return nil, invalidf("mount.mode must be ro or rw")
		}
		if kind == "git" && m.Mode == "rw" {
			return nil, invalidf("git mounts are read-only")
		}
		body["mode"] = m.Mode
	}
	if m.Required != nil {
		body["required"] = *m.Required
	}
	if kind == "bucket" {
		if m.URL != "" || m.Ref != "" || m.Depth != nil || m.RefreshSeconds != nil || m.CredentialProvider != "" || m.CredentialSecret != "" {
			return nil, invalidf("git mount fields are not valid for bucket mounts")
		}
		if strings.TrimSpace(m.Bucket) == "" {
			return nil, invalidf("a bucket mount needs bucket (bucket id or name)")
		}
		body["bucket"] = m.Bucket
		return body, nil
	}
	if m.Bucket != "" {
		return nil, invalidf("mount.bucket is for bucket mounts, not git")
	}
	if !strings.HasPrefix(strings.ToLower(m.URL), "https://") {
		return nil, invalidf("mount.url must be an https:// clone URL")
	}
	body["url"] = m.URL
	if m.Ref != "" {
		body["git_ref"] = m.Ref
	}
	if m.Depth != nil {
		if *m.Depth < 0 {
			return nil, invalidf("mount.depth must not be negative")
		}
		body["depth"] = *m.Depth
	}
	if m.RefreshSeconds != nil {
		if *m.RefreshSeconds < 0 {
			return nil, invalidf("mount.refreshSeconds must not be negative")
		}
		body["refresh_seconds"] = *m.RefreshSeconds
	}
	if (m.CredentialProvider == "") != (m.CredentialSecret == "") {
		return nil, invalidf("git credentials need both credentialProvider and credentialSecret")
	}
	if m.CredentialProvider != "" {
		body["credential_provider"] = m.CredentialProvider
		body["credential_secret"] = m.CredentialSecret
	}
	return body, nil
}

type StorageService struct {
	client  *Client
	Buckets *StorageBucketsService
	Mounts  *RuntimeMountsService
}

func newStorageService(c *Client) *StorageService {
	return &StorageService{client: c, Buckets: &StorageBucketsService{client: c}, Mounts: &RuntimeMountsService{client: c}}
}

type StorageBucketsService struct{ client *Client }
type RuntimeMountsService struct{ client *Client }

func unwrapBucket(data map[string]any) (*StorageBucket, error) {
	var out StorageBucket
	raw, ok := data["bucket"]
	if !ok {
		return &out, nil
	}
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
func unwrapMount(data map[string]any) (*RuntimeMount, error) {
	var out RuntimeMount
	raw, ok := data["attachment"]
	if !ok {
		return &out, nil
	}
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type CreateBucketOptions struct {
	ProjectID string
	Region    string
}

func (s *StorageBucketsService) Create(ctx context.Context, name string, options CreateBucketOptions, callOptions ...CallOption) (*StorageBucket, error) {
	if err := validateNonEmpty(name, "name"); err != nil {
		return nil, err
	}
	body := map[string]any{"name": name}
	if options.Region != "" {
		body["region"] = options.Region
	}
	if options.ProjectID != "" {
		body["project_id"] = options.ProjectID
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPost, agentsService, "buckets", jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapBucket(response)
}

type ConnectBucketOptions struct {
	ProjectID          string
	Provider           string
	Prefix             string
	Region             string
	Endpoint           string
	PathStyle          *bool
	AuthMode           string
	SecretProviderID   string
	AccessKeySecret    string
	SecretKeySecret    string
	SessionTokenSecret string
	RoleARN            string
	ExternalID         string
}

func (s *StorageBucketsService) Connect(ctx context.Context, name, bucket string, options ConnectBucketOptions, callOptions ...CallOption) (*StorageBucket, error) {
	if err := validateNonEmpty(name, "name"); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(bucket, "bucket"); err != nil {
		return nil, err
	}
	provider := firstNonEmpty(options.Provider, "s3")
	if provider != "s3" && provider != "s3_compatible" {
		return nil, invalidf("provider must be s3 or s3_compatible")
	}
	authMode := firstNonEmpty(options.AuthMode, "static")
	if authMode != "static" && authMode != "oidc" {
		return nil, invalidf("authMode must be static or oidc")
	}
	external := map[string]any{"provider": provider, "bucket": bucket, "auth_mode": authMode}
	if options.Prefix != "" {
		external["prefix"] = options.Prefix
	}
	if options.Region != "" {
		external["region"] = options.Region
	}
	if options.Endpoint != "" {
		if !strings.HasPrefix(strings.ToLower(options.Endpoint), "https://") {
			return nil, invalidf("endpoint must use https")
		}
		if provider == "s3" {
			return nil, invalidf("endpoint is for s3_compatible buckets only")
		}
		external["endpoint"] = options.Endpoint
	}
	if provider == "s3_compatible" && options.Endpoint == "" {
		return nil, invalidf("s3_compatible buckets need an https endpoint")
	}
	if authMode == "oidc" && provider != "s3" {
		return nil, invalidf("oidc auth is s3-only")
	}
	if options.Prefix != "" && (strings.HasPrefix(options.Prefix, "/") || strings.Contains("/"+options.Prefix+"/", "/../")) {
		return nil, invalidf("prefix must be a relative object prefix without leading slash or dot-dot segments")
	}
	if options.PathStyle != nil {
		external["path_style"] = *options.PathStyle
	}
	if authMode == "static" {
		if options.SecretProviderID == "" || options.AccessKeySecret == "" || options.SecretKeySecret == "" {
			return nil, invalidf("static auth requires secretProviderID, accessKeySecret, and secretKeySecret")
		}
		external["secret_provider_id"] = options.SecretProviderID
		external["access_key_secret"] = options.AccessKeySecret
		external["secret_key_secret"] = options.SecretKeySecret
		if options.SessionTokenSecret != "" {
			external["session_token_secret"] = options.SessionTokenSecret
		}
	} else {
		if options.RoleARN == "" || options.ExternalID == "" {
			return nil, invalidf("oidc auth requires roleARN and externalID")
		}
		external["role_arn"] = options.RoleARN
		external["external_id"] = options.ExternalID
	}
	body := map[string]any{"name": name, "external": external}
	if options.ProjectID != "" {
		body["project_id"] = options.ProjectID
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPost, agentsService, "buckets", jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapBucket(response)
}
func (s *StorageBucketsService) List(ctx context.Context, projectID string, options ...CallOption) (*StorageBucketList, error) {
	endpoint := "buckets"
	if projectID != "" {
		endpoint += "?project_id=" + url.QueryEscape(projectID)
	}
	var out StorageBucketList
	err := s.client.do(ctx, http.MethodGet, agentsService, endpoint, nil, &out, options...)
	if out.Total == 0 {
		out.Total = len(out.Buckets)
	}
	return &out, err
}
func (s *StorageBucketsService) Get(ctx context.Context, idOrName string, options ...CallOption) (*StorageBucket, error) {
	if err := validateNonEmpty(idOrName, "bucket"); err != nil {
		return nil, err
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodGet, agentsService, "buckets/"+url.PathEscape(idOrName), nil, &response, options...)
	if err != nil {
		return nil, err
	}
	return unwrapBucket(response)
}
func (s *StorageBucketsService) Verify(ctx context.Context, bucketID string, options ...CallOption) (*StorageBucket, error) {
	if err := validateNonEmpty(bucketID, "bucket_id"); err != nil {
		return nil, err
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPost, agentsService, "buckets/"+url.PathEscape(bucketID)+"/verify", nil, &response, options...)
	if err != nil {
		return nil, err
	}
	return unwrapBucket(response)
}
func (s *StorageBucketsService) Delete(ctx context.Context, bucketID string, options ...CallOption) (bool, error) {
	if err := validateNonEmpty(bucketID, "bucket_id"); err != nil {
		return false, err
	}
	var response struct {
		Deleted bool `json:"deleted"`
	}
	err := s.client.do(ctx, http.MethodDelete, agentsService, "buckets/"+url.PathEscape(bucketID), nil, &response, options...)
	if err != nil {
		return false, err
	}
	return response.Deleted, nil
}
func (s *RuntimeMountsService) Attach(ctx context.Context, runtimeID string, mount MountInput, options ...CallOption) (*RuntimeMount, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	body, err := mount.body()
	if err != nil {
		return nil, err
	}
	var response map[string]any
	err = s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/mounts", jsonBody{body}, &response, options...)
	if err != nil {
		return nil, err
	}
	return unwrapMount(response)
}
func (s *RuntimeMountsService) List(ctx context.Context, runtimeID string, options ...CallOption) (*RuntimeMountList, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out RuntimeMountList
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/mounts", nil, &out, options...)
	return &out, err
}
func (s *RuntimeMountsService) Detach(ctx context.Context, runtimeID, attachmentID string, options ...CallOption) (bool, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return false, err
	}
	if err := validateNonEmpty(attachmentID, "attachment_id"); err != nil {
		return false, err
	}
	var response struct {
		Detached bool `json:"detached"`
	}
	err := s.client.do(ctx, http.MethodDelete, agentsService, "runtime/"+runtimeID+"/mounts/"+url.PathEscape(attachmentID), nil, &response, options...)
	if err != nil {
		return false, err
	}
	return response.Detached, nil
}
