package scripts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func buildTestTarGz(t *testing.T, name string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func setupFakeIshEnv(t *testing.T, archiveBytes []byte, failArchiveAttempts int) (binDir, installDir, homeDir string) {
	t.Helper()
	return setupFakeIshEnvVersion(t, "v1.3.0", archiveBytes, failArchiveAttempts)
}

func setupFakeIshEnvVersion(t *testing.T, version string, archiveBytes []byte, failArchiveAttempts int) (binDir, installDir, homeDir string) {
	t.Helper()
	root := t.TempDir()
	binDir = filepath.Join(root, "bin")
	installDir = filepath.Join(root, "install")
	homeDir = filepath.Join(root, "home")
	fixturesDir := filepath.Join(root, "fixtures")
	for _, dir := range []string{binDir, installDir, homeDir, fixturesDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"sh", "mktemp", "sha256sum", "tar", "gzip", "mkdir", "chmod", "mv", "rm", "cat"} {
		target, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("missing host tool %s: %v", tool, err)
		}
		if err := os.Symlink(target, filepath.Join(binDir, tool)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(binDir, "sleep"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	archiveName := fmt.Sprintf("appleseum-%s-ios-ish.tar.gz", version)
	archivePath := filepath.Join(fixturesDir, archiveName)
	if err := os.WriteFile(archivePath, archiveBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archiveBytes)
	sumsContent := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)
	sumsPath := filepath.Join(fixturesDir, "SHA256SUMS")
	if err := os.WriteFile(sumsPath, []byte(sumsContent), 0o644); err != nil {
		t.Fatal(err)
	}

	unameScript := `#!/bin/sh
case "${1:-}" in
  -s) printf 'Linux\n' ;;
  -m) printf 'i686\n' ;;
  -o) printf 'Linux\n' ;;
  *) printf 'Linux\n' ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "uname"), []byte(unameScript), 0o755); err != nil {
		t.Fatal(err)
	}

	countFile := filepath.Join(root, "archive-attempts")
	wgetScript := fmt.Sprintf(`#!/bin/sh
out=""
url=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -q) shift ;;
    -T) shift 2 ;;
    -O) out="$2"; shift 2 ;;
    *) url="$1"; shift ;;
  esac
done
case "$url" in
  http://127.0.0.1:27419/health)
    exit 0
    ;;
  */SHA256SUMS)
    cat %q >"$out"
    exit 0
    ;;
  */%s)
    n=0
    if [ -f %q ]; then
      read -r n <%q || n=0
    fi
    n=$((n + 1))
    printf '%%s\n' "$n" >%q
    if [ "$n" -le %d ]; then
      printf 'partial-corrupt-data' >"$out"
      exit 1
    fi
    cat %q >"$out"
    exit 0
    ;;
esac
exit 1
`, sumsPath, archiveName, countFile, countFile, countFile, failArchiveAttempts, archivePath)
	if err := os.WriteFile(filepath.Join(binDir, "wget"), []byte(wgetScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return binDir, installDir, homeDir
}

func runUnixInstallerWithEnv(t *testing.T, pathEnv, binDir, installDir, homeDir string, extraEnv []string) (string, string, error) {
	t.Helper()
	scriptPath := filepath.Join("..", "install", "unix.sh")
	shPath := filepath.Join(binDir, "sh")
	cmd := exec.Command(shPath, scriptPath)
	cmd.Env = append([]string{
		"PATH=" + pathEnv,
		"HOME=" + homeDir,
		"APPLESEUM_INSTALL_DIR=" + installDir,
	}, extraEnv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func runUnixInstallerWithPath(t *testing.T, pathEnv, binDir, installDir, homeDir string) (string, string, error) {
	t.Helper()
	return runUnixInstallerWithEnv(t, pathEnv, binDir, installDir, homeDir, nil)
}

func runUnixInstaller(t *testing.T, binDir, installDir, homeDir string) (string, string, error) {
	t.Helper()
	return runUnixInstallerWithPath(t, binDir, binDir, installDir, homeDir)
}

func TestUnixInstallerRetriesWgetOnTransientFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	payload := []byte("#!/bin/sh\necho synthetic-appleseum\n")
	archive := buildTestTarGz(t, "appleseum", payload)
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 2)

	stdout, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir)
	if err != nil {
		t.Fatalf("installer failed after retries: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	for _, want := range []string{"retrying (1/3)", "retrying (2/3)"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("missing retry message %q in stderr:\n%s", want, stderr)
		}
	}
	if !strings.Contains(stdout, "Installing appleseum-v1.3.0 (ios-ish)") || !strings.Contains(stdout, "Installed:") {
		t.Fatalf("unexpected installer stdout:\n%s", stdout)
	}
	installed, err := os.ReadFile(filepath.Join(installDir, "appleseum"))
	if err != nil || !bytes.Equal(installed, payload) {
		t.Fatalf("installed binary mismatch: err=%v len=%d", err, len(installed))
	}
}

func TestUnixInstallerPrintsIshCurlHintAfterWgetRetriesExhausted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	archive := buildTestTarGz(t, "appleseum", []byte("unused"))
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 10)

	stdout, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir)
	if err == nil {
		t.Fatalf("expected installer failure\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
	for _, want := range []string{"retrying (1/3)", "retrying (2/3)", "retrying (3/3)", "apk add curl", "Could not download appleseum-v1.3.0-ios-ish.tar.gz"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("missing %q in stderr:\n%s", want, stderr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(installDir, "appleseum")); !os.IsNotExist(statErr) {
		t.Fatalf("failed download created target binary: %v", statErr)
	}
}

func TestUnixInstallerPrintsRunCommandOnUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	payload := []byte("#!/bin/sh\necho synthetic-appleseum\n")
	archive := buildTestTarGz(t, "appleseum", payload)
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 0)
	dest := filepath.Join(installDir, "appleseum")

	if _, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir); err != nil {
		t.Fatalf("initial install failed: %v\nstderr:\n%s", err, stderr)
	}

	stdout, stderr, err := runUnixInstaller(t, binDir, installDir, homeDir)
	if err != nil {
		t.Fatalf("update off PATH failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	for _, want := range []string{
		"Updated: " + dest,
		"Optional: add " + installDir + " to PATH to run appleseum directly.",
		"Data was not changed. If you used --data, keep the same path when starting Appleseum.",
		fmt.Sprintf("Run: %s", dest),
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %q in update stdout (off PATH):\n%s", want, stdout)
		}
	}

	pathWithInstallDir := installDir + string(os.PathListSeparator) + binDir
	stdout, stderr, err = runUnixInstallerWithPath(t, pathWithInstallDir, binDir, installDir, homeDir)
	if err != nil {
		t.Fatalf("update on PATH failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	for _, want := range []string{
		"Updated: " + dest,
		"Data was not changed. If you used --data, keep the same path when starting Appleseum.",
		"Run: appleseum",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %q in update stdout (on PATH):\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "Optional: add ") {
		t.Fatalf("unexpected PATH hint when installDir is on PATH:\n%s", stdout)
	}
}

func setupRealIshRoot(t *testing.T, withProfileDir bool) string {
	t.Helper()
	ishRoot := filepath.Join(t.TempDir(), "ish-root")
	for _, sub := range []string{"proc/ish", "tmp"} {
		if err := os.MkdirAll(filepath.Join(ishRoot, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(ishRoot, "proc/ish/version"), []byte("iSH 1.3.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if withProfileDir {
		if err := os.MkdirAll(filepath.Join(ishRoot, "etc/profile.d"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return ishRoot
}

func TestUnixInstallerConfiguresIshLauncherAndRestartsOnUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	ishRoot := setupRealIshRoot(t, true)
	launchLog := filepath.Join(ishRoot, "launch.log")
	payload := []byte(fmt.Sprintf("#!/bin/sh\nprintf '%%s|%%s|%%s\\n' \"$GOMAXPROCS\" \"$GODEBUG\" \"$*\" >>%q\n", launchLog))
	archive := buildTestTarGz(t, "appleseum", payload)
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 0)

	stdout, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot})
	if err != nil {
		t.Fatalf("iSH install failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	for _, want := range []string{
		"iSH launcher is ready.",
		"One-tap launch: https://www.icloud.com/shortcuts/d829e2819b2546a895799159647b5ae9",
		"Add the shortcut and pin it to your Home Screen.",
		"Or manually:\nRun:",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %q in iSH stdout:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "Direct shortcut file") {
		t.Fatalf("unexpected direct shortcut line in stdout:\n%s", stdout)
	}
	profileScript, err := os.ReadFile(filepath.Join(ishRoot, "etc/profile.d/appleseum-launcher.sh"))
	if err != nil {
		t.Fatalf("missing profile.d launcher script: %v", err)
	}
	dest := filepath.Join(installDir, "appleseum")
	if !strings.Contains(string(profileScript), fmt.Sprintf("'%s' --launcher=ish", dest)) {
		t.Fatalf("unexpected profile.d script:\n%s", profileScript)
	}

	var logBytes []byte
	for range 50 {
		if logBytes, err = os.ReadFile(launchLog); err == nil && len(logBytes) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(string(logBytes), "1|madvdontneed=0,asyncpreemptoff=1|--launcher=ish") {
		t.Fatalf("launcher not invoked as expected: %q", string(logBytes))
	}

	// Simulate an old running launcher via PID file and verify update stops it.
	sleepCmd := exec.Command("/bin/sleep", "30")
	if err := sleepCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sleepCmd.Process != nil {
			_ = sleepCmd.Process.Kill()
			_ = sleepCmd.Wait()
		}
	})
	pidPath := filepath.Join(ishRoot, "tmp/appleseum-ish-launcher.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(sleepCmd.Process.Pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot}); err != nil {
		t.Fatalf("iSH update failed: %v\nstderr:\n%s", err, stderr)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- sleepCmd.Wait() }()
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("old launcher PID was not terminated on update")
	}
	_ = syscall.Kill(sleepCmd.Process.Pid, 0)
}

func TestUnixInstallerProfileFallbackAndOptOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	ishRoot := setupRealIshRoot(t, false)
	launchLog := filepath.Join(ishRoot, "launch.log")
	payload := []byte(fmt.Sprintf("#!/bin/sh\nprintf 'started\\n' >>%q\n", launchLog))
	archive := buildTestTarGz(t, "appleseum", payload)
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 0)

	existingProfile := "export FOO=bar\n"
	if err := os.WriteFile(filepath.Join(homeDir, ".profile"), []byte(existingProfile), 0o644); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if _, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot}); err != nil {
			t.Fatalf("fallback install failed: %v\nstderr:\n%s", err, stderr)
		}
	}
	profileBytes, err := os.ReadFile(filepath.Join(homeDir, ".profile"))
	if err != nil {
		t.Fatal(err)
	}
	profileText := string(profileBytes)
	if !strings.Contains(profileText, "export FOO=bar") {
		t.Fatalf("existing .profile content lost:\n%s", profileText)
	}
	if got := strings.Count(profileText, "# >>> Appleseum iSH launcher >>>"); got != 1 {
		t.Fatalf("expected exactly 1 launcher block in .profile, got %d:\n%s", got, profileText)
	}

	// Opt-out via APPLESEUM_ISH_LAUNCHER=0 skips profile setup and launch even in iSH.
	optOutRoot := setupRealIshRoot(t, true)
	optOutLog := filepath.Join(optOutRoot, "launch.log")
	optOutPayload := []byte(fmt.Sprintf("#!/bin/sh\nprintf 'started\\n' >>%q\n", optOutLog))
	optOutArchive := buildTestTarGz(t, "appleseum", optOutPayload)
	binDir2, installDir2, homeDir2 := setupFakeIshEnv(t, optOutArchive, 0)
	stdout, stderr, err := runUnixInstallerWithEnv(t, binDir2, binDir2, installDir2, homeDir2, []string{
		"APPLESEUM_ISH_ROOT=" + optOutRoot,
		"APPLESEUM_ISH_LAUNCHER=0",
	})
	if err != nil {
		t.Fatalf("opt-out install failed: %v\nstderr:\n%s", err, stderr)
	}
	if strings.Contains(stdout, "iSH launcher is ready") || strings.Contains(stdout, "Or manually:") {
		t.Fatalf("unexpected launcher output when opted out:\n%s", stdout)
	}
	if _, err := os.Stat(filepath.Join(optOutRoot, "etc/profile.d/appleseum-launcher.sh")); !os.IsNotExist(err) {
		t.Fatalf("profile.d script created despite APPLESEUM_ISH_LAUNCHER=0: %v", err)
	}
	if _, err := os.Stat(optOutLog); !os.IsNotExist(err) {
		t.Fatalf("launcher started despite APPLESEUM_ISH_LAUNCHER=0: %v", err)
	}

	// Re-running with APPLESEUM_ISH_LAUNCHER=0 after an enabled install stops the
	// running launcher and removes both profile.d and .profile autostart blocks.
	if _, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{
		"APPLESEUM_ISH_ROOT=" + ishRoot,
		"APPLESEUM_ISH_LAUNCHER=0",
	}); err != nil {
		t.Fatalf("disable fallback install failed: %v\nstderr:\n%s", err, stderr)
	}
	profileBytes, err = os.ReadFile(filepath.Join(homeDir, ".profile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(profileBytes), "export FOO=bar") || strings.Contains(string(profileBytes), "Appleseum iSH launcher") {
		t.Fatalf("unexpected .profile after opt-out:\n%s", profileBytes)
	}

	// Profile.d + running PID cleanup on opt-out.
	if _, stderr, err := runUnixInstallerWithEnv(t, binDir2, binDir2, installDir2, homeDir2, []string{
		"APPLESEUM_ISH_ROOT=" + optOutRoot,
	}); err != nil {
		t.Fatalf("enable profile.d install failed: %v\nstderr:\n%s", err, stderr)
	}
	if err := os.Remove(optOutLog); err != nil {
		t.Fatal(err)
	}
	sleepCmd := exec.Command("/bin/sleep", "30")
	if err := sleepCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sleepCmd.Process != nil {
			_ = sleepCmd.Process.Kill()
			_ = sleepCmd.Wait()
		}
	})
	pidPath := filepath.Join(optOutRoot, "tmp/appleseum-ish-launcher.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(sleepCmd.Process.Pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := runUnixInstallerWithEnv(t, binDir2, binDir2, installDir2, homeDir2, []string{
		"APPLESEUM_ISH_ROOT=" + optOutRoot,
		"APPLESEUM_ISH_LAUNCHER=0",
	}); err != nil {
		t.Fatalf("disable profile.d install failed: %v\nstderr:\n%s", err, stderr)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- sleepCmd.Wait() }()
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("running launcher PID was not terminated on opt-out")
	}
	if _, err := os.Stat(filepath.Join(optOutRoot, "etc/profile.d/appleseum-launcher.sh")); !os.IsNotExist(err) {
		t.Fatalf("profile.d script was not removed on opt-out: %v", err)
	}
	if _, err := os.Stat(optOutLog); !os.IsNotExist(err) {
		t.Fatalf("launcher restarted during opt-out: %v", err)
	}
}

func TestUnixInstallerCleansStaleProfileBlockAndWarnsOnFailedHealthProbe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	// Start in fallback mode (no profile.d), then create profile.d and verify the stale .profile block is removed.
	ishRoot := setupRealIshRoot(t, false)
	archive := buildTestTarGz(t, "appleseum", []byte("#!/bin/sh\nexit 0\n"))
	binDir, installDir, homeDir := setupFakeIshEnv(t, archive, 0)
	if err := os.WriteFile(filepath.Join(homeDir, ".profile"), []byte("export KEEP=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot}); err != nil {
		t.Fatalf("fallback install failed: %v\nstderr:\n%s", err, stderr)
	}
	if err := os.MkdirAll(filepath.Join(ishRoot, "etc/profile.d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot}); err != nil {
		t.Fatalf("upgrade to profile.d failed: %v\nstderr:\n%s", err, stderr)
	}
	profileBytes, err := os.ReadFile(filepath.Join(homeDir, ".profile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(profileBytes), "export KEEP=1") || strings.Contains(string(profileBytes), "Appleseum iSH launcher") {
		t.Fatalf("stale block remained in .profile after profile.d install:\n%s", profileBytes)
	}

	// Simulate failed /health probe and verify no false "iSH launcher is ready." is printed.
	wgetPath := filepath.Join(binDir, "wget")
	wgetBytes, err := os.ReadFile(wgetPath)
	if err != nil {
		t.Fatal(err)
	}
	failingWget := strings.Replace(string(wgetBytes), "http://127.0.0.1:27419/health)\n    exit 0", "http://127.0.0.1:27419/health)\n    exit 1", 1)
	if err := os.WriteFile(wgetPath, []byte(failingWget), 0o755); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot})
	if err != nil {
		t.Fatalf("install with failing health probe failed: %v\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "Warning: iSH launcher did not respond on 127.0.0.1:27419") {
		t.Fatalf("expected launcher warning in stderr:\n%s", stderr)
	}
	if strings.Contains(stdout, "iSH launcher is ready.") {
		t.Fatalf("must not claim launcher is ready when health probe failed:\n%s", stdout)
	}
	if !strings.Contains(stdout, "One-tap launch:") || !strings.Contains(stdout, "Or manually:\nRun:") {
		t.Fatalf("expected shortcut and manual launch hints even on probe warning:\n%s", stdout)
	}
}

func TestUnixInstallerSkipsIshLauncherForReleasesUpTo120(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	for _, ver := range []string{"v1.2.0", "v1.2.0-dev.1"} {
		ishRoot := setupRealIshRoot(t, true)
		launchLog := filepath.Join(ishRoot, "launch.log")
		payload := []byte(fmt.Sprintf("#!/bin/sh\nprintf 'started\\n' >>%q\n", launchLog))
		archive := buildTestTarGz(t, "appleseum", payload)
		binDir, installDir, homeDir := setupFakeIshEnvVersion(t, ver, archive, 0)

		stdout, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot})
		if err != nil {
			t.Fatalf("%s install failed: %v\nstdout:\n%s\nstderr:\n%s", ver, err, stdout, stderr)
		}
		for _, unwanted := range []string{"iSH launcher is ready", "One-tap launch:", "Or manually:"} {
			if strings.Contains(stdout, unwanted) {
				t.Fatalf("%s unexpectedly printed %q:\n%s", ver, unwanted, stdout)
			}
		}
		if strings.Contains(stderr, "Warning: iSH launcher") {
			t.Fatalf("%s unexpectedly printed launcher warning:\n%s", ver, stderr)
		}
		if _, err := os.Stat(filepath.Join(ishRoot, "etc/profile.d/appleseum-launcher.sh")); !os.IsNotExist(err) {
			t.Fatalf("%s unexpectedly created profile.d launcher script: %v", ver, err)
		}
		if _, err := os.Stat(launchLog); !os.IsNotExist(err) {
			t.Fatalf("%s unexpectedly invoked launcher: %v", ver, err)
		}
	}

	// Patch releases after 1.2.0 enable the iSH launcher.
	ishRoot := setupRealIshRoot(t, true)
	archive := buildTestTarGz(t, "appleseum", []byte("#!/bin/sh\nexit 0\n"))
	binDir, installDir, homeDir := setupFakeIshEnvVersion(t, "v1.2.1", archive, 0)
	stdout, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{"APPLESEUM_ISH_ROOT=" + ishRoot})
	if err != nil {
		t.Fatalf("v1.2.1 install failed: %v\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "iSH launcher is ready.") || !strings.Contains(stdout, "One-tap launch:") {
		t.Fatalf("v1.2.1 did not configure iSH launcher:\n%s", stdout)
	}
	if _, err := os.Stat(filepath.Join(ishRoot, "etc/profile.d/appleseum-launcher.sh")); err != nil {
		t.Fatalf("v1.2.1 missing profile.d launcher script: %v", err)
	}
}

func TestUnixInstallerCustomTag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell installer test")
	}
	payload := []byte("#!/bin/sh\necho dev-binary\n")
	archive := buildTestTarGz(t, "appleseum", payload)
	binDir, installDir, homeDir := setupFakeIshEnvVersion(t, "v1.2.1", archive, 0)

	// Log requested URLs via wget wrapper in a PATH without jq.
	urlLog := filepath.Join(t.TempDir(), "urls.log")
	wgetPath := filepath.Join(binDir, "wget")
	wgetBytes, err := os.ReadFile(wgetPath)
	if err != nil {
		t.Fatal(err)
	}
	loggedWget := strings.Replace(
		string(wgetBytes),
		"case \"$url\" in",
		fmt.Sprintf("printf '%%s\\n' \"$url\" >>%q\ncase \"$url\" in", urlLog),
		1,
	)
	if err := os.WriteFile(wgetPath, []byte(loggedWget), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, err := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{
		"APPLESEUM_TAG=appleseum-dev-v1.2.1",
	})
	if err != nil {
		t.Fatalf("custom tag install failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	if !strings.Contains(stdout, "Installing appleseum-dev-v1.2.1 (ios-ish)") {
		t.Fatalf("expected custom tag install banner, got stdout:\n%s", stdout)
	}
	installed, err := os.ReadFile(filepath.Join(installDir, "appleseum"))
	if err != nil || !bytes.Equal(installed, payload) {
		t.Fatalf("installed binary mismatch: err=%v len=%d", err, len(installed))
	}
	urlsBytes, err := os.ReadFile(urlLog)
	if err != nil {
		t.Fatal(err)
	}
	urls := string(urlsBytes)
	for _, want := range []string{
		"https://github.com/hyperion-cs/appleseum/releases/download/appleseum-dev-v1.2.1/SHA256SUMS",
		"https://github.com/hyperion-cs/appleseum/releases/download/appleseum-dev-v1.2.1/appleseum-v1.2.1-ios-ish.tar.gz",
	} {
		if !strings.Contains(urls, want) {
			t.Fatalf("missing requested URL %q in log:\n%s", want, urls)
		}
	}

	for _, bad := range []string{"../evil", "foo/bar", "bad tag", ".dot", "a..b", "bad?x=1"} {
		_, badStderr, badErr := runUnixInstallerWithEnv(t, binDir, binDir, installDir, homeDir, []string{
			"APPLESEUM_TAG=" + bad,
		})
		if badErr == nil || !strings.Contains(badStderr, "Invalid APPLESEUM_TAG:") {
			t.Fatalf("expected Invalid APPLESEUM_TAG failure for %q, got err=%v stderr:\n%s", bad, badErr, badStderr)
		}
	}
}
