package gravixlayer

import (
	"encoding/base64"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const defaultReadyTimeoutSeconds = 300

// TemplateBuildStep is one step executed while a template image is built.
type TemplateBuildStep struct {
	Type    string            `json:"type"`
	Args    []string          `json:"args"`
	Content string            `json:"content,omitempty"`
	Options map[string]string `json:"options,omitempty"`
}

// TemplateBuilder describes a template image with a fluent API. Methods
// mutate the builder and return it so calls can be chained in build order.
type TemplateBuilder struct {
	name                string
	description         string
	templateID          string
	dockerImage         string
	dockerfile          string
	vcpuCount           int
	memoryMB            int
	diskMB              int
	startCmd            string
	startUser           string
	readyCmd            string
	readyPort           int
	readyTimeoutSeconds int
	environment         map[string]string
	tags                map[string]string
	buildSteps          []TemplateBuildStep
}

// NewTemplateBuilder creates a builder. A non-empty name is required.
func NewTemplateBuilder(name string, description ...string) (*TemplateBuilder, error) {
	if strings.TrimSpace(name) == "" {
		return nil, invalidf("template name is required")
	}
	b := &TemplateBuilder{
		name:                name,
		vcpuCount:           2,
		memoryMB:            1024,
		diskMB:              4096,
		readyTimeoutSeconds: defaultReadyTimeoutSeconds,
		environment:         map[string]string{},
		tags:                map[string]string{},
	}
	if len(description) > 0 {
		b.description = description[0]
	}
	return b, nil
}

func (b *TemplateBuilder) Name() string { return b.name }
func (b *TemplateBuilder) FromImage(image string) *TemplateBuilder {
	b.dockerImage = image
	return b
}
func (b *TemplateBuilder) Dockerfile(content string) *TemplateBuilder {
	b.dockerfile = content
	return b
}
func (b *TemplateBuilder) TemplateID(id string) *TemplateBuilder {
	b.templateID = id
	return b
}
func (b *TemplateBuilder) Description(text string) *TemplateBuilder {
	b.description = text
	return b
}
func (b *TemplateBuilder) VCPU(count int) *TemplateBuilder {
	if count < 1 {
		count = 1
	}
	b.vcpuCount = count
	return b
}
func (b *TemplateBuilder) Memory(mb int) *TemplateBuilder {
	if mb < 1 {
		mb = 1
	}
	b.memoryMB = mb
	return b
}
func (b *TemplateBuilder) Disk(mb int) *TemplateBuilder {
	if mb < 1 {
		mb = 1
	}
	b.diskMB = mb
	return b
}
func (b *TemplateBuilder) StartCmd(command string) *TemplateBuilder {
	b.startCmd = command
	return b
}
func (b *TemplateBuilder) StartUser(user string) *TemplateBuilder {
	b.startUser = user
	return b
}

// ReadyCmd configures the snapshot-phase shell readiness check. Timeouts
// below one second are invalid; values below the platform minimum are raised
// during serialization, matching the reference SDK behavior.
func (b *TemplateBuilder) ReadyCmd(command string, timeoutSeconds int) *TemplateBuilder {
	if timeoutSeconds < 1 {
		timeoutSeconds = 1
	}
	b.readyCmd = command
	b.readyPort = 0
	b.readyTimeoutSeconds = timeoutSeconds
	return b
}

// ReadyPort configures a host-side TCP readiness check. The probed process
// must listen on 0.0.0.0 rather than loopback-only.
func (b *TemplateBuilder) ReadyPort(port, timeoutSeconds int) *TemplateBuilder {
	if timeoutSeconds < 1 {
		timeoutSeconds = 1
	}
	b.readyPort = port
	b.readyCmd = ""
	b.readyTimeoutSeconds = timeoutSeconds
	return b
}
func (b *TemplateBuilder) Env(key, value string) *TemplateBuilder {
	b.environment[key] = value
	return b
}
func (b *TemplateBuilder) Envs(values map[string]string) *TemplateBuilder {
	for k, v := range values {
		b.environment[k] = v
	}
	return b
}
func (b *TemplateBuilder) Tags(values map[string]string) *TemplateBuilder {
	for k, v := range values {
		b.tags[k] = v
	}
	return b
}
func (b *TemplateBuilder) Run(command string) *TemplateBuilder {
	b.buildSteps = append(b.buildSteps, TemplateBuildStep{Type: "run", Args: []string{command}})
	return b
}
func (b *TemplateBuilder) PipInstall(packages ...string) *TemplateBuilder {
	b.buildSteps = append(b.buildSteps, TemplateBuildStep{Type: "pip_install", Args: append([]string(nil), packages...)})
	return b
}
func (b *TemplateBuilder) NpmInstall(packages ...string) *TemplateBuilder {
	b.buildSteps = append(b.buildSteps, TemplateBuildStep{Type: "npm_install", Args: append([]string(nil), packages...)})
	return b
}
func (b *TemplateBuilder) AptInstall(packages ...string) *TemplateBuilder {
	b.buildSteps = append(b.buildSteps, TemplateBuildStep{Type: "apt_install", Args: append([]string(nil), packages...)})
	return b
}
func (b *TemplateBuilder) BunInstall(packages ...string) *TemplateBuilder {
	b.buildSteps = append(b.buildSteps, TemplateBuildStep{Type: "bun_install", Args: append([]string(nil), packages...)})
	return b
}

// AddFile writes contents into the image. Mode is formatted as four-digit
// octal when non-zero; user is optional.
func (b *TemplateBuilder) AddFile(destination string, content []byte, mode uint32, user string) *TemplateBuilder {
	step := TemplateBuildStep{Type: "copy_file", Args: []string{destination}, Content: base64.StdEncoding.EncodeToString(content)}
	options := map[string]string{}
	if mode != 0 {
		options["mode"] = FormatFileMode(mode)
	}
	if user != "" {
		options["user"] = user
	}
	if len(options) > 0 {
		step.Options = options
	}
	b.buildSteps = append(b.buildSteps, step)
	return b
}
func (b *TemplateBuilder) AddTextFile(destination, content string, mode uint32, user string) *TemplateBuilder {
	return b.AddFile(destination, []byte(content), mode, user)
}

// AddLocalFile reads one host file and writes its contents into the image.
// Host I/O is explicit rather than overloaded into AddFile, keeping the
// chainable in-memory API deterministic and type-safe.
func (b *TemplateBuilder) AddLocalFile(source, destination string, mode uint32, user string) error {
	contents, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	b.AddFile(destination, contents, mode, user)
	return nil
}

// TemplateFileEntry is one entry for AddFiles.
type TemplateFileEntry struct {
	Path    string
	Content []byte
	Mode    uint32
	User    string
}

// AddFiles writes several supplied files into the image in entry order.
func (b *TemplateBuilder) AddFiles(entries []TemplateFileEntry) *TemplateBuilder {
	for _, entry := range entries {
		b.AddFile(entry.Path, entry.Content, entry.Mode, entry.User)
	}
	return b
}

// CopyDir recursively copies a local directory into the image, preserving
// relative paths beneath destination. It returns an error before mutation when
// the source is missing or is not a directory; unreadable files stop the copy
// and are reported rather than silently omitted.
func (b *TemplateBuilder) CopyDir(source, destination string, mode uint32, user string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return invalidf("template copy source %q is not a directory", source)
	}
	type copiedFile struct {
		source string
		target string
	}
	files := make([]copiedFile, 0)
	if err := filepath.WalkDir(source, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		entryType := entry.Type()
		if entryType != 0 && entryType&os.ModeSymlink == 0 {
			return nil
		}
		relative, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		files = append(files, copiedFile{source: name, target: path.Join(destination, filepath.ToSlash(relative))})
		return nil
	}); err != nil {
		return err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].target < files[j].target })
	for _, file := range files {
		contents, err := os.ReadFile(file.source)
		if err != nil {
			return err
		}
		b.AddFile(file.target, contents, mode, user)
	}
	return nil
}

type TemplateGitCloneOptions struct {
	Destination string
	Branch      string
	Depth       int
	AuthToken   string
}

func (b *TemplateBuilder) GitClone(cloneURL string, options TemplateGitCloneOptions) *TemplateBuilder {
	args := []string{cloneURL}
	if options.Destination != "" {
		args = append(args, options.Destination)
	}
	step := TemplateBuildStep{Type: "git_clone", Args: args}
	stepOptions := map[string]string{}
	if options.Branch != "" {
		stepOptions["branch"] = options.Branch
	}
	if options.Depth != 0 {
		stepOptions["depth"] = strconv.Itoa(options.Depth)
	}
	if options.AuthToken != "" {
		stepOptions["auth_token"] = options.AuthToken
	}
	if len(stepOptions) > 0 {
		step.Options = stepOptions
	}
	b.buildSteps = append(b.buildSteps, step)
	return b
}
func (b *TemplateBuilder) Mkdir(path string, mode uint32) *TemplateBuilder {
	step := TemplateBuildStep{Type: "mkdir", Args: []string{path}}
	if mode != 0 {
		step.Options = map[string]string{"mode": FormatFileMode(mode)}
	}
	b.buildSteps = append(b.buildSteps, step)
	return b
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	if strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_+-./:=@%", r))
	}) == -1 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func WaitForURLCommand(url string, expectedStatus int) string {
	if expectedStatus == 0 {
		expectedStatus = 200
	}
	return "curl -s -o /dev/null -w '%{http_code}' " + shellQuote(url) + " | grep -q " + shellQuote(strconv.Itoa(expectedStatus))
}
func WaitForFileCommand(path string) string    { return "test -f " + shellQuote(path) }
func WaitForProcessCommand(name string) string { return "pgrep " + shellQuote(name) + " > /dev/null" }

// Payload serializes the builder into the exact template build request body.
func (b *TemplateBuilder) Payload() (map[string]any, error) {
	if b == nil {
		return nil, invalidf("nil template builder")
	}
	if b.dockerImage != "" && b.dockerfile != "" {
		return nil, invalidf("a template cannot set both a base image and a Dockerfile")
	}
	data := map[string]any{"name": b.name, "vcpu_count": b.vcpuCount, "memory_mb": b.memoryMB, "disk_mb": b.diskMB}
	if b.description != "" {
		data["description"] = b.description
	}
	if b.templateID != "" {
		data["template_id"] = b.templateID
	}
	if b.dockerImage != "" {
		data["docker_image"] = b.dockerImage
	}
	if b.dockerfile != "" {
		data["dockerfile"] = b.dockerfile
	}
	if b.startCmd != "" {
		data["start_cmd"] = b.startCmd
	}
	if b.startUser != "" {
		data["start_user"] = b.startUser
	}
	if b.readyPort != 0 {
		if b.readyPort < 1 || b.readyPort > 65535 {
			return nil, invalidf("ready port must be between 1 and 65535")
		}
		data["ready_port"] = b.readyPort
	}
	if b.readyCmd != "" {
		data["ready_cmd"] = b.readyCmd
	}
	if b.readyCmd != "" || b.readyPort != 0 {
		data["ready_timeout_secs"] = max(defaultReadyTimeoutSeconds, b.readyTimeoutSeconds)
	}
	if len(b.environment) > 0 {
		data["environment"] = copyStringMap(b.environment)
	}
	if len(b.buildSteps) > 0 {
		data["build_steps"] = append([]TemplateBuildStep(nil), b.buildSteps...)
	}
	if len(b.tags) > 0 {
		data["tags"] = copyStringMap(b.tags)
	}
	return data, nil
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// TemplateBuilderPayload accepts either a builder or an already serialized
// template specification and returns the build payload.
func TemplateBuilderPayload(source any) (map[string]any, error) {
	switch v := source.(type) {
	case *TemplateBuilder:
		return v.Payload()
	case TemplateBuilder:
		return v.Payload()
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = x
		}
		return out, nil
	default:
		return nil, invalidf("template must be a TemplateBuilder or map specification")
	}
}
