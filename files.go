package gravixlayer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultWorkingDir  = "/workspace"
	writeJSONMaxBytes  = 1024 * 1024
	uploadChunkBytes   = 64 * 1024 * 1024
	downloadChunkBytes = 64 * 1024 * 1024
	// Parallel ranged upload engages only past this size — below it a serial
	// upload is already at the round-trip floor and splitting buys nothing.
	uploadParallelMinBytes = 16 * 1024 * 1024
	// Bounded writer count — measured aggregate throughput plateaus here.
	uploadParallelStreams = 4
	// uploadParallelCeilingBytesPerSec is the measured aggregate ceiling of
	// parallel positioned writes to one file: the write path serializes
	// same-file streams, so parallel ranges saturate near this rate no matter
	// how many connections fan out. When a single stream already measures at
	// or above it, serial continuation is strictly faster and parallelism
	// would only multiply round-trip overhead.
	uploadParallelCeilingBytesPerSec = 24 * 1024 * 1024
	// downloadParallelStreams is the range fan-out width for whole-file
	// reads — the point past which measured aggregate throughput plateaus.
	downloadParallelStreams = 4
	defaultWriteConcurrency = 8
)

type RuntimeFilesService struct{ client *Client }

type FileReadResponse struct {
	Content       string `json:"content"`
	Path          string `json:"path,omitempty"`
	Size          int64  `json:"size,omitempty"`
	ContentBase64 string `json:"content_base64,omitempty"`
}
type FileWriteResponse struct {
	Message      string `json:"message"`
	Path         string `json:"path,omitempty"`
	BytesWritten int64  `json:"bytes_written,omitempty"`
}
type WriteResult struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Size  int64  `json:"size,omitempty"`
	Error string `json:"error,omitempty"`
}
type FileDeleteResponse struct {
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}
type FileInfo struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	IsDir       bool   `json:"is_dir"`
	ModifiedAt  string `json:"modified_at"`
	Mode        string `json:"mode,omitempty"`
	Path        string `json:"path,omitempty"`
	Permissions string `json:"permissions,omitempty"`
}
type FileListResponse struct {
	Files []FileInfo `json:"files"`
}
type FileGetInfoResponse struct {
	Exists bool      `json:"exists"`
	Info   *FileInfo `json:"info,omitempty"`
}
type DirectoryCreateResponse struct {
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	Success bool   `json:"success,omitempty"`
}
type SetPermissionsResponse struct {
	Message string `json:"message"`
	Success bool   `json:"success"`
}
type FileMoveResponse struct {
	Success     bool      `json:"success"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	Entry       *FileInfo `json:"entry,omitempty"`
}
type FileCopyResponse struct {
	Success     bool      `json:"success"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	Entry       *FileInfo `json:"entry,omitempty"`
}
type ChangeOwnerResponse struct {
	Success bool   `json:"success"`
	Path    string `json:"path"`
	Message string `json:"message"`
}
type WatchEvent struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	NewPath   string `json:"new_path,omitempty"`
	WatcherID string `json:"watcher_id,omitempty"`
	Timestamp int64  `json:"timestamp,omitempty"`
	Message   string `json:"message,omitempty"`
}
type FileSearchMatch struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Content string `json:"content"`
}
type FileFindResponse struct {
	Success      bool              `json:"success"`
	Matches      []FileSearchMatch `json:"matches"`
	Truncated    bool              `json:"truncated"`
	FilesScanned int               `json:"files_scanned"`
}
type FileReplaceEntry struct {
	Path         string `json:"path"`
	Replacements int    `json:"replacements"`
}
type FileReplaceResponse struct {
	Success           bool               `json:"success"`
	Files             []FileReplaceEntry `json:"files"`
	TotalReplacements int                `json:"total_replacements"`
	FilesScanned      int                `json:"files_scanned"`
	DryRun            bool               `json:"dry_run"`
}
type FileUploadResponse struct {
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	Size    int64  `json:"size,omitempty"`
}
type WriteFilesResponse struct {
	Files          []WriteResult `json:"files"`
	PartialFailure bool          `json:"partial_failure"`
}

type WriteEntry struct {
	Path string
	Data []byte
	Mode string
	User string
}
type WriteManyOptions struct {
	User        string
	Mode        string
	Append      *bool
	Concurrency int
}

func (s *RuntimeFilesService) prepare(runtimeID, p string) error {
	if err := validateRuntimeID(runtimeID); err != nil {
		return err
	}
	return validateRemotePath(p)
}

func (s *RuntimeFilesService) Read(ctx context.Context, runtimeID, p string, offset, length int64, options ...CallOption) (*FileReadResponse, error) {
	if offset < 0 || length < 0 {
		return nil, invalidf("offset and length must be non-negative")
	}
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	body := map[string]any{"path": p}
	if offset > 0 {
		body["offset"] = offset
	}
	if length > 0 {
		body["length"] = length
	}
	var out FileReadResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/read", jsonBody{body}, &out, options...)
	if err != nil {
		return nil, err
	}
	if out.Size == 0 && out.Content != "" {
		out.Size = int64(len(out.Content))
	}
	if out.Size == 0 && out.ContentBase64 != "" {
		if b, e := base64.StdEncoding.DecodeString(out.ContentBase64); e == nil {
			out.Size = int64(len(b))
		}
	}
	return &out, nil
}

type WriteFileOptions struct{ Append *bool }

func (s *RuntimeFilesService) Write(ctx context.Context, runtimeID, p, content string, options WriteFileOptions, callOptions ...CallOption) (*FileWriteResponse, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	encoded, _ := json.Marshal(content)
	if len(encoded) > writeJSONMaxBytes {
		result, err := s.Upload(ctx, runtimeID, p, []byte(content), UploadOptions{Append: options.Append}, callOptions...)
		if err != nil {
			return nil, err
		}
		return &FileWriteResponse{Message: "written", Path: result.Path, BytesWritten: result.Size}, nil
	}
	body := map[string]any{"path": p, "content": content}
	if options.Append != nil {
		body["append"] = *options.Append
	}
	var out FileWriteResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/write", jsonBody{body}, &out, callOptions...)
	if out.BytesWritten == 0 {
		out.BytesWritten = int64(len(content))
	}
	if out.Path == "" {
		out.Path = p
	}
	return &out, err
}

func (s *RuntimeFilesService) Delete(ctx context.Context, runtimeID, p string, recursive bool, options ...CallOption) (*FileDeleteResponse, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	var out FileDeleteResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/delete", jsonBody{map[string]any{"path": p, "recursive": recursive}}, &out, options...)
	return &out, err
}
func (s *RuntimeFilesService) List(ctx context.Context, runtimeID, p string, options ...CallOption) (*FileListResponse, error) {
	if p == "" {
		p = defaultWorkingDir
	}
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	var out FileListResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/list", jsonBody{map[string]any{"path": p}}, &out, options...)
	return &out, err
}

type UploadOptions struct {
	User   string
	Mode   string
	Append *bool
}

func (s *RuntimeFilesService) Upload(ctx context.Context, runtimeID, p string, data []byte, options UploadOptions, callOptions ...CallOption) (*WriteResult, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	name := path.Base(p)
	query := url.Values{"path": []string{p}}
	if options.User != "" {
		query.Set("username", options.User)
	}
	if options.Mode != "" {
		query.Set("mode", options.Mode)
	}
	chunks := max(1, (len(data)+uploadChunkBytes-1)/uploadChunkBytes)
	var result *WriteResult
	var resultMu sync.Mutex
	makeWritePart := func(svc *RuntimeFilesService) func(part []byte, q url.Values) error {
		return func(part []byte, q url.Values) error {
			dataOut, err := svc.client.doBytes(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/upload?"+q.Encode(), rawBody{contentType: "application/octet-stream", body: part}, callOptions...)
			if err != nil {
				return err
			}
			parsed := parseFirstUploadedFile(dataOut, p, name, int64(len(data)))
			resultMu.Lock()
			result = parsed
			resultMu.Unlock()
			return nil
		}
	}
	writePart := makeWritePart(s)

	// Large whole-file uploads write disjoint absolute ranges in parallel:
	// the first range lands serially so no writer races the file's creation,
	// and every later range carries its own position — completion order is
	// irrelevant because the ranges never overlap, and retrying a range is
	// idempotent because an absolute write always lands the same bytes.
	// Appending has no stable position to write at, and small payloads are
	// already a single round trip, so both keep the exact serial shape they
	// have always had.
	appending := options.Append != nil && *options.Append
	if !appending && len(data) >= uploadParallelMinBytes {
		rangeBytes := min(uploadChunkBytes, (len(data)+uploadParallelStreams-1)/uploadParallelStreams)
		ranges := (len(data) + rangeBytes - 1) / rangeBytes
		rangeQuery := func(index int) url.Values {
			q := cloneValues(query)
			if options.Append != nil {
				q.Set("append", "false")
			}
			if index > 0 {
				q.Set("offset", strconv.Itoa(index*rangeBytes))
			}
			return q
		}
		partAt := func(index int) []byte {
			end := min(len(data), (index+1)*rangeBytes)
			return data[index*rangeBytes : end]
		}
		// The first range lands serially — no writer races the file's
		// creation — and its timing is the measurement the rest of the
		// strategy is built on. Two facts bound the decision, both measured
		// against the production write path: parallel streams to one file
		// serialize server-side near uploadParallelCeilingBytesPerSec, and
		// HTTP/2 coalesces concurrent streams onto a single connection — one
		// ordered byte stream — unless each writer owns its transport. So
		// parallelism pays exactly when the wire, not the platform, is the
		// constraint: a slow measured first range (a high-RTT or shaped path)
		// multiplies out across isolated connections up to the ceiling; a
		// fast one is already at wire speed, where extra writers only add
		// round trips against the same-file ceiling.
		first := partAt(0)
		started := time.Now()
		if err := writePart(first, rangeQuery(0)); err != nil {
			return nil, err
		}
		perStream := float64(len(first)) / time.Since(started).Seconds()
		serial := perStream >= uploadParallelCeilingBytesPerSec || ranges == 1
		if serial {
			for index := 1; index < ranges; index++ {
				if err := writePart(partAt(index), rangeQuery(index)); err != nil {
					return nil, err
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
		} else {
			var firstErr error
			var errMu sync.Mutex
			var wg sync.WaitGroup
			next := make(chan int)
			workers := min(uploadParallelStreams, ranges-1)
			iso := make([]*RuntimeFilesService, workers)
			for w := 0; w < workers; w++ {
				iso[w] = &RuntimeFilesService{client: s.client.withIsolatedConnection()}
			}
			// Clones built on the SDK's own transport own their pools and
			// are retired here; a caller-supplied custom transport is shared
			// with the parent — never close another owner's connections.
			if !s.client.customTransport {
				defer func() {
					for w := 0; w < workers; w++ {
						iso[w].client.httpClient.CloseIdleConnections()
					}
				}()
			}
			wg.Add(workers)
			for w := 0; w < workers; w++ {
				go func(w int) {
					defer wg.Done()
					for index := range next {
						if err := makeWritePart(iso[w])(partAt(index), rangeQuery(index)); err != nil {
							errMu.Lock()
							if firstErr == nil {
								firstErr = err
							}
							errMu.Unlock()
						}
					}
				}(w)
			}
		feed:
			for index := 1; index < ranges; index++ {
				errMu.Lock()
				failed := firstErr != nil
				errMu.Unlock()
				if failed {
					break
				}
				select {
				case next <- index:
				case <-ctx.Done():
					break feed
				}
			}
			close(next)
			wg.Wait()
			if firstErr != nil {
				return nil, firstErr
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if result == nil {
			result = &WriteResult{Path: p, Name: name, Type: "file", Size: int64(len(data))}
		}
		return result, nil
	}

	for index := 0; index < chunks; index++ {
		end := min(len(data), (index+1)*uploadChunkBytes)
		// The slice is a zero-copy view — chunking never duplicates the payload.
		part := data[index*uploadChunkBytes : end]
		q := cloneValues(query)
		appendChunk := index > 0 || (options.Append != nil && *options.Append)
		if index == 0 && options.Append != nil || index > 0 {
			q.Set("append", strconv.FormatBool(appendChunk))
		}
		if err := writePart(part, q); err != nil {
			return nil, err
		}
	}
	if result == nil {
		result = &WriteResult{Path: p, Name: name, Type: "file", Size: int64(len(data))}
	}
	return result, nil
}
func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v))
	for k, x := range v {
		out[k] = append([]string(nil), x...)
	}
	return out
}
func parseFirstUploadedFile(data []byte, p, name string, size int64) *WriteResult {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return &WriteResult{Path: p, Name: name, Type: "file", Size: size}
	}
	var obj map[string]any
	switch x := raw.(type) {
	case []any:
		if len(x) > 0 {
			obj, _ = x[0].(map[string]any)
		}
	case map[string]any:
		if files, ok := x["files"].([]any); ok && len(files) > 0 {
			obj, _ = files[0].(map[string]any)
		} else {
			obj = x
		}
	}
	out := &WriteResult{Path: p, Name: name, Type: "file", Size: size}
	if obj != nil {
		if v, ok := obj["path"].(string); ok && v != "" {
			out.Path = v
		}
		if v, ok := obj["name"].(string); ok && v != "" {
			out.Name = v
		}
		if v, ok := obj["type"].(string); ok && v != "" {
			out.Type = v
		}
		if v, ok := obj["size"].(float64); ok {
			out.Size = int64(v)
		}
	}
	return out
}

func (s *RuntimeFilesService) WriteMany(ctx context.Context, runtimeID string, entries []WriteEntry, options WriteManyOptions, callOptions ...CallOption) (*WriteFilesResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return &WriteFilesResponse{Files: []WriteResult{}}, nil
	}
	for _, entry := range entries {
		if err := validateRemotePath(entry.Path); err != nil {
			return nil, err
		}
	}
	workers := options.Concurrency
	if workers <= 0 {
		workers = defaultWriteConcurrency
	}
	workers = min(workers, len(entries))
	files := make([]WriteResult, len(entries))
	failures := make([]error, len(entries))
	next := make(chan int, len(entries))
	for i := range entries {
		next <- i
	}
	close(next)
	var wg sync.WaitGroup
	var fatalMu sync.Mutex
	var fatalErr error
	setFatal := func(err error) {
		fatalMu.Lock()
		if fatalErr == nil {
			fatalErr = err
		}
		fatalMu.Unlock()
	}
	getFatal := func() error {
		fatalMu.Lock()
		defer fatalMu.Unlock()
		return fatalErr
	}
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range next {
				if getFatal() != nil {
					continue
				}
				entry := entries[index]
				up := UploadOptions{User: firstNonEmpty(entry.User, options.User), Mode: firstNonEmpty(entry.Mode, options.Mode), Append: options.Append}
				result, err := s.Upload(ctx, runtimeID, entry.Path, entry.Data, up, callOptions...)
				if err != nil {
					var apiErr *Error
					if !asAPIError(err, &apiErr) || apiErr.Status == 0 {
						// Transport, timeout, and cancellation failures are not
						// file-specific. They invalidate the whole batch, just
						// as in the reference SDKs.
						setFatal(err)
						continue
					}
					failures[index] = err
					files[index] = WriteResult{Path: entry.Path, Name: path.Base(entry.Path), Type: "file", Error: err.Error()}
				} else {
					files[index] = *result
				}
			}
		}()
	}
	wg.Wait()
	if err := getFatal(); err != nil {
		return nil, err
	}
	failed := 0
	var first error
	for _, err := range failures {
		if err != nil {
			failed++
			if first == nil {
				first = err
			}
		}
	}
	if first != nil && failed == len(entries) {
		return nil, first
	}
	return &WriteFilesResponse{Files: files, PartialFailure: failed > 0}, nil
}
func asAPIError(err error, target **Error) bool {
	return errors.As(err, target)
}

func (s *RuntimeFilesService) CreateDirectory(ctx context.Context, runtimeID, p string, recursive bool, mode string, options ...CallOption) (*DirectoryCreateResponse, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	body := map[string]any{"path": p, "recursive": recursive}
	if mode != "" {
		body["mode"] = mode
	}
	var out DirectoryCreateResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/create-directory", jsonBody{body}, &out, options...)
	return &out, err
}
func (s *RuntimeFilesService) GetInfo(ctx context.Context, runtimeID, p string, options ...CallOption) (*FileGetInfoResponse, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	var out FileGetInfoResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/info", jsonBody{map[string]any{"path": p}}, &out, options...)
	return &out, err
}
func (s *RuntimeFilesService) SetPermissions(ctx context.Context, runtimeID, p, mode string, options ...CallOption) (*SetPermissionsResponse, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	if mode == "" {
		return nil, invalidf("mode must not be empty")
	}
	var out SetPermissionsResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/set-mode", jsonBody{map[string]any{"path": p, "mode": mode}}, &out, options...)
	return &out, err
}
func (s *RuntimeFilesService) Move(ctx context.Context, runtimeID, source, destination string, overwrite bool, options ...CallOption) (*FileMoveResponse, error) {
	if err := s.prepare(runtimeID, source); err != nil {
		return nil, err
	}
	if err := validateRemotePath(destination); err != nil {
		return nil, err
	}
	var out FileMoveResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/move", jsonBody{map[string]any{"source": source, "destination": destination, "overwrite": overwrite}}, &out, options...)
	return &out, err
}
func (s *RuntimeFilesService) Copy(ctx context.Context, runtimeID, source, destination string, recursive, overwrite bool, options ...CallOption) (*FileCopyResponse, error) {
	if err := s.prepare(runtimeID, source); err != nil {
		return nil, err
	}
	if err := validateRemotePath(destination); err != nil {
		return nil, err
	}
	var out FileCopyResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/copy", jsonBody{map[string]any{"source": source, "destination": destination, "recursive": recursive, "overwrite": overwrite}}, &out, options...)
	return &out, err
}
func (s *RuntimeFilesService) Chown(ctx context.Context, runtimeID, p, user, group string, recursive bool, options ...CallOption) (*ChangeOwnerResponse, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	if user == "" && group == "" {
		return nil, invalidf("at least one of user or group is required")
	}
	var out ChangeOwnerResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/chown", jsonBody{map[string]any{"path": p, "user": user, "group": group, "recursive": recursive}}, &out, options...)
	return &out, err
}

type WatchStream struct {
	body    io.Closer
	decoder *SSEDecoder
}

func (s *WatchStream) Close() error {
	if s == nil || s.body == nil {
		return nil
	}
	return s.body.Close()
}
func (s *WatchStream) Recv() (*WatchEvent, error) {
	for {
		raw, err := s.decoder.Next()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(raw.Data) == "" {
			continue
		}
		var out WatchEvent
		if json.Unmarshal([]byte(raw.Data), &out) != nil {
			continue
		}
		if out.Type == "error" {
			return nil, connectionError(fmt.Errorf("watch stream error: %s", out.Message))
		}
		return &out, nil
	}
}
func (s *RuntimeFilesService) Watch(ctx context.Context, runtimeID, p string, recursive bool, options ...CallOption) (*WatchStream, error) {
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	resp, err := s.client.stream(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/watch", jsonBody{map[string]any{"path": p, "recursive": recursive}}, options...)
	if err != nil {
		return nil, err
	}
	return &WatchStream{body: resp.Body, decoder: NewSSEDecoder(resp.Body)}, nil
}

type FindOptions struct {
	Pattern       string
	Glob          string
	Regex         bool
	CaseSensitive bool
	IncludeHidden bool
	MaxResults    int
	MaxDepth      int
}

func (s *RuntimeFilesService) Find(ctx context.Context, runtimeID, p string, options FindOptions, callOptions ...CallOption) (*FileFindResponse, error) {
	if strings.TrimSpace(options.Pattern) == "" && strings.TrimSpace(options.Glob) == "" {
		return nil, invalidf("at least one of content pattern or filename glob is required")
	}
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	body := map[string]any{"path": p, "regex": options.Regex, "case_sensitive": options.CaseSensitive, "include_hidden": options.IncludeHidden}
	if options.Pattern != "" {
		body["pattern"] = options.Pattern
	}
	if options.Glob != "" {
		body["glob"] = options.Glob
	}
	if options.MaxResults > 0 {
		body["max_results"] = options.MaxResults
	}
	if options.MaxDepth > 0 {
		body["max_depth"] = options.MaxDepth
	}
	var out FileFindResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/find", jsonBody{body}, &out, callOptions...)
	return &out, err
}

type ReplaceOptions struct {
	Glob          string
	Regex         bool
	CaseSensitive bool
	IncludeHidden bool
	MaxDepth      int
	DryRun        bool
}

func (s *RuntimeFilesService) Replace(ctx context.Context, runtimeID, p, pattern, replacement string, options ReplaceOptions, callOptions ...CallOption) (*FileReplaceResponse, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, invalidf("replace pattern must not be empty")
	}
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	body := map[string]any{"path": p, "pattern": pattern, "replacement": replacement, "regex": options.Regex, "case_sensitive": options.CaseSensitive, "include_hidden": options.IncludeHidden, "dry_run": options.DryRun}
	if options.Glob != "" {
		body["glob"] = options.Glob
	}
	if options.MaxDepth > 0 {
		body["max_depth"] = options.MaxDepth
	}
	var out FileReplaceResponse
	err := s.client.do(ctx, http.MethodPost, agentsService, "runtime/"+runtimeID+"/files/replace", jsonBody{body}, &out, callOptions...)
	return &out, err
}
func (s *RuntimeFilesService) UploadFile(ctx context.Context, runtimeID string, data []byte, p string, options ...CallOption) (*FileUploadResponse, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if p != "" {
		if err := validateRemotePath(p); err != nil {
			return nil, err
		}
	}
	chunks := max(1, (len(data)+uploadChunkBytes-1)/uploadChunkBytes)
	var response *FileUploadResponse
	for index := 0; index < chunks; index++ {
		end := min(len(data), (index+1)*uploadChunkBytes)
		// The slice is a zero-copy view — chunking never duplicates the payload.
		part := data[index*uploadChunkBytes : end]
		q := url.Values{}
		if p != "" {
			q.Set("path", p)
		}
		if index > 0 {
			q.Set("append", "true")
		}
		endpoint := "runtime/" + runtimeID + "/upload"
		if encoded := q.Encode(); encoded != "" {
			endpoint += "?" + encoded
		}
		var out FileUploadResponse
		if err := s.client.do(ctx, http.MethodPost, agentsService, endpoint, rawBody{"application/octet-stream", part}, &out, options...); err != nil {
			return nil, err
		}
		if out.Path == "" {
			out.Path = p
		}
		if out.Size == 0 {
			out.Size = int64(len(data))
		}
		response = &out
	}
	if response == nil {
		response = &FileUploadResponse{Path: p}
	}
	return response, nil
}
func (s *RuntimeFilesService) Download(ctx context.Context, runtimeID, p string, offset, length int64, options ...CallOption) ([]byte, error) {
	if offset < 0 || length < 0 {
		return nil, invalidf("offset and length must be non-negative")
	}
	if err := s.prepare(runtimeID, p); err != nil {
		return nil, err
	}
	get := func(off, n int64) ([]byte, error) {
		q := url.Values{"path": []string{p}}
		if off != 0 {
			q.Set("offset", strconv.FormatInt(off, 10))
		}
		if n > 0 {
			q.Set("length", strconv.FormatInt(n, 10))
		}
		return s.client.doBytes(ctx, http.MethodGet, agentsService, "runtime/"+runtimeID+"/download?"+q.Encode(), nil, options...)
	}
	if length > 0 {
		return get(offset, length)
	}
	// Whole-file read. The first chunk is the probe: a short read ends the
	// file in one round trip — the exact small-file cost the serial loop
	// always paid. A full chunk means the file is large, so one stat pins
	// the exact size and the remaining ranges are exact: no speculative
	// reads, no termination guessing. Ranges are absolute, so concurrent
	// readers never interfere. Parallelism is what fills a long-fat pipe a
	// single stream cannot.
	first, err := get(offset, downloadChunkBytes)
	if err != nil {
		return nil, err
	}
	if int64(len(first)) < downloadChunkBytes {
		return first, nil
	}
	size := int64(-1)
	if info, err := s.GetInfo(ctx, runtimeID, p, options...); err == nil &&
		info.Exists && info.Info != nil && !info.Info.IsDir {
		size = info.Info.Size
	}
	if size < offset+int64(len(first)) {
		// No size — or a stat inconsistent with what the probe already
		// read, as virtual filesystems report size 0 for files that
		// yield content: serial paging for the remainder rather than
		// trusting a size that cannot be true.
		out := append([]byte(nil), first...)
		at := offset + int64(len(first))
		for {
			part, err := get(at, downloadChunkBytes)
			if err != nil {
				return nil, err
			}
			out = append(out, part...)
			at += int64(len(part))
			if len(part) < downloadChunkBytes {
				break
			}
		}
		return out, nil
	}

	type fileRange struct {
		off, n int64
	}
	var ranges []fileRange
	for at := offset + int64(len(first)); at < size; at += downloadChunkBytes {
		ranges = append(ranges, fileRange{at, min(downloadChunkBytes, size-at)})
	}
	parts := make([][]byte, len(ranges))
	errs := make([]error, len(ranges))
	// Bounded fan-out: four lanes is the point past which measured aggregate
	// throughput stops growing, so wider parallelism only multiplies load.
	var wg sync.WaitGroup
	gate := make(chan struct{}, downloadParallelStreams)
	for i, r := range ranges {
		wg.Add(1)
		gate <- struct{}{}
		go func(i int, r fileRange) {
			defer wg.Done()
			defer func() { <-gate }()
			parts[i], errs[i] = get(r.off, r.n)
		}(i, r)
	}
	wg.Wait()
	total := len(first)
	for i := range ranges {
		if errs[i] != nil {
			return nil, errs[i]
		}
		total += len(parts[i])
	}
	out := make([]byte, 0, total)
	out = append(out, first...)
	for _, part := range parts {
		out = append(out, part...)
	}
	return out, nil
}
func (s *RuntimeFilesService) DownloadText(ctx context.Context, runtimeID, p string, offset, length int64, options ...CallOption) (string, error) {
	b, err := s.Download(ctx, runtimeID, p, offset, length, options...)
	return string(b), err
}

// FormatFileMode renders permission bits as the four-digit octal string the
// API accepts (for example 0644).
func FormatFileMode(mode uint32) string { return fmt.Sprintf("%04o", mode&0o7777) }
