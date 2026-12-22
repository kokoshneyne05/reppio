// Package ishlauncher implements the localhost HTTP launcher used to start
// Appleseum on demand inside iSH without running the server at shell login.
package ishlauncher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"appleseum/backend/internal/netcompat"
)

const (
	DefAddr       = "127.0.0.1:27419"
	DefTargetAddr = "127.0.0.1:8080"
	DefIdleArg    = "5m"
	HeaderName    = "X-Appleseum-Launcher"
	HeaderValue   = "1"
	DefPidPath    = "/tmp/appleseum-ish-launcher.pid"
)

const (
	defStartTimeout    = 30 * time.Second
	defProbeInterval   = 100 * time.Millisecond
	defProbeTimeout    = time.Second
	defReadHeaderLimit = 5 * time.Second
	defIdleConnTimeout = 30 * time.Second
	defShutdownTimeout = 5 * time.Second
	maxHeaderBytes     = 4_096
	maxStderrTailBytes = 4_096
)

// Config configures the localhost HTTP launcher.
type Config struct {
	Addr          string
	TargetAddr    string
	Executable    string
	ArgsFile      string
	IdleArg       string
	PidPath       string
	StartTimeout  time.Duration
	ProbeInterval time.Duration
	ProbeClient   *http.Client
}

func (c Config) withDefaults() (Config, error) {
	if c.Addr == "" {
		c.Addr = DefAddr
	}
	if c.TargetAddr == "" {
		c.TargetAddr = DefTargetAddr
	}
	if c.Executable == "" {
		exe, err := os.Executable()
		if err != nil {
			return c, fmt.Errorf("locate executable: %w", err)
		}
		c.Executable = exe
	}
	if c.ArgsFile == "" {
		c.ArgsFile = DefArgsPath()
	}
	if c.IdleArg == "" {
		c.IdleArg = DefIdleArg
	}
	if c.StartTimeout <= 0 {
		c.StartTimeout = defStartTimeout
	}
	if c.ProbeInterval <= 0 {
		c.ProbeInterval = defProbeInterval
	}
	if c.ProbeClient == nil {
		c.ProbeClient = &http.Client{
			Timeout:   defProbeTimeout,
			Transport: &http.Transport{DisableKeepAlives: true},
		}
	}
	return c, nil
}

type childProcess struct {
	done chan struct{}
	err  error
}

type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(bytes.Clone(t.buf)))
}

// Server handles local launcher HTTP requests and manages the child appleseum process.
type Server struct {
	cfg          Config
	expectedHost string

	startMu sync.Mutex
	child   *childProcess
}

// New creates a launcher Server for cfg.
func New(cfg Config) (*Server, error) {
	resolved, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	return &Server{cfg: resolved, expectedHost: resolved.Addr}, nil
}

// Handler returns the launcher HTTP handler enforcing localhost Host and header checks.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/start", s.handleStart)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.expectedHost {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.WriteString(w, "ok\n")
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		http.Error(w, "browser requests are not allowed", http.StatusForbidden)
		return
	}
	if r.Header.Get(HeaderName) != HeaderValue {
		http.Error(w, "missing launcher header", http.StatusForbidden)
		return
	}
	if err := s.ensureStarted(r.Context()); err != nil {
		log.Printf("iSH launcher start failed: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok\n")
}

func (s *Server) ensureStarted(ctx context.Context) error {
	s.startMu.Lock()
	defer s.startMu.Unlock()

	if s.probeHealth(ctx) {
		return nil
	}

	child := s.runningChild()
	if child == nil {
		var err error
		child, err = s.spawnChild()
		if err != nil {
			return err
		}
		s.child = child
	}

	deadlineCtx, cancel := context.WithTimeout(ctx, s.cfg.StartTimeout)
	defer cancel()

	ticker := time.NewTicker(s.cfg.ProbeInterval)
	defer ticker.Stop()

	for {
		if s.probeHealth(deadlineCtx) {
			return nil
		}
		select {
		case <-child.done:
			s.child = nil
			if child.err != nil {
				return child.err
			}
			return errors.New("appleseum exited before becoming ready")
		case <-deadlineCtx.Done():
			return fmt.Errorf("appleseum did not become ready: %w", deadlineCtx.Err())
		case <-ticker.C:
		}
	}
}

func (s *Server) runningChild() *childProcess {
	if s.child == nil {
		return nil
	}
	select {
	case <-s.child.done:
		s.child = nil
		return nil
	default:
		return s.child
	}
}

func (s *Server) spawnChild() (*childProcess, error) {
	userArgs, err := LoadArgs(s.cfg.ArgsFile)
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, 2+len(userArgs))
	args = append(args, "--idle-timeout", s.cfg.IdleArg)
	args = append(args, userArgs...)

	return startChildProcess(s.cfg.Executable, args, childEnv(os.Environ()))
}

func (s *Server) probeHealth(ctx context.Context) bool {
	probeCtx, cancel := context.WithTimeout(ctx, defProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://"+s.cfg.TargetAddr+"/api/health", nil)
	if err != nil {
		return false
	}
	resp, err := s.cfg.ProbeClient.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// Run starts the HTTP launcher until ctx is canceled. If the configured address is
// already bound, Run assumes another launcher instance is active and returns nil.
func Run(ctx context.Context, cfg Config) error {
	signal.Ignore(syscall.SIGHUP)
	if cfg.Addr == "" {
		cfg.Addr = DefAddr
	}
	if cfg.PidPath == "" {
		cfg.PidPath = DefPidPath
	}

	listener, err := netcompat.Listen("tcp", cfg.Addr)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil
		}
		return fmt.Errorf("listen %s: %w", cfg.Addr, err)
	}
	defer listener.Close()

	cfg.Addr = listener.Addr().String()
	srv, err := New(cfg)
	if err != nil {
		return err
	}

	removePid, err := writePidFile(cfg.PidPath, os.Getpid())
	if err != nil {
		return err
	}
	defer removePid()

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: defReadHeaderLimit,
		IdleTimeout:       defIdleConnTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- httpServer.Serve(listener)
	}()
	log.Printf("iSH launcher listening on http://%s", cfg.Addr)

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), defShutdownTimeout)
		defer cancel()
		_ = httpServer.Shutdown(shutCtx)
		return nil
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func writePidFile(path string, pid int) (func(), error) {
	if path == "" || path == "-" {
		return func() {}, nil
	}
	content := strconv.Itoa(pid) + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return nil, fmt.Errorf("write pid file %s: %w", path, err)
	}
	return func() {
		data, err := os.ReadFile(path)
		if err == nil && strings.TrimSpace(string(data)) == strconv.Itoa(pid) {
			_ = os.Remove(path)
		}
	}, nil
}
