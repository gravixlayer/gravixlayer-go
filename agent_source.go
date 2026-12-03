package gravixlayer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const defaultAgentPort = 8000

var selfServingFrameworks = map[string]bool{
	"langgraph":  true,
	"langchain":  true,
	"google-adk": true,
}

var frameworkByDependency = []struct {
	dependency string
	framework  string
}{
	{"langgraph", "langgraph"},
	{"crewai", "crewai"},
	{"google-adk", "google-adk"},
	{"openai-agents", "openai-agents"},
	{"strands-agents", "strands"},
	{"claude-agent-sdk", "anthropic"},
}

var knownAgentDependencies = []string{
	"langgraph", "langchain", "langchain-core", "crewai", "google-adk", "openai-agents", "anthropic", "claude-agent-sdk", "strands-agents",
}

type inferredAgentSource struct {
	framework     string
	pythonVersion string
	ports         []int
	target        string
}

func dependencyName(specifier string) string {
	head := strings.Split(strings.TrimSpace(specifier), "[")[0]
	end := strings.IndexAny(head, "<>=!~; ")
	if end >= 0 {
		head = head[:end]
	}
	return strings.ReplaceAll(strings.ToLower(head), "_", "-")
}

func readAgentDependencies(directory string) map[string]bool {
	found := map[string]bool{}
	if data, err := os.ReadFile(filepath.Join(directory, "requirements.txt")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "-") {
				continue
			}
			if name := dependencyName(trimmed); name != "" {
				found[name] = true
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(directory, "pyproject.toml")); err == nil {
		lowered := strings.ToLower(string(data))
		for _, dependency := range knownAgentDependencies {
			if strings.Contains(lowered, dependency) {
				found[dependency] = true
			}
		}
	}
	return found
}

func frameworkFromDependencies(dependencies map[string]bool) string {
	for _, item := range frameworkByDependency {
		if dependencies[item.dependency] {
			return item.framework
		}
	}
	for dependency := range dependencies {
		if dependency == "langchain" || strings.HasPrefix(dependency, "langchain-") {
			return "langchain"
		}
	}
	return "python"
}

func readGraphConfig(directory string) (pythonVersion, target string, ok bool) {
	data, err := os.ReadFile(filepath.Join(directory, "langgraph.json"))
	if err != nil {
		return "", "", false
	}
	var config struct {
		PythonVersion string         `json:"python_version"`
		Graphs        map[string]any `json:"graphs"`
	}
	if json.Unmarshal(data, &config) != nil {
		return "", "", false
	}
	ok = true
	version := strings.TrimSpace(config.PythonVersion)
	if version != "" {
		parts := strings.Split(version, ".")
		if len(parts) > 2 {
			parts = parts[:2]
		}
		pythonVersion = strings.Join(parts, ".")
	}
	if len(config.Graphs) > 0 {
		selected, exists := config.Graphs["agent"]
		if !exists {
			for _, value := range config.Graphs {
				selected = value
				break
			}
		}
		switch value := selected.(type) {
		case string:
			target = strings.TrimSpace(value)
		case map[string]any:
			if path, _ := value["path"].(string); path != "" {
				target = strings.TrimSpace(path)
			}
		}
	}
	return pythonVersion, target, ok
}

func inferAgentSource(directory string) inferredAgentSource {
	var inferred inferredAgentSource
	if version, target, ok := readGraphConfig(directory); ok {
		inferred.framework = "langgraph"
		inferred.pythonVersion = version
		inferred.target = target
	}
	if inferred.framework == "" {
		inferred.framework = frameworkFromDependencies(readAgentDependencies(directory))
	}
	if len(inferred.ports) == 0 && selfServingFrameworks[inferred.framework] {
		inferred.ports = []int{defaultAgentPort}
	}
	return inferred
}

func parseDotEnv(contents string) map[string]string {
	values := map[string]string{}
	for _, line := range strings.Split(contents, "\n") {
		trimmed := strings.TrimSpace(line)
		trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		separator := strings.IndexByte(trimmed, '=')
		if separator < 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:separator])
		if key == "" {
			continue
		}
		value := strings.TrimSpace(trimmed[separator+1:])
		if len(value) >= 2 {
			quote := value[0]
			if (quote == '\'' || quote == '"') && value[len(value)-1] == quote {
				value = value[1 : len(value)-1]
			}
		}
		values[key] = value
	}
	return values
}

func loadProjectEnv(directory string) map[string]string {
	merged := map[string]string{}
	for _, name := range []string{filepath.Join(directory, ".env"), filepath.Join(directory, "gravixlayer", ".env.local")} {
		if data, err := os.ReadFile(name); err == nil {
			for k, v := range parseDotEnv(string(data)) {
				merged[k] = v
			}
		}
	}
	return merged
}

func normalizeAgentPorts(ports []int) []int {
	if len(ports) > 0 {
		return append([]int(nil), ports...)
	}
	return []int{defaultAgentPort}
}

func resolveAgentHTTPPort(httpPort int, ports []int) int {
	if httpPort > 0 {
		return httpPort
	}
	for _, port := range ports {
		if port > 0 {
			return port
		}
	}
	return defaultAgentPort
}

func autoserveEntrypoint(framework string, ports []int, target string, protocols []string) string {
	canonical, err := normalizeFramework(framework)
	if err != nil || !selfServingFrameworks[canonical] {
		return ""
	}
	parts := []string{
		"python", "-m", "gravixlayer.runtime.autoserve",
		"--framework", canonical,
		"--root", "/app",
		"--host", "0.0.0.0",
		"--port", strconv.Itoa(resolveAgentHTTPPort(0, ports)),
	}
	seen := map[string]bool{}
	unique := make([]string, 0, len(protocols))
	for _, protocol := range protocols {
		p := strings.ToLower(strings.TrimSpace(protocol))
		if p != "" && !seen[p] {
			seen[p] = true
			unique = append(unique, p)
		}
	}
	if len(unique) > 0 {
		parts = append(parts, "--protocols", strings.Join(unique, ","))
	}
	if canonical == "langgraph" && target != "" {
		parts = append(parts, "--target", target)
	}
	for i, part := range parts {
		parts[i] = shellQuote(part)
	}
	return strings.Join(parts, " ")
}

func resolveAgentBuildConfig(source AgentSource, options BuildAgentOptions) ([]AgentFile, AgentBuildConfig, error) {
	files, err := readAgentSource(source)
	if err != nil {
		return nil, AgentBuildConfig{}, err
	}
	config := options.Config
	if source.Directory == "" {
		if len(config.Ports) == 0 {
			config.Ports = []int{defaultAgentPort}
		}
		if config.Entrypoint == "" && options.Target != "" {
			config.Entrypoint = options.Target
		}
		return files, config, nil
	}

	inferred := inferAgentSource(source.Directory)
	if config.Framework == "" {
		config.Framework = inferred.framework
	}
	if config.PythonVersion == "" {
		config.PythonVersion = inferred.pythonVersion
	}
	if len(config.Ports) == 0 {
		config.Ports = inferred.ports
	}
	config.Ports = normalizeAgentPorts(config.Ports)
	if config.Entrypoint == "" {
		config.Entrypoint = autoserveEntrypoint(config.Framework, config.Ports, firstNonEmpty(options.Target, inferred.target), options.Protocols)
	}
	environment := loadProjectEnv(source.Directory)
	for key, value := range config.Environment {
		environment[key] = value
	}
	config.Environment = environment
	return files, config, nil
}
