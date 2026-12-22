package api

import (
	"errors"
	"strings"
)

// NormalizeUrlPrefix validates and normalizes a reverse-proxy URL path prefix.
// "/" normalizes to "", and trailing slashes are removed (e.g. "/app/" -> "/app").
func NormalizeUrlPrefix(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("must not be empty")
	}
	if !strings.HasPrefix(raw, "/") {
		return "", errors.New("must start with /")
	}
	if raw == "/" {
		return "", nil
	}
	if strings.HasSuffix(raw, "//") {
		return "", errors.New("must not contain empty path segments")
	}
	trimmed := strings.TrimSuffix(raw, "/")
	segments := strings.Split(trimmed[1:], "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", errors.New("must not contain empty or relative path segments")
		}
		for i := range len(seg) {
			if !isUrlPrefixChar(seg[i]) {
				return "", errors.New("contains invalid URL path character")
			}
		}
	}
	return trimmed, nil
}

func isUrlPrefixChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z') ||
		(b >= '0' && b <= '9') ||
		b == '.' || b == '_' || b == '~' || b == '-'
}
