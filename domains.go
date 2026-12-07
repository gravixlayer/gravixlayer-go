package gravixlayer

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// domainsService is the collection root for the custom-domains API. Unlike
// most resources it does not live beneath /v1/agents: verification ownership
// is account-scoped, not runtime-scoped.
const domainsService = "v1/domains"

// DnsInstruction is one DNS record the tenant must configure — the exact
// name/value pair, presented verbatim because it exists to be copied into a
// DNS provider. Verification challenges are TXT records; route activation is
// a CNAME at the attached hostname.
type DnsInstruction struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DomainVerification is an ownership challenge and its lifecycle state:
// pending until proven, verified once the token is sighted at the
// authoritative nameservers, lapsed after seven consecutive days absent.
// Lapsed rows keep serving existing routes but admit no new attaches.
type DomainVerification struct {
	ID            string         `json:"id"`
	Domain        string         `json:"domain"`
	State         string         `json:"state"`
	Verification  DnsInstruction `json:"verification"`
	VerifiedAt    string         `json:"verified_at,omitempty"`
	LastCheckedAt string         `json:"last_checked_at,omitempty"`
	LastSeenAt    string         `json:"last_seen_at,omitempty"`
	CreatedAt     string         `json:"created_at,omitempty"`
}

// VerifyResult is the outcome of one verification attempt. The wire shape is
// the verification object flattened together with the completion fields, so
// the embedding is exact, not decorative: every DomainVerification field is
// populated in place.
//
// CheckError is present only when verification did not complete: a non-nil
// true means the authoritative check itself could not run (network failure,
// timeout, SERVFAIL) — retry rather than changing DNS, since RecordsSeen is
// empty because nothing was read. A non-nil false means the check completed
// and the token is genuinely absent — the DNS needs fixing.
type VerifyResult struct {
	DomainVerification
	Completed   bool     `json:"completed"`
	RecordsSeen []string `json:"records_seen,omitempty"`
	CheckError  *bool    `json:"check_error,omitempty"`
}

// RouteTarget describes what an attached hostname serves. Exactly one
// variant is populated; both empty means the row is unbound — the runtime it
// pointed at ended, and the certificate, the verification, and the row all
// persist for a re-point with no re-verification and no re-issuance.
type RouteTarget struct {
	Kind      string `json:"kind"`
	RuntimeID string `json:"runtime_id,omitempty"`
	Port      int    `json:"port,omitempty"`
	AgentID   string `json:"agent_id,omitempty"`
}

// DomainRoute binds one custom hostname to one re-pointable target. State
// moves attaching → pending_dns → active; unbound is a first-class resting
// state after runtime death, not a deletion in disguise. LastError carries
// the machine-readable cause whenever the row sits in error.
type DomainRoute struct {
	ID        string         `json:"id"`
	Hostname  string         `json:"hostname"`
	State     string         `json:"state"`
	Target    RouteTarget    `json:"target"`
	Region    string         `json:"region"`
	Dns       DnsInstruction `json:"dns"`
	LastError string         `json:"last_error,omitempty"`
	CreatedAt string         `json:"created_at,omitempty"`
}

// RouteTargetInput selects the attach or re-point target. Exactly one of the
// pairs must be set: RuntimeID+Port for a web service, or AgentID for an
// agent endpoint — enforced client-side before any HTTP call, because the
// wire contract rejects a body that carries both or neither.
type RouteTargetInput struct {
	RuntimeID string
	Port      int
	AgentID   string
}

func (t RouteTargetInput) body() (map[string]any, error) {
	hasRuntime := strings.TrimSpace(t.RuntimeID) != "" || t.Port != 0
	hasAgent := strings.TrimSpace(t.AgentID) != ""
	if hasRuntime == hasAgent {
		return nil, invalidf("exactly one target is required: RuntimeID+Port for a web service, or AgentID for an agent endpoint")
	}
	if hasRuntime {
		if strings.TrimSpace(t.RuntimeID) == "" {
			return nil, invalidf("RuntimeID is required with Port")
		}
		if t.Port < 1 || t.Port > 65535 {
			return nil, invalidf("target port must be between 1 and 65535, got %d", t.Port)
		}
		return map[string]any{"runtime_id": t.RuntimeID, "port": t.Port}, nil
	}
	return map[string]any{"agent_id": t.AgentID}, nil
}

// DomainWriteOptions carries the optional project scope accepted by attach
// and re-point. The project must belong to the caller's account — the server
// validates membership and refuses foreign or nonexistent ids identically.
type DomainWriteOptions struct {
	ProjectID string
}

// DomainsService verifies domain ownership and manages the routes that serve
// verified hostnames. Ownership is proven once per domain with a TXT record;
// any hostname at or beneath a verified domain can then be attached.
type DomainsService struct {
	client *Client
}

// Create opens a verification challenge for domain. The returned object
// carries the exact TXT record to configure in Verification: publish it at
// the domain's authoritative nameservers, then call Verify. Re-creating a
// challenge for the same domain answers the existing one — the token never
// rotates out from under a tenant mid-configuration.
func (s *DomainsService) Create(ctx context.Context, domain string, options ...CallOption) (*DomainVerification, error) {
	if err := validateNonEmpty(domain, "domain"); err != nil {
		return nil, err
	}
	var out DomainVerification
	err := s.client.do(ctx, http.MethodPost, domainsService, "", jsonBody{map[string]any{"domain": strings.TrimSpace(domain)}}, &out, options...)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// List returns the caller's domains and their verification state.
func (s *DomainsService) List(ctx context.Context, options ...CallOption) ([]DomainVerification, error) {
	var out struct {
		Domains []DomainVerification `json:"domains"`
	}
	err := s.client.do(ctx, http.MethodGet, domainsService, "", nil, &out, options...)
	if err != nil {
		return nil, err
	}
	return out.Domains, nil
}

// Get returns one verification with its DNS instructions.
func (s *DomainsService) Get(ctx context.Context, verificationID string, options ...CallOption) (*DomainVerification, error) {
	if err := validateNonEmpty(verificationID, "verificationID"); err != nil {
		return nil, err
	}
	var out DomainVerification
	err := s.client.do(ctx, http.MethodGet, domainsService, url.PathEscape(verificationID), nil, &out, options...)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Verify checks the authoritative nameservers for the challenge token. A
// completed result verifies the domain durably. An incomplete result is
// diagnostic, never a failure to retry blindly: inspect CheckError first —
// true means retry, false means fix the DNS — then RecordsSeen for the exact
// TXT records the authoritative servers answered.
func (s *DomainsService) Verify(ctx context.Context, verificationID string, options ...CallOption) (*VerifyResult, error) {
	if err := validateNonEmpty(verificationID, "verificationID"); err != nil {
		return nil, err
	}
	var out VerifyResult
	err := s.client.do(ctx, http.MethodPost, domainsService, url.PathEscape(verificationID)+"/verify", jsonBody{map[string]any{}}, &out, options...)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete withdraws a verification. Existing routes keep serving — ownership,
// once proven and attached, is not hostage to the challenge row — but no new
// attaches are admitted until ownership is proven again.
func (s *DomainsService) Delete(ctx context.Context, verificationID string, options ...CallOption) error {
	if err := validateNonEmpty(verificationID, "verificationID"); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodDelete, domainsService, url.PathEscape(verificationID), nil, nil, options...)
}

// Attach binds hostname — the verified domain itself or any name beneath it —
// to a web service or agent endpoint. The returned route carries its CNAME
// instructions in Dns; once the record is published, activation completes
// automatically and is reflected in the route state within seconds.
func (s *DomainsService) Attach(ctx context.Context, hostname string, target RouteTargetInput, write DomainWriteOptions, options ...CallOption) (*DomainRoute, error) {
	if err := validateNonEmpty(hostname, "hostname"); err != nil {
		return nil, err
	}
	targetBody, err := target.body()
	if err != nil {
		return nil, err
	}
	body := map[string]any{"hostname": strings.TrimSpace(hostname)}
	for k, v := range targetBody {
		body[k] = v
	}
	if write.ProjectID != "" {
		body["project_id"] = write.ProjectID
	}
	var out DomainRoute
	err = s.client.do(ctx, http.MethodPost, domainsService, "routes", jsonBody{body}, &out, options...)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListRoutes returns the caller's attached hostnames and their lifecycle
// state.
func (s *DomainsService) ListRoutes(ctx context.Context, options ...CallOption) ([]DomainRoute, error) {
	var out struct {
		Routes []DomainRoute `json:"routes"`
	}
	err := s.client.do(ctx, http.MethodGet, domainsService, "routes", nil, &out, options...)
	if err != nil {
		return nil, err
	}
	return out.Routes, nil
}

// GetRoute returns one route with its DNS instructions and lifecycle state.
func (s *DomainsService) GetRoute(ctx context.Context, routeID string, options ...CallOption) (*DomainRoute, error) {
	if err := validateNonEmpty(routeID, "routeID"); err != nil {
		return nil, err
	}
	var out DomainRoute
	err := s.client.do(ctx, http.MethodGet, domainsService, "routes/"+url.PathEscape(routeID), nil, &out, options...)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Repoint moves a route to a new target with no re-verification and no
// certificate re-issuance — the certificate follows the row, not the runtime.
// This is the canonical blue/green lever: deploy the replacement, re-point,
// and traffic moves in seconds.
func (s *DomainsService) Repoint(ctx context.Context, routeID string, target RouteTargetInput, write DomainWriteOptions, options ...CallOption) (*DomainRoute, error) {
	if err := validateNonEmpty(routeID, "routeID"); err != nil {
		return nil, err
	}
	targetBody, err := target.body()
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for k, v := range targetBody {
		body[k] = v
	}
	if write.ProjectID != "" {
		body["project_id"] = write.ProjectID
	}
	var out DomainRoute
	err = s.client.do(ctx, http.MethodPatch, domainsService, "routes/"+url.PathEscape(routeID), jsonBody{body}, &out, options...)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Detach tears down a route: the hostname stops serving and the row is
// retired. Reverse-order idempotent — a repeated detach converges rather
// than erroring.
func (s *DomainsService) Detach(ctx context.Context, routeID string, options ...CallOption) error {
	if err := validateNonEmpty(routeID, "routeID"); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodDelete, domainsService, "routes/"+url.PathEscape(routeID), nil, nil, options...)
}

// Refresh nudges a route whose DNS the tenant has just configured: the row
// re-enters pending_dns and activation is re-attempted immediately rather
// than on the periodic schedule, converging in seconds. It is also the
// recovery lever for rows in error — refresh re-enters the convergence path
// rather than requiring detach-and-reattach.
func (s *DomainsService) Refresh(ctx context.Context, routeID string, options ...CallOption) (*DomainRoute, error) {
	if err := validateNonEmpty(routeID, "routeID"); err != nil {
		return nil, err
	}
	var out DomainRoute
	err := s.client.do(ctx, http.MethodPost, domainsService, "routes/"+url.PathEscape(routeID)+"/refresh", jsonBody{map[string]any{}}, &out, options...)
	if err != nil {
		return nil, err
	}
	return &out, nil
}
