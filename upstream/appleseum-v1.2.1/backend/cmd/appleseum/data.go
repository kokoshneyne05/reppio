package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"appleseum/backend/internal/product"
)

// defDataDirectory selects a per-user directory without consulting the working directory.
func defDataDirectory(platform string, getenv func(string) string) (string, error) {
	var variable string
	var parts []string
	switch platform {
	case "windows":
		variable = "LOCALAPPDATA"
		parts = []string{product.DisplayName, "data"}
	case "darwin":
		variable = "HOME"
		parts = []string{"Library", "Application Support", product.DisplayName}
	default:
		if base := getenv("XDG_DATA_HOME"); filepath.IsAbs(base) {
			return filepath.Join(base, product.Name), nil
		}
		variable = "HOME"
		parts = []string{".local", "share", product.Name}
	}
	base := getenv(variable)
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("%s must contain an absolute path; specify --data to choose a directory", variable)
	}
	return filepath.Join(append([]string{base}, parts...)...), nil
}

func dataDirectory(data string) (string, error) {
	if data == "" {
		var err error
		data, err = defDataDirectory(runtime.GOOS, os.Getenv)
		if err != nil {
			return "", err
		}
	}
	dir, err := filepath.Abs(data)
	if err != nil {
		return "", fmt.Errorf("resolve data directory %q: %w", data, err)
	}
	if err = os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		return "", fmt.Errorf("create data directory %q: %w", dir, err)
	}
	return dir, nil
}

func rawDebugLogPath(dir string) (string, error) {
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return "", fmt.Errorf("create log directory %q: %w", logs, err)
	}
	return filepath.Join(logs, "debug.log"), nil
}

// redactHomeDir replaces a home directory prefix with ~ for anonymized raw logs,
// handling path separators and Windows case-insensitivity across all supported OSes.
func redactHomeDir(path, home, platform string) string {
	if path == "" || home == "" {
		return path
	}
	if platform == "windows" {
		normHome := strings.TrimRight(strings.ReplaceAll(home, "/", `\`), `\`)
		// Do not replace a bare drive root like "C:" or empty string.
		if normHome == "" || (len(normHome) == 2 && normHome[1] == ':') {
			return path
		}
		normPath := strings.ReplaceAll(path, "/", `\`)
		if strings.EqualFold(normPath, normHome) {
			return "~"
		}
		if len(normPath) > len(normHome) && strings.EqualFold(normPath[:len(normHome)], normHome) && normPath[len(normHome)] == '\\' {
			return "~" + normPath[len(normHome):]
		}
		return path
	}
	normHome := strings.TrimRight(home, "/")
	if normHome == "" {
		return path
	}
	if path == normHome {
		return "~"
	}
	if strings.HasPrefix(path, normHome+"/") {
		return "~" + path[len(normHome):]
	}
	return path
}

func logDataDirectory(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return dir
	}
	return redactHomeDir(dir, home, runtime.GOOS)
}
