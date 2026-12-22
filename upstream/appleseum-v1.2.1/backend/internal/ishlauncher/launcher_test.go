package ishlauncher

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("APPLESEUM_LAUNCHER_HELPER") != "1" {
		return
	}
	addr := os.Getenv("APPLESEUM_HELPER_ADDR")
	argsLog := os.Getenv("APPLESEUM_HELPER_ARGS_LOG")
	mode := os.Getenv("APPLESEUM_HELPER_MODE")

	if argsLog != "" {
		childArgs := os.Args[1:]
		if idx := slices.Index(childArgs, "--"); idx >= 0 {
			childArgs = childArgs[idx+1:]
		}
		payload := fmt.Sprintf("GOMAXPROCS=%s\nGODEBUG=%s\nARGS=%s\n",
			os.Getenv("GOMAXPROCS"),
			os.Getenv("GODEBUG"),
			strings.Join(childArgs, "|"),
		)
		_ = os.WriteFile(argsLog, []byte(payload), 0o600)
	}

	if mode == "fail" {
		fmt.Fprintln(os.Stderr, "simulated startup error")
		os.Exit(2)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := &http.Server{Handler: mux}
	go func() {
		_ = srv.Serve(listener)
	}()

	life := 250 * time.Millisecond
	if mode == "stay" {
		life = 2 * time.Second
	}
	time.Sleep(life)
	_ = srv.Close()
	os.Exit(0)
}

func TestLoadArgs(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.args")
	args, err := LoadArgs(missing)
	if err != nil || len(args) != 0 {
		t.Fatalf("missing file: args=%v err=%v", args, err)
	}

	valid := filepath.Join(dir, "valid.args")
	content := "# comment\n\n--localhost-resolver=nip --settings\n--data \"/tmp/my data\"\n--idle-timeout '10m'\n"
	if err := os.WriteFile(valid, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	args, err = LoadArgs(valid)
	if err != nil {
		t.Fatalf("valid file error: %v", err)
	}
	want := []string{"--localhost-resolver=nip", "--settings", "--data", "/tmp/my data", "--idle-timeout", "10m"}
	if !slices.Equal(args, want) {
		t.Fatalf("args = %v, want %v", args, want)
	}

	for _, bad := range []string{"--http 9090\n", "-http=9090\n", "--launcher=ish\n", "--data \"unclosed\n"} {
		badPath := filepath.Join(dir, "bad.args")
		if err := os.WriteFile(badPath, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadArgs(badPath); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestHandlerSecurityChecks(t *testing.T) {
	srv, err := New(Config{Addr: "127.0.0.1:27419", Executable: "/nonexistent", ArgsFile: filepath.Join(t.TempDir(), "none")})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	doReq := func(method, target, host string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		req.Host = host
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := doReq(http.MethodGet, "/health", "127.0.0.1:27419", nil); rec.Code != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/health", "evil.local:27419", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong Host = %d, want 403", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/health", "localhost:27419", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("localhost Host = %d, want 403", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/start", "127.0.0.1:27419", map[string]string{HeaderName: HeaderValue}); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /start = %d, want 405", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/start", "127.0.0.1:27419", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("POST /start without header = %d, want 403", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/start", "127.0.0.1:27419", map[string]string{
		HeaderName: HeaderValue,
		"Origin":   "http://127.0.0.1:8080",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("POST /start with Origin = %d, want 403", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/start", "127.0.0.1:27419", map[string]string{
		HeaderName:       HeaderValue,
		"Sec-Fetch-Site": "same-origin",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("POST /start with Sec-Fetch-Site = %d, want 403", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/unknown", "127.0.0.1:27419", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("GET /unknown = %d, want 404", rec.Code)
	}
}

func freePortAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func TestEnsureStartedSpawnsDeduplicatesAndRespawns(t *testing.T) {
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	targetAddr := freePortAddr(t)
	argsFile := filepath.Join(tmp, "launcher.args")
	if err := os.WriteFile(argsFile, []byte("--localhost-resolver=nip\n--settings\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	argsLog := filepath.Join(tmp, "child.log")

	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	t.Setenv("APPLESEUM_LAUNCHER_HELPER", "1")
	t.Setenv("APPLESEUM_HELPER_ADDR", targetAddr)
	t.Setenv("APPLESEUM_HELPER_ARGS_LOG", argsLog)
	t.Setenv("APPLESEUM_HELPER_MODE", "stay")
	t.Setenv("GOMAXPROCS", "1")
	t.Setenv("GODEBUG", "gctrace=0")

	srv, err := New(Config{
		Addr:          "127.0.0.1:27419",
		TargetAddr:    targetAddr,
		Executable:    testBin,
		ArgsFile:      argsFile,
		StartTimeout:  5 * time.Second,
		ProbeInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Override helper args by wrapping spawn test via executable flag?
	// Standard Go TestHelperProcess requires "-test.run=^TestHelperProcess$" in args.
	// Wait: launcher passes "--idle-timeout 5m ..." to Executable, so let's verify via a tiny shell wrapper!
	wrapper := filepath.Join(tmp, "wrapper.sh")
	script := fmt.Sprintf("#!/bin/sh\nexec %q -test.run=^TestHelperProcess$ -- \"$@\"\n", testBin)
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.cfg.Executable = wrapper

	var wg sync.WaitGroup
	var okCount atomic.Int32
	for range 4 {
		wg.Go(func() {
			if err := srv.ensureStarted(context.Background()); err == nil {
				okCount.Add(1)
			} else {
				t.Errorf("concurrent ensureStarted failed: %v", err)
			}
		})
	}
	wg.Wait()
	if okCount.Load() != 4 {
		t.Fatalf("okCount = %d, want 4", okCount.Load())
	}

	logBytes, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	for _, want := range []string{
		"GOMAXPROCS=2",
		"madvdontneed=0",
		"asyncpreemptoff=1",
		"gctrace=0",
		"--idle-timeout|5m|--localhost-resolver=nip|--settings",
	} {
		if !strings.Contains(logText, want) {
			t.Fatalf("child log missing %q:\n%s", want, logText)
		}
	}

	// Early failure test.
	t.Setenv("APPLESEUM_HELPER_MODE", "fail")
	failSrv, err := New(Config{
		Addr:          "127.0.0.1:27419",
		TargetAddr:    freePortAddr(t),
		Executable:    wrapper,
		ArgsFile:      filepath.Join(tmp, "empty"),
		StartTimeout:  5 * time.Second,
		ProbeInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := failSrv.ensureStarted(context.Background()); err == nil || !strings.Contains(err.Error(), "simulated startup error") {
		t.Fatalf("expected fast stderr failure, got: %v", err)
	}
	if time.Since(start) >= 2*time.Second {
		t.Fatalf("fail-fast took too long: %s", time.Since(start))
	}

	// Respawn after child exits: short-lived child exits, next ensureStarted starts a new one.
	respawnTarget := freePortAddr(t)
	t.Setenv("APPLESEUM_HELPER_ADDR", respawnTarget)
	t.Setenv("APPLESEUM_HELPER_MODE", "short")
	respawnSrv, err := New(Config{
		Addr:          "127.0.0.1:27419",
		TargetAddr:    respawnTarget,
		Executable:    wrapper,
		ArgsFile:      filepath.Join(tmp, "empty"),
		StartTimeout:  5 * time.Second,
		ProbeInterval: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := respawnSrv.ensureStarted(context.Background()); err != nil {
		t.Fatalf("first short ensureStarted failed: %v", err)
	}
	firstChild := respawnSrv.child
	select {
	case <-firstChild.done:
	case <-time.After(2 * time.Second):
		t.Fatal("short helper child did not exit")
	}
	if err := respawnSrv.ensureStarted(context.Background()); err != nil {
		t.Fatalf("respawn ensureStarted failed: %v", err)
	}
	if respawnSrv.child == firstChild {
		t.Fatal("expected a new child process on respawn")
	}
	select {
	case <-respawnSrv.child.done:
	case <-time.After(2 * time.Second):
		t.Fatal("second short helper child did not exit")
	}
}

func TestRunDuplicatePortExitsZeroAndWritesPidFile(t *testing.T) {
	tmp := t.TempDir()
	pidPath := filepath.Join(tmp, "launcher.pid")
	addr := freePortAddr(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Config{Addr: addr, PidPath: pidPath, Executable: "/bin/true"})
	}()

	var pidBytes []byte
	for range 50 {
		var err error
		if pidBytes, err = os.ReadFile(pidPath); err == nil && len(pidBytes) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.TrimSpace(string(pidBytes)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("pid file = %q, want %d", string(pidBytes), os.Getpid())
	}

	// Second Run on the same address must return nil cleanly without deleting the first PID file.
	if err := Run(ctx, Config{Addr: addr, PidPath: pidPath, Executable: "/bin/true"}); err != nil {
		t.Fatalf("duplicate Run returned error: %v", err)
	}

	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/health", nil)
	resp, err := (&http.Client{Timeout: time.Second}).Do(req)
	if err != nil {
		t.Fatalf("health request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}

	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned error: %v", err)
	}
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatalf("pid file still exists after shutdown: %v", err)
	}
}
