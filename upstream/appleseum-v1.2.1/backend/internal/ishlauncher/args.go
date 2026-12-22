package ishlauncher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	maxArgsFileBytes = 16_384
)

// DefArgsPath returns the default path for persistent launcher arguments.
func DefArgsPath() string {
	if configDir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(configDir) {
		return filepath.Join(configDir, "appleseum", "launcher.args")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "appleseum", "launcher.args")
}

// LoadArgs reads extra CLI flags for appleseum from path, ignoring blank
// lines and # comments. A missing file is treated as empty arguments.
func LoadArgs(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(data) > maxArgsFileBytes {
		return nil, fmt.Errorf("launcher args file exceeds %d bytes", maxArgsFileBytes)
	}
	var args []string
	for lineNo, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		tokens, err := parseArgsLine(line)
		if err != nil {
			return nil, fmt.Errorf("launcher args line %d: %w", lineNo+1, err)
		}
		for _, tok := range tokens {
			if err := validateArg(tok); err != nil {
				return nil, fmt.Errorf("launcher args line %d: %w", lineNo+1, err)
			}
			args = append(args, tok)
		}
	}
	return args, nil
}

func validateArg(token string) error {
	switch {
	case token == "--http" || token == "-http" || strings.HasPrefix(token, "--http=") || strings.HasPrefix(token, "-http="):
		return errors.New("--http cannot be overridden in launcher.args")
	case token == "--launcher" || token == "-launcher" || strings.HasPrefix(token, "--launcher=") || strings.HasPrefix(token, "-launcher="):
		return errors.New("--launcher cannot be used in launcher.args")
	}
	return nil
}

func parseArgsLine(line string) ([]string, error) {
	var (
		tokens       []string
		buf          strings.Builder
		inToken      bool
		inSingle     bool
		inDouble     bool
		escaped      bool
	)
	flush := func() {
		if inToken {
			tokens = append(tokens, buf.String())
			buf.Reset()
			inToken = false
		}
	}
	for _, r := range line {
		switch {
		case escaped:
			buf.WriteRune(r)
			escaped = false
			inToken = true
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				buf.WriteRune(r)
			}
		case inDouble:
			switch r {
			case '\\':
				escaped = true
			case '"':
				inDouble = false
			default:
				buf.WriteRune(r)
			}
		case r == '\\':
			escaped = true
			inToken = true
		case r == '\'':
			inSingle = true
			inToken = true
		case r == '"':
			inDouble = true
			inToken = true
		case unicode.IsSpace(r):
			flush()
		default:
			buf.WriteRune(r)
			inToken = true
		}
	}
	if escaped {
		return nil, errors.New("trailing backslash")
	}
	if inSingle || inDouble {
		return nil, errors.New("unterminated quote")
	}
	flush()
	return tokens, nil
}

func childEnv(base []string) []string {
	env := make([]string, 0, len(base)+2)
	debug := ""
	hasDebug := false
	for _, entry := range base {
		switch {
		case strings.HasPrefix(entry, "GOMAXPROCS="):
			continue
		case strings.HasPrefix(entry, "GODEBUG="):
			debug = strings.TrimPrefix(entry, "GODEBUG=")
			hasDebug = true
		default:
			env = append(env, entry)
		}
	}
	env = append(env, "GOMAXPROCS=2")
	for _, setting := range []string{"madvdontneed=0", "asyncpreemptoff=1"} {
		name, _, _ := strings.Cut(setting, "=")
		present := false
		for _, option := range strings.Split(debug, ",") {
			key, _, _ := strings.Cut(option, "=")
			if key == name {
				present = true
				break
			}
		}
		if !present {
			if debug != "" {
				debug += ","
			}
			debug += setting
		}
	}
	if hasDebug || debug != "" {
		env = append(env, "GODEBUG="+debug)
	}
	return env
}
