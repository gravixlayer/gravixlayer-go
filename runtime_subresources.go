package gravixlayer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ---- PTY ----

type PtySession struct {
	SessionID  string   `json:"session_id"`
	RuntimeID  string   `json:"runtime_id"`
	PID        int      `json:"pid"`
	Shell      string   `json:"shell"`
	Args       []string `json:"args"`
	WorkingDir string   `json:"working_dir"`
	Cols       int      `json:"cols"`
	Rows       int      `json:"rows"`
	Status     string   `json:"status"`
	ExitCode   int      `json:"exit_code"`
	CreatedAt  string   `json:"created_at,omitempty"`
}
type PtyInputResponse struct {
	Success      bool `json:"success"`
	BytesWritten int  `json:"bytes_written"`
}
type CreatePtyOptions struct {
	Shell       string
	Args        []string
	WorkingDir  string
	Environment map[string]string
	Cols        int
	Rows        int
	User        string
}
type PtyEvent struct {
	Type     string
	Data     []byte
	ExitCode int
	Status   string
	Message  string
}
type RuntimePTYService struct{ client *Client }

func (s *RuntimePTYService) Create(ctx context.Context, runtimeID string, options CreatePtyOptions, callOptions ...CallOption) (*PtySession, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if options.Cols < 0 {
		return nil, invalidf("cols must be a positive integer")
	}
	if options.Rows < 0 {
		return nil, invalidf("rows must be a positive integer")
	}
	body := map[string]any{}
	if options.Shell != "" {
		body["shell"] = options.Shell
	}
	if options.Cols != 0 {
		if options.Cols < 1 {
			return nil, invalidf("cols must be a positive integer")
		}
		body["cols"] = options.Cols
	}
	if options.Rows != 0 {
		if options.Rows < 1 {
			return nil, invalidf("rows must be a positive integer")
		}
		body["rows"] = options.Rows
	}
	if options.Args != nil {
		body["args"] = options.Args
	}
	if options.WorkingDir != "" {
		body["working_dir"] = options.WorkingDir
	}
	if options.Environment != nil {
		body["environment"] = options.Environment
	}
	if options.User != "" {
		body["user"] = options.User
	}
	var out PtySession
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/pty", jsonBody{body}, &out, callOptions...)
	return &out, err
}
func (s *RuntimePTYService) List(ctx context.Context, runtimeID string, options ...CallOption) ([]PtySession, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var response struct {
		Sessions []PtySession `json:"sessions"`
	}
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/pty", nil, &response, options...)
	return response.Sessions, err
}
func (s *RuntimePTYService) Get(ctx context.Context, runtimeID, sessionID string, options ...CallOption) (*PtySession, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(sessionID, "session_id"); err != nil {
		return nil, err
	}
	var out PtySession
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/pty/"+url.PathEscape(sessionID), nil, &out, options...)
	return &out, err
}
func (s *RuntimePTYService) SendInput(ctx context.Context, runtimeID, sessionID string, data []byte, options ...CallOption) (*PtyInputResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(sessionID, "session_id"); err != nil {
		return nil, err
	}
	body := map[string]any{"data_base64": base64.StdEncoding.EncodeToString(data)}
	var out PtyInputResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/pty/"+url.PathEscape(sessionID)+"/input", jsonBody{body}, &out, options...)
	return &out, err
}
func (s *RuntimePTYService) SendText(ctx context.Context, runtimeID, sessionID, data string, options ...CallOption) (*PtyInputResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(sessionID, "session_id"); err != nil {
		return nil, err
	}
	var out PtyInputResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/pty/"+url.PathEscape(sessionID)+"/input", jsonBody{map[string]any{"data": data}}, &out, options...)
	return &out, err
}
func (s *RuntimePTYService) Resize(ctx context.Context, runtimeID, sessionID string, cols, rows int, options ...CallOption) (bool, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return false, err
	}
	if cols <= 0 || rows <= 0 {
		return false, invalidf("cols and rows must be positive")
	}
	var out struct {
		Success *bool `json:"success"`
	}
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/pty/"+url.PathEscape(sessionID)+"/resize", jsonBody{map[string]any{"cols": cols, "rows": rows}}, &out, options...)
	return err == nil && (out.Success == nil || *out.Success), err
}
func (s *RuntimePTYService) Signal(ctx context.Context, runtimeID, sessionID, signal string, options ...CallOption) (bool, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return false, err
	}
	if signal == "" {
		return false, invalidf("signal must not be empty")
	}
	var out struct {
		Success *bool `json:"success"`
	}
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/pty/"+url.PathEscape(sessionID)+"/signal", jsonBody{map[string]any{"signal": signal}}, &out, options...)
	return err == nil && (out.Success == nil || *out.Success), err
}
func (s *RuntimePTYService) Kill(ctx context.Context, runtimeID, sessionID string, options ...CallOption) (bool, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return false, err
	}
	err := s.client.do(ctx, http.MethodDelete, agentsService, "runtime/"+runtimeID+"/pty/"+url.PathEscape(sessionID), nil, nil, options...)
	return err == nil, err
}

type PtyStream struct {
	body     io.Closer
	decoder  *SSEDecoder
	finished bool
}

func (s *PtyStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	return s.body.Close()
}
func (s *PtyStream) Recv() (*PtyEvent, error) {
	if s.finished {
		return nil, io.EOF
	}
	for {
		raw, err := s.decoder.Next()
		if err != nil {
			return nil, err
		}
		var wire struct {
			Type     string `json:"type"`
			Data     string `json:"data"`
			ExitCode int    `json:"exit_code"`
			Status   string `json:"status"`
			Message  string `json:"message"`
		}
		if json.Unmarshal([]byte(raw.Data), &wire) != nil {
			continue
		}
		event := &PtyEvent{Type: wire.Type, ExitCode: wire.ExitCode, Status: wire.Status, Message: wire.Message}
		if wire.Type == "data" {
			event.Data, _ = base64.StdEncoding.DecodeString(wire.Data)
		}
		if wire.Type == "exit" || wire.Type == "error" {
			s.finished = true
		}
		return event, nil
	}
}
func (s *RuntimePTYService) Stream(ctx context.Context, runtimeID, sessionID string, options ...CallOption) (*PtyStream, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(sessionID, "session_id"); err != nil {
		return nil, err
	}
	resp, err := s.client.stream(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/pty/"+url.PathEscape(sessionID)+"/stream", nil, options...)
	if err != nil {
		return nil, err
	}
	return &PtyStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}

// ---- Git ----

type GitOperationResult struct {
	Success  bool   `json:"success"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Error    string `json:"error"`
}
type RuntimeGitService struct{ client *Client }

func validateGitRepo(repo string) error {
	return validateRemotePath(repo)
}

func (s *RuntimeGitService) op(ctx context.Context, runtimeID, op string, body map[string]any, options ...CallOption) (*GitOperationResult, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var out GitOperationResult
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/git/"+op, jsonBody{body}, &out, options...)
	return &out, err
}

type GitCloneOptions struct {
	Branch         string
	Depth          int
	AuthToken      string
	TimeoutSeconds int
}

func (s *RuntimeGitService) Clone(ctx context.Context, runtimeID, url, path string, options GitCloneOptions, callOptions ...CallOption) (*GitOperationResult, error) {
	if err := validateNonEmpty(url, "url"); err != nil {
		return nil, err
	}
	if err := validateRemotePath(path); err != nil {
		return nil, err
	}
	body := map[string]any{"url": url, "path": path}
	if options.Branch != "" {
		body["branch"] = options.Branch
	}
	if options.Depth > 0 {
		body["depth"] = options.Depth
	}
	if options.AuthToken != "" {
		body["auth_token"] = options.AuthToken
	}
	if options.TimeoutSeconds > 0 {
		body["timeout_seconds"] = options.TimeoutSeconds
	}
	return s.op(ctx, runtimeID, "clone", body, callOptions...)
}
func (s *RuntimeGitService) Status(ctx context.Context, runtimeID, repo string, options ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	return s.op(ctx, runtimeID, "status", map[string]any{"repository_path": repo}, options...)
}
func (s *RuntimeGitService) BranchList(ctx context.Context, runtimeID, repo, scope string, options ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	if scope == "" {
		scope = "local"
	}
	if scope != "local" && scope != "remote" && scope != "all" {
		return nil, invalidf("branch scope must be local, remote, or all")
	}
	return s.op(ctx, runtimeID, "branches", map[string]any{"repository_path": repo, "scope": scope}, options...)
}
func (s *RuntimeGitService) Checkout(ctx context.Context, runtimeID, repo, ref string, options ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(ref, "ref"); err != nil {
		return nil, err
	}
	return s.op(ctx, runtimeID, "checkout", map[string]any{"repository_path": repo, "ref_name": ref}, options...)
}

type GitFetchOptions struct {
	Remote         string
	Branch         string
	AuthToken      string
	TimeoutSeconds int
}

func gitFetchBody(repo string, o GitFetchOptions) map[string]any {
	body := map[string]any{"repository_path": repo}
	if o.Remote != "" {
		body["remote"] = o.Remote
	}
	if o.Branch != "" {
		body["branch"] = o.Branch
	}
	if o.AuthToken != "" {
		body["auth_token"] = o.AuthToken
	}
	if o.TimeoutSeconds > 0 {
		body["timeout_seconds"] = o.TimeoutSeconds
	}
	return body
}
func (s *RuntimeGitService) Pull(ctx context.Context, runtimeID, repo string, options GitFetchOptions, callOptions ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	return s.op(ctx, runtimeID, "pull", gitFetchBody(repo, options), callOptions...)
}
func (s *RuntimeGitService) Fetch(ctx context.Context, runtimeID, repo string, options GitFetchOptions, callOptions ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	return s.op(ctx, runtimeID, "fetch", gitFetchBody(repo, options), callOptions...)
}

type GitPushOptions struct {
	Remote         string
	Refspec        string
	Username       string
	Password       string
	AuthToken      string
	TimeoutSeconds int
}

func (s *RuntimeGitService) Push(ctx context.Context, runtimeID, repo string, options GitPushOptions, callOptions ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	body := map[string]any{"repository_path": repo}
	if options.Remote != "" {
		body["remote"] = options.Remote
	}
	if options.Refspec != "" {
		body["refspec"] = options.Refspec
	}
	if options.Username != "" {
		body["username"] = options.Username
	}
	if options.Password != "" {
		body["password"] = options.Password
	}
	if options.AuthToken != "" {
		body["auth_token"] = options.AuthToken
	}
	if options.TimeoutSeconds > 0 {
		body["timeout_seconds"] = options.TimeoutSeconds
	}
	return s.op(ctx, runtimeID, "push", body, callOptions...)
}
func (s *RuntimeGitService) Add(ctx context.Context, runtimeID, repo string, paths []string, options ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	body := map[string]any{"repository_path": repo}
	if paths != nil {
		body["paths"] = paths
	}
	return s.op(ctx, runtimeID, "add", body, options...)
}

type GitCommitOptions struct {
	AuthorName  string
	AuthorEmail string
	AllowEmpty  bool
}

func (s *RuntimeGitService) Commit(ctx context.Context, runtimeID, repo, message string, options GitCommitOptions, callOptions ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(message, "message"); err != nil {
		return nil, err
	}
	body := map[string]any{"repository_path": repo, "message": message}
	if options.AuthorName != "" {
		body["author_name"] = options.AuthorName
	}
	if options.AuthorEmail != "" {
		body["author_email"] = options.AuthorEmail
	}
	if options.AllowEmpty {
		body["allow_empty"] = true
	}
	return s.op(ctx, runtimeID, "commit", body, callOptions...)
}
func (s *RuntimeGitService) CreateBranch(ctx context.Context, runtimeID, repo, branch, startPoint string, options ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(branch, "branch_name"); err != nil {
		return nil, err
	}
	body := map[string]any{"repository_path": repo, "branch_name": branch}
	if startPoint != "" {
		body["start_point"] = startPoint
	}
	return s.op(ctx, runtimeID, "branch/create", body, options...)
}
func (s *RuntimeGitService) DeleteBranch(ctx context.Context, runtimeID, repo, branch string, force bool, options ...CallOption) (*GitOperationResult, error) {
	if err := validateGitRepo(repo); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(branch, "branch_name"); err != nil {
		return nil, err
	}
	return s.op(ctx, runtimeID, "branch/delete", map[string]any{"repository_path": repo, "branch_name": branch, "force": force}, options...)
}

// ---- published services ----

type RuntimeWebService struct {
	RuntimeID  string `json:"runtime_id"`
	Port       int    `json:"port"`
	URL        string `json:"url"`
	WebURL     string `json:"web_url"`
	BrowserURL string `json:"browser_url"`
	ServiceURL string `json:"service_url"`
	ExpiresAt  string `json:"expires_at"`
	IsPublic   bool   `json:"is_public"`
	Token      string `json:"token,omitempty"`
	Subdomain  string `json:"subdomain,omitempty"`
}
type RuntimeServicesService struct{ client *Client }
type PublishOptions struct {
	ExpiresInSeconds int
	IsPublic         bool
	RotateToken      bool
}

func (s *RuntimeServicesService) Publish(ctx context.Context, runtimeID string, port int, options PublishOptions, callOptions ...CallOption) (*RuntimeWebService, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validatePort(port); err != nil {
		return nil, err
	}
	// Zero means the service never expires — the server reads absent and
	// zero identically, so the Go zero value needs no translation.
	body := map[string]any{"port": port, "expires_in_seconds": options.ExpiresInSeconds, "is_public": options.IsPublic, "rotate_token": options.RotateToken}
	var out RuntimeWebService
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/services", jsonBody{body}, &out, callOptions...)
	if out.ServiceURL != "" && !strings.HasSuffix(out.ServiceURL, "/") {
		out.ServiceURL += "/"
	}
	return &out, err
}
func (s *RuntimeServicesService) List(ctx context.Context, runtimeID string, options ...CallOption) ([]RuntimeWebService, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	var response struct {
		Services []RuntimeWebService `json:"services"`
	}
	err := s.client.do(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/services", nil, &response, options...)
	return response.Services, err
}
func (s *RuntimeServicesService) Revoke(ctx context.Context, runtimeID string, port int, options ...CallOption) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	if err := validatePort(port); err != nil {
		return err
	}
	return s.client.do(ctx, http.MethodDelete, agentsService, fmt.Sprintf("runtime/%s/services/%d", runtimeID, port), nil, nil, options...)
}

// ServiceHandle is a bound HTTP client for one published service. It attaches
// the service token automatically and deliberately does not attach the
// control-plane API key.
type ServiceHandle struct {
	Service RuntimeWebService
	client  *http.Client
	origin  string
}

func (s *RuntimeServicesService) Connect(ctx context.Context, runtimeID string, port int, options PublishOptions, callOptions ...CallOption) (*ServiceHandle, error) {
	svc, err := s.Publish(ctx, runtimeID, port, options, callOptions...)
	if err != nil {
		return nil, err
	}
	serviceClient := *s.client.httpClient
	h := &ServiceHandle{Service: *svc, client: &serviceClient}
	if u, err := url.Parse(svc.ServiceURL); err == nil {
		h.origin = u.Scheme + "://" + u.Host
	}
	userRedirect := serviceClient.CheckRedirect
	serviceClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if userRedirect != nil {
			if err := userRedirect(req, via); err != nil {
				return err
			}
		}
		if len(via) >= 10 {
			return invalidf("service redirect limit exceeded")
		}
		if h.origin != "" && !strings.EqualFold(req.URL.Scheme+"://"+req.URL.Host, h.origin) {
			// Do not follow a private-service redirect to another origin: net/http
			// would otherwise copy the custom token header and disclose it.
			return http.ErrUseLastResponse
		}
		return nil
	}
	return h, nil
}

// Request sends one request to a path on the service's own origin. Error
// statuses are returned to the caller because services speak their own
// protocols. The private-service token is never attached to another origin.
func (h *ServiceHandle) Request(ctx context.Context, method, path string, body io.Reader, headers http.Header) (*http.Response, error) {
	if h == nil || h.client == nil {
		return nil, invalidf("nil service handle")
	}
	if ctx == nil {
		return nil, invalidf("context must not be nil")
	}
	base := h.Service.ServiceURL
	if base == "" {
		base = h.Service.URL
	}
	if base == "" {
		return nil, invalidf("published service has no URL")
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, invalidf("invalid service URL: %v", err)
	}
	rel := strings.TrimLeft(path, "/")
	ref, err := url.Parse(rel)
	if err != nil {
		return nil, invalidf("invalid service path: %v", err)
	}
	target := u.ResolveReference(ref)
	if !strings.EqualFold(target.Scheme+"://"+target.Host, u.Scheme+"://"+u.Host) {
		return nil, invalidf("path must stay on the service's origin")
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, invalidf("invalid service request: %v", err)
	}
	// Published-service calls use the same 60-second default as the reference
	// clients. A shorter caller deadline still wins through context propagation.
	requestCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	req = req.WithContext(requestCtx)
	for name, values := range headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	if h.Service.Token != "" && !h.Service.IsPublic {
		req.Header.Set("X-Gravix-Web-Service-Token", h.Service.Token)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		cancel()
		return nil, connectionError(err)
	}
	resp.Body = &cancelFuncReadCloser{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelFuncReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (r *cancelFuncReadCloser) Close() error {
	err := r.ReadCloser.Close()
	r.cancel()
	return err
}

// Do preserves the low-level http.Client-like escape hatch. Prefer Request,
// which prevents token leakage across origins.
func (h *ServiceHandle) Do(req *http.Request) (*http.Response, error) {
	base := h.Service.ServiceURL
	if base == "" {
		base = h.Service.URL
	}
	u, err := url.Parse(base)
	if err != nil || req == nil || req.URL == nil || !strings.EqualFold(req.URL.Scheme+"://"+req.URL.Host, u.Scheme+"://"+u.Host) {
		return nil, invalidf("service requests must stay on the published service origin")
	}
	if h.Service.Token != "" && !h.Service.IsPublic {
		req.Header.Set("X-Gravix-Web-Service-Token", h.Service.Token)
	}
	return h.client.Do(req)
}

func (h *ServiceHandle) Get(ctx context.Context, path string, headers http.Header) (*http.Response, error) {
	return h.Request(ctx, http.MethodGet, path, nil, headers)
}
func (h *ServiceHandle) Post(ctx context.Context, path string, body io.Reader, headers http.Header) (*http.Response, error) {
	return h.Request(ctx, http.MethodPost, path, body, headers)
}
func (h *ServiceHandle) Put(ctx context.Context, path string, body io.Reader, headers http.Header) (*http.Response, error) {
	return h.Request(ctx, http.MethodPut, path, body, headers)
}
func (h *ServiceHandle) Patch(ctx context.Context, path string, body io.Reader, headers http.Header) (*http.Response, error) {
	return h.Request(ctx, http.MethodPatch, path, body, headers)
}
func (h *ServiceHandle) Delete(ctx context.Context, path string, headers http.Header) (*http.Response, error) {
	return h.Request(ctx, http.MethodDelete, path, nil, headers)
}

// PostJSON sends a JSON body and decodes a JSON response. Unlike the raw
// verbs, non-2xx statuses are SDK errors because there is no response object
// to inspect independently.
func (h *ServiceHandle) PostJSON(ctx context.Context, path string, input, out any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return invalidf("encode service request: %v", err)
	}
	headers := http.Header{"Content-Type": []string{"application/json"}, "Accept": []string{"application/json"}}
	resp, err := h.Post(ctx, path, bytes.NewReader(payload), headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return connectionError(err)
	}
	if _, ok := successStatus[resp.StatusCode]; !ok {
		return errorFromResponse(resp.StatusCode, data, resp.Header)
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &Error{Kind: ErrorKindAPI, Message: "the service returned a malformed JSON response", Status: resp.StatusCode, Body: string(data), Cause: err}
	}
	return nil
}
