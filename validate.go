package gravixlayer

import (
	"path"
	"regexp"
	"strings"
)

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validateRuntimeID(id string) error {
	if !uuidRE.MatchString(id) {
		return invalidf("invalid runtime_id: expected UUID, got %q", id)
	}
	return nil
}

func validateNonEmpty(value, name string) error {
	if strings.TrimSpace(value) == "" {
		return invalidf("%s must not be empty", name)
	}
	return nil
}

func validateRemotePath(p string) error {
	if p == "" {
		return invalidf("path must not be empty")
	}
	if strings.ContainsRune(p, 0) {
		return invalidf("path must not contain null bytes")
	}
	clean := path.Clean(p)
	for _, part := range strings.Split(clean, "/") {
		if part == ".." {
			return invalidf("path must not contain directory traversal (..)")
		}
	}
	return nil
}

func validatePort(port int) error {
	if port < 1 || port > 65535 {
		return invalidf("port must be between 1 and 65535, got %d", port)
	}
	return nil
}
