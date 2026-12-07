package gravixlayer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const identityServiceName = "v1/identity"
const networkPolicyServiceName = "v1/network-policies"

func scopedPath(path, projectID string) string {
	if projectID != "" {
		return path + "?project_id=" + url.QueryEscape(projectID)
	}
	return path
}
func listQuery(base string, limit, offset int, extra map[string]string) string {
	q := url.Values{}
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	q.Set("limit", strconv.Itoa(limit))
	q.Set("offset", strconv.Itoa(offset))
	for k, v := range extra {
		if v != "" {
			q.Set(k, v)
		}
	}
	return base + "?" + q.Encode()
}

// ---- secret providers ----

type SecretInfo struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	ValueSet  bool   `json:"value_set"`
	Masked    string `json:"masked"`
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}
type SecretProvider struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	ProviderType string       `json:"provider_type"`
	AccountID    string       `json:"account_id,omitempty"`
	ProjectID    string       `json:"project_id,omitempty"`
	IsActive     bool         `json:"is_active"`
	IsSystem     bool         `json:"is_system"`
	SecretCount  int          `json:"secret_count"`
	Secrets      []SecretInfo `json:"secrets"`
	CreatedAt    string       `json:"created_at,omitempty"`
	UpdatedAt    string       `json:"updated_at,omitempty"`
}
type SecretProviderList struct {
	Providers []SecretProvider `json:"providers"`
	Total     int              `json:"total"`
}
type SecretList struct {
	Secrets []SecretInfo `json:"secrets"`
}
type SecretInput struct {
	Key            string
	Value          string
	AllowedOrigins []string
}

type IdentityService struct {
	client      *Client
	Providers   *SecretProvidersService
	Collections *CollectionsService
}
type SecretProvidersService struct{ client *Client }

func unwrapProvider(data map[string]any) (*SecretProvider, error) {
	var out SecretProvider
	raw, ok := data["provider"]
	if !ok {
		return &out, nil
	}
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
func unwrapSecret(data map[string]any) (*SecretInfo, error) {
	var out SecretInfo
	raw, ok := data["secret"]
	if !ok {
		return &out, nil
	}
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type CreateProviderOptions struct {
	ProjectID    string
	ProviderType string
	Secrets      []SecretInput
}

func (s *SecretProvidersService) Create(ctx context.Context, name string, options CreateProviderOptions, callOptions ...CallOption) (*SecretProvider, error) {
	if err := validateNonEmpty(name, "name"); err != nil {
		return nil, err
	}
	body := map[string]any{"name": name, "provider_type": firstNonEmpty(options.ProviderType, "api_key")}
	if len(options.Secrets) > 0 {
		items := make([]map[string]any, len(options.Secrets))
		for i, secret := range options.Secrets {
			if err := validateNonEmpty(secret.Key, "secret.key"); err != nil {
				return nil, err
			}
			items[i] = map[string]any{"key": secret.Key, "value": secret.Value}
			if secret.AllowedOrigins != nil {
				items[i]["allowed_origins"] = secret.AllowedOrigins
			}
		}
		body["secrets"] = items
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPost, identityServiceName, scopedPath("providers", options.ProjectID), jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapProvider(response)
}

type ListProvidersOptions struct {
	ProjectID string
	Limit     int
	Offset    int
	Search    string
}

func (s *SecretProvidersService) List(ctx context.Context, options ListProvidersOptions, callOptions ...CallOption) (*SecretProviderList, error) {
	extra := map[string]string{"project_id": options.ProjectID, "search": options.Search}
	var out SecretProviderList
	err := s.client.do(ctx, http.MethodGet, identityServiceName, listQuery("providers", options.Limit, options.Offset, extra), nil, &out, callOptions...)
	if out.Total == 0 {
		out.Total = len(out.Providers)
	}
	return &out, err
}
func (s *SecretProvidersService) Get(ctx context.Context, providerID string, options ...CallOption) (*SecretProvider, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodGet, identityServiceName, "providers/"+url.PathEscape(providerID), nil, &response, options...)
	if err != nil {
		return nil, err
	}
	return unwrapProvider(response)
}

// ListByType lists the account's providers of one type — "oauth2", "oidc",
// or "api_key" — using the same paginated envelope as List.
func (s *SecretProvidersService) ListByType(ctx context.Context, providerType string, limit, offset int, options ...CallOption) (*SecretProviderList, error) {
	if err := validateNonEmpty(providerType, "provider_type"); err != nil {
		return nil, err
	}
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	path := "providers/by-type/" + url.PathEscape(providerType)
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out SecretProviderList
	err := s.client.do(ctx, http.MethodGet, identityServiceName, path, nil, &out, options...)
	if out.Total == 0 {
		out.Total = len(out.Providers)
	}
	return &out, err
}

// IdentityAPIKey is one API-key credential stored in a provider, in redacted
// form — the key material itself is never returned by the list endpoint.
type IdentityAPIKey struct {
	ID            string         `json:"id"`
	ProviderID    string         `json:"provider_id"`
	AccountID     string         `json:"account_id"`
	Accessor      string         `json:"accessor"`
	DisplayHint   string         `json:"display_hint"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Scopes        []string       `json:"scopes"`
	Metadata      map[string]any `json:"metadata"`
	ExpiresAt     string         `json:"expires_at"`
	MaxUses       int            `json:"max_uses"`
	UseCount      int            `json:"use_count"`
	LastUsedAt    string         `json:"last_used_at"`
	LastUsedIP    string         `json:"last_used_ip"`
	IsActive      bool           `json:"is_active"`
	RevokedAt     string         `json:"revoked_at"`
	RevokedReason string         `json:"revoked_reason"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

// IdentityAPIKeyList is one page of redacted API-key credentials.
type IdentityAPIKeyList struct {
	APIKeys []IdentityAPIKey `json:"api_keys"`
	Total   int              `json:"total"`
	Limit   int              `json:"limit"`
	Offset  int              `json:"offset"`
}

// ListAPIKeysOptions filters the API-key listing. Exactly one of ProviderID
// or ProjectID is required — the API rejects an unscoped call, and ProviderID
// wins when both are set.
type ListAPIKeysOptions struct {
	ProviderID     string
	ProjectID      string
	IncludeRevoked bool
	Limit          int
	Offset         int
}

// ListAPIKeys lists the redacted API-key credentials stored in a provider or
// project. Key material is never included — the listing carries metadata,
// usage counters, and revocation state.
func (s *SecretProvidersService) ListAPIKeys(ctx context.Context, options ListAPIKeysOptions, callOptions ...CallOption) (*IdentityAPIKeyList, error) {
	if options.ProviderID == "" && options.ProjectID == "" {
		return nil, invalidf("provider_id or project_id is required")
	}
	q := url.Values{}
	if options.ProviderID != "" {
		q.Set("provider_id", options.ProviderID)
	}
	if options.ProjectID != "" {
		q.Set("project_id", options.ProjectID)
	}
	if options.IncludeRevoked {
		q.Set("include_revoked", "true")
	}
	if options.Limit > 0 {
		q.Set("limit", strconv.Itoa(options.Limit))
	}
	if options.Offset > 0 {
		q.Set("offset", strconv.Itoa(options.Offset))
	}
	var out IdentityAPIKeyList
	err := s.client.do(ctx, http.MethodGet, identityServiceName, "api-keys?"+q.Encode(), nil, &out, callOptions...)
	return &out, err
}

type UpdateProviderOptions struct {
	ProjectID    string
	Name         string
	ProviderType string
	IsActive     *bool
}

func (s *SecretProvidersService) Update(ctx context.Context, providerID string, options UpdateProviderOptions, callOptions ...CallOption) (*SecretProvider, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	body := map[string]any{}
	if options.Name != "" {
		body["name"] = options.Name
	}
	if options.ProviderType != "" {
		body["provider_type"] = options.ProviderType
	}
	if options.IsActive != nil {
		body["is_active"] = *options.IsActive
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPatch, identityServiceName, scopedPath("providers/"+url.PathEscape(providerID), options.ProjectID), jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapProvider(response)
}
func (s *SecretProvidersService) Delete(ctx context.Context, providerID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodDelete, identityServiceName, scopedPath("providers/"+url.PathEscape(providerID), projectID), nil, &out, options...)
	return &out, err
}
func (s *SecretProvidersService) AddSecret(ctx context.Context, providerID, key, value string, allowedOrigins []string, projectID string, options ...CallOption) (*SecretInfo, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(key, "key"); err != nil {
		return nil, err
	}
	body := map[string]any{"key": key, "value": value}
	if allowedOrigins != nil {
		body["allowed_origins"] = allowedOrigins
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPost, identityServiceName, scopedPath("providers/"+url.PathEscape(providerID)+"/secrets", projectID), jsonBody{body}, &response, options...)
	if err != nil {
		return nil, err
	}
	return unwrapSecret(response)
}
func (s *SecretProvidersService) ListSecrets(ctx context.Context, providerID string, options ...CallOption) (*SecretList, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	var out SecretList
	err := s.client.do(ctx, http.MethodGet, identityServiceName, "providers/"+url.PathEscape(providerID)+"/secrets", nil, &out, options...)
	return &out, err
}

type UpdateSecretOptions struct {
	ProjectID      string
	Key            string
	Value          string
	AllowedOrigins []string
}

func (s *SecretProvidersService) UpdateSecret(ctx context.Context, providerID, secretID string, options UpdateSecretOptions, callOptions ...CallOption) (*SecretInfo, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(secretID, "secret_id"); err != nil {
		return nil, err
	}
	body := map[string]any{}
	if options.Key != "" {
		body["key"] = options.Key
	}
	if options.Value != "" {
		body["value"] = options.Value
	}
	if options.AllowedOrigins != nil {
		body["allowed_origins"] = options.AllowedOrigins
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPatch, identityServiceName, scopedPath("providers/"+url.PathEscape(providerID)+"/secrets/"+url.PathEscape(secretID), options.ProjectID), jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapSecret(response)
}
func (s *SecretProvidersService) DeleteSecret(ctx context.Context, providerID, secretID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(secretID, "secret_id"); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodDelete, identityServiceName, scopedPath("providers/"+url.PathEscape(providerID)+"/secrets/"+url.PathEscape(secretID), projectID), nil, &out, options...)
	return &out, err
}
func (s *SecretProvidersService) Attach(ctx context.Context, providerID, runtimeID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodPost, identityServiceName, scopedPath("providers/"+url.PathEscape(providerID)+"/attach", projectID), jsonBody{map[string]any{"runtime_id": runtimeID}}, &out, options...)
	return &out, err
}
func (s *SecretProvidersService) Detach(ctx context.Context, providerID, runtimeID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(providerID, "provider_id"); err != nil {
		return nil, err
	}
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodDelete, identityServiceName, scopedPath("providers/"+url.PathEscape(providerID)+"/attach/"+runtimeID, projectID), nil, &out, options...)
	return &out, err
}
func (s *SecretProvidersService) ListForRuntime(ctx context.Context, runtimeID string, options ...CallOption) (*SecretProviderList, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out SecretProviderList
	err := s.client.do(ctx, http.MethodGet, identityServiceName, "runtimes/"+runtimeID+"/providers", nil, &out, options...)
	if out.Total == 0 {
		out.Total = len(out.Providers)
	}
	return &out, err
}

// ---- network policies ----

type NetworkPolicyRule struct {
	ID          string `json:"id"`
	PolicyID    string `json:"policy_id"`
	Destination string `json:"destination"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	AccountID   string `json:"account_id,omitempty"`
	Description string `json:"description,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}
type NetworkPolicy struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	EgressMode  string              `json:"egress_mode"`
	AccountID   string              `json:"account_id,omitempty"`
	ProjectID   string              `json:"project_id,omitempty"`
	Description string              `json:"description,omitempty"`
	IsDefault   bool                `json:"is_default"`
	IsSystem    bool                `json:"is_system"`
	IsActive    bool                `json:"is_active"`
	RuleCount   int                 `json:"rule_count"`
	CreatedAt   string              `json:"created_at,omitempty"`
	UpdatedAt   string              `json:"updated_at,omitempty"`
	Rules       []NetworkPolicyRule `json:"rules,omitempty"`
}
type NetworkPolicyList struct {
	Policies []NetworkPolicy `json:"policies"`
	Total    int             `json:"total"`
}
type NetworkPolicyRuleList struct {
	Rules []NetworkPolicyRule `json:"rules"`
}
type NetworkPoliciesService struct{ client *Client }

func unwrapPolicy(data map[string]any) (*NetworkPolicy, error) {
	var out NetworkPolicy
	raw, ok := data["policy"]
	if !ok {
		return &out, nil
	}
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
func unwrapRule(data map[string]any) (*NetworkPolicyRule, error) {
	var out NetworkPolicyRule
	raw, ok := data["rule"]
	if !ok {
		return &out, nil
	}
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type CreateNetworkPolicyOptions struct {
	ProjectID   string
	EgressMode  string
	Description string
	IsDefault   *bool
	Rules       []NetworkPolicyRuleInput
}
type NetworkPolicyRuleInput struct {
	Destination string
	Port        int
	Protocol    string
	Description string
}

func (s *NetworkPoliciesService) Create(ctx context.Context, name string, options CreateNetworkPolicyOptions, callOptions ...CallOption) (*NetworkPolicy, error) {
	if err := validateNonEmpty(name, "name"); err != nil {
		return nil, err
	}
	mode := firstNonEmpty(options.EgressMode, "allowlist")
	if mode != "deny_all" && mode != "allow_all" && mode != "allowlist" && mode != "denylist" {
		return nil, invalidf("egressMode must be deny_all, allow_all, allowlist, or denylist")
	}
	for _, rule := range options.Rules {
		if strings.TrimSpace(rule.Destination) == "" {
			return nil, invalidf("rule.destination must not be empty")
		}
		if rule.Port < 0 || rule.Port > 65535 {
			return nil, invalidf("rule port must be between 0 and 65535")
		}
		protocol := firstNonEmpty(strings.ToLower(rule.Protocol), "tcp")
		if protocol != "tcp" && protocol != "udp" && protocol != "any" {
			return nil, invalidf("protocol must be tcp, udp, or any")
		}
	}
	body := map[string]any{"name": name, "egress_mode": mode, "is_default": false}
	if options.IsDefault != nil {
		body["is_default"] = *options.IsDefault
	}
	if options.Description != "" {
		body["description"] = options.Description
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPost, networkPolicyServiceName, scopedPath("", options.ProjectID), jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	policy, err := unwrapPolicy(response)
	if err != nil {
		return nil, err
	}
	if len(options.Rules) == 0 {
		return policy, nil
	}
	added := make([]NetworkPolicyRule, 0, len(options.Rules))
	for _, input := range options.Rules {
		rule, err := s.AddRule(ctx, policy.ID, input.Destination, AddRuleOptions{Port: input.Port, Protocol: input.Protocol, Description: input.Description, ProjectID: options.ProjectID}, callOptions...)
		if err != nil {
			// The create is transactional at the SDK boundary: never leave a
			// half-configured policy behind when one of its rules is rejected.
			_, rollbackErr := s.Delete(ctx, policy.ID, options.ProjectID, callOptions...)
			if rollbackErr != nil {
				return nil, invalidf("adding rules failed and policy %s could not be rolled back: %v", policy.ID, err)
			}
			return nil, err
		}
		added = append(added, *rule)
	}
	policy.Rules = added
	policy.RuleCount = len(added)
	return policy, nil
}

type ListNetworkPoliciesOptions struct {
	ProjectID string
	Limit     int
	Offset    int
	Search    string
}

func (s *NetworkPoliciesService) List(ctx context.Context, options ListNetworkPoliciesOptions, callOptions ...CallOption) (*NetworkPolicyList, error) {
	if options.Limit < 0 || options.Limit > 100 {
		return nil, invalidf("limit must be between 1 and 100")
	}
	if options.Offset < 0 {
		return nil, invalidf("offset must be non-negative")
	}
	extra := map[string]string{"project_id": options.ProjectID, "search": options.Search}
	var out NetworkPolicyList
	err := s.client.do(ctx, http.MethodGet, networkPolicyServiceName, listQuery("", options.Limit, options.Offset, extra), nil, &out, callOptions...)
	if out.Total == 0 {
		out.Total = len(out.Policies)
	}
	return &out, err
}
func (s *NetworkPoliciesService) Get(ctx context.Context, policyID string, includeRules bool, options ...CallOption) (*NetworkPolicy, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodGet, networkPolicyServiceName, url.PathEscape(policyID), nil, &response, options...)
	if err != nil {
		return nil, err
	}
	policy, err := unwrapPolicy(response)
	if err != nil || !includeRules {
		return policy, err
	}
	rules, err := s.ListRules(ctx, policyID, options...)
	if err != nil {
		return nil, err
	}
	policy.Rules = rules.Rules
	policy.RuleCount = len(rules.Rules)
	return policy, nil
}

type UpdateNetworkPolicyOptions struct {
	ProjectID   string
	Name        string
	EgressMode  string
	Description string
	IsDefault   *bool
	IsActive    *bool
}

func (s *NetworkPoliciesService) Update(ctx context.Context, policyID string, options UpdateNetworkPolicyOptions, callOptions ...CallOption) (*NetworkPolicy, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	body := map[string]any{}
	if options.Name != "" {
		body["name"] = options.Name
	}
	if options.EgressMode != "" {
		if options.EgressMode != "deny_all" && options.EgressMode != "allow_all" && options.EgressMode != "allowlist" && options.EgressMode != "denylist" {
			return nil, invalidf("egressMode must be deny_all, allow_all, allowlist, or denylist")
		}
		body["egress_mode"] = options.EgressMode
	}
	if options.Description != "" {
		body["description"] = options.Description
	}
	if options.IsDefault != nil {
		body["is_default"] = *options.IsDefault
	}
	if options.IsActive != nil {
		body["is_active"] = *options.IsActive
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPatch, networkPolicyServiceName, scopedPath(url.PathEscape(policyID), options.ProjectID), jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapPolicy(response)
}
func (s *NetworkPoliciesService) Delete(ctx context.Context, policyID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodDelete, networkPolicyServiceName, scopedPath(url.PathEscape(policyID), projectID), nil, &out, options...)
	return &out, err
}

type AddRuleOptions struct {
	Port        int
	Protocol    string
	Description string
	ProjectID   string
}

func (s *NetworkPoliciesService) AddRule(ctx context.Context, policyID, destination string, options AddRuleOptions, callOptions ...CallOption) (*NetworkPolicyRule, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(destination, "destination"); err != nil {
		return nil, err
	}
	if options.Port < 0 || options.Port > 65535 {
		return nil, invalidf("rule port must be between 0 and 65535")
	}
	protocol := firstNonEmpty(strings.ToLower(options.Protocol), "tcp")
	if protocol != "tcp" && protocol != "udp" && protocol != "any" {
		return nil, invalidf("protocol must be tcp, udp, or any")
	}
	body := map[string]any{"destination": destination, "port": options.Port, "protocol": protocol}
	if options.Description != "" {
		body["description"] = options.Description
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPost, networkPolicyServiceName, scopedPath(url.PathEscape(policyID)+"/rules", options.ProjectID), jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapRule(response)
}
func (s *NetworkPoliciesService) ListRules(ctx context.Context, policyID string, options ...CallOption) (*NetworkPolicyRuleList, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	var out NetworkPolicyRuleList
	err := s.client.do(ctx, http.MethodGet, networkPolicyServiceName, url.PathEscape(policyID)+"/rules", nil, &out, options...)
	return &out, err
}

type UpdateRuleOptions struct {
	ProjectID   string
	Destination string
	Port        *int
	Protocol    string
	Description string
}

func (s *NetworkPoliciesService) UpdateRule(ctx context.Context, policyID, ruleID string, options UpdateRuleOptions, callOptions ...CallOption) (*NetworkPolicyRule, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(ruleID, "rule_id"); err != nil {
		return nil, err
	}
	if options.Port != nil && (*options.Port < 0 || *options.Port > 65535) {
		return nil, invalidf("rule port must be between 0 and 65535")
	}
	if options.Protocol != "" {
		protocol := strings.ToLower(options.Protocol)
		if protocol != "tcp" && protocol != "udp" && protocol != "any" {
			return nil, invalidf("protocol must be tcp, udp, or any")
		}
		options.Protocol = protocol
	}
	body := map[string]any{}
	if options.Destination != "" {
		body["destination"] = options.Destination
	}
	if options.Port != nil {
		body["port"] = *options.Port
	}
	if options.Protocol != "" {
		body["protocol"] = options.Protocol
	}
	if options.Description != "" {
		body["description"] = options.Description
	}
	var response map[string]any
	err := s.client.do(ctx, http.MethodPatch, networkPolicyServiceName, scopedPath(url.PathEscape(policyID)+"/rules/"+url.PathEscape(ruleID), options.ProjectID), jsonBody{body}, &response, callOptions...)
	if err != nil {
		return nil, err
	}
	return unwrapRule(response)
}
func (s *NetworkPoliciesService) DeleteRule(ctx context.Context, policyID, ruleID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(ruleID, "rule_id"); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodDelete, networkPolicyServiceName, scopedPath(url.PathEscape(policyID)+"/rules/"+url.PathEscape(ruleID), projectID), nil, &out, options...)
	return &out, err
}
func (s *NetworkPoliciesService) Attach(ctx context.Context, policyID, runtimeID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodPost, networkPolicyServiceName, scopedPath(url.PathEscape(policyID)+"/attach", projectID), jsonBody{map[string]any{"runtime_id": runtimeID}}, &out, options...)
	return &out, err
}
func (s *NetworkPoliciesService) Detach(ctx context.Context, policyID, runtimeID, projectID string, options ...CallOption) (*SuccessResponse, error) {
	if err := validateNonEmpty(policyID, "policy_id"); err != nil {
		return nil, err
	}
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out SuccessResponse
	err := s.client.do(ctx, http.MethodDelete, networkPolicyServiceName, scopedPath(url.PathEscape(policyID)+"/attach/"+runtimeID, projectID), nil, &out, options...)
	return &out, err
}
func (s *NetworkPoliciesService) ListForRuntime(ctx context.Context, runtimeID string, includeSystem bool, options ...CallOption) (*NetworkPolicyList, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out NetworkPolicyList
	err := s.client.do(ctx, http.MethodGet, networkPolicyServiceName, "runtimes/"+runtimeID, nil, &out, options...)
	if !includeSystem {
		filtered := out.Policies[:0]
		for _, policy := range out.Policies {
			if !isSystemDefaultPolicy(policy) {
				filtered = append(filtered, policy)
			}
		}
		out.Policies = filtered
	}
	out.Total = len(out.Policies)
	return &out, err
}

func isSystemDefaultPolicy(policy NetworkPolicy) bool {
	return (policy.IsSystem && policy.IsDefault) || policy.Name == "System Default"
}

// ---- credential collections ----

// CollectionsService mints and manages one-time credential-collection
// links — the human-onboarding half of the vault. The collected values
// land in a provider without ever crossing the agent's context.
type CollectionsService struct{ client *Client }

// CreateCollectionOptions scopes a collection mint.
type CreateCollectionOptions struct {
	AllowedOrigins []string
	RuntimeID      string
	TtlMS          int64
	ProjectID      string
}

// Create mints a one-time collection link. The response carries "token"
// exactly once — the raw bearer is never stored server-side.
func (s *CollectionsService) Create(ctx context.Context, name string, keys []string, options CreateCollectionOptions, callOptions ...CallOption) (map[string]any, error) {
	body := map[string]any{"name": name, "keys": keys}
	if len(options.AllowedOrigins) > 0 {
		body["allowed_origins"] = options.AllowedOrigins
	}
	if options.RuntimeID != "" {
		body["runtime_id"] = options.RuntimeID
	}
	if options.TtlMS > 0 {
		body["ttl_ms"] = options.TtlMS
	}
	if options.ProjectID != "" {
		body["project_id"] = options.ProjectID
	}
	var out map[string]any
	err := s.client.do(ctx, http.MethodPost, identityServiceName, "collections", jsonBody{body}, &out, callOptions...)
	return out, err
}

// List returns collection sessions — metadata only, never tokens.
func (s *CollectionsService) List(ctx context.Context, callOptions ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.client.do(ctx, http.MethodGet, identityServiceName, "collections", nil, &out, callOptions...)
	return out, err
}

// Get returns one collection session's status.
func (s *CollectionsService) Get(ctx context.Context, id string, callOptions ...CallOption) (map[string]any, error) {
	var out map[string]any
	err := s.client.do(ctx, http.MethodGet, identityServiceName, "collections/"+id, nil, &out, callOptions...)
	return out, err
}

// Revoke revokes a pending collection link.
func (s *CollectionsService) Revoke(ctx context.Context, id string, callOptions ...CallOption) error {
	var out map[string]any
	return s.client.do(ctx, http.MethodDelete, identityServiceName, "collections/"+id, nil, &out, callOptions...)
}
