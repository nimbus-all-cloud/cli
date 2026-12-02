package main

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// nimbusBin is the compiled CLI shared by the end-to-end tests.
var nimbusBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nimbus-cli-build")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	nimbusBin = filepath.Join(dir, "nimbus")
	build := exec.Command("go", "build", "-o", nimbusBin, ".")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build nimbus CLI:", err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// runBin executes the compiled CLI and returns stdout, stderr, and exit code.
func runBin(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var stdout, stderr strings.Builder
	cmd := exec.Command(nimbusBin, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), exitCodeFrom(err)
}

// listWorkdirs returns the nimbus-test-* dirs currently in $TMPDIR.
func listWorkdirs(t *testing.T) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), workdirPrefix) {
			out[e.Name()] = true
		}
	}
	return out
}

const probeSrc = `// Probe run as the child of ` + "`nimbus test`" + `: it asserts the
// emulator environment is present and reachable over HTTP.
package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
)

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "probe: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	endpoint := os.Getenv("NIMBUS_ENDPOINT")
	aws := os.Getenv("AWS_ENDPOINT_URL")
	switch {
	case endpoint == "":
		fatal("NIMBUS_ENDPOINT not set")
	case aws == "":
		fatal("AWS_ENDPOINT_URL not set")
	case !strings.HasPrefix(aws, endpoint):
		fatal("AWS_ENDPOINT_URL %q does not derive from NIMBUS_ENDPOINT %q", aws, endpoint)
	case os.Getenv("AWS_ACCESS_KEY_ID") != "nimbus" || os.Getenv("AWS_SECRET_ACCESS_KEY") != "nimbus":
		fatal("AWS credentials not injected")
	case os.Getenv("AWS_EC2_METADATA_DISABLED") != "true":
		fatal("AWS metadata lookup was not disabled")
	case os.Getenv("AZURE_ENDPOINT") == "" || os.Getenv("GCP_ENDPOINT") == "":
		fatal("azure/gcp endpoints not injected")
	case os.Getenv("NIMBUS_STATE_DIR") == "":
		fatal("NIMBUS_STATE_DIR not set")
	case os.Getenv("NIMBUS_SESSION_ID") == "":
		fatal("NIMBUS_SESSION_ID not set")
	case os.Getenv("TF_IN_AUTOMATION") != "1" || os.Getenv("CHECKPOINT_DISABLE") != "1":
		fatal("Terraform automation environment not injected")
	}
	// AWS endpoint must be reachable: a path-style S3 create→get round trip
	// proves connectivity AND lands in the request inspector (junit evidence).
	req, err := http.NewRequest(http.MethodPut, aws+"nimbus-probe-bucket", nil)
	if err != nil {
		fatal("build create-bucket request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fatal("AWS_ENDPOINT_URL unreachable: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		fatal("create bucket status %d", resp.StatusCode)
	}
	resp, err = http.Get(aws + "nimbus-probe-bucket")
	if err != nil {
		fatal("get bucket: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fatal("get bucket status %d", resp.StatusCode)
	}
	// The emulator itself must be healthy.
	resp, err = http.Get(endpoint + "/api/v1/health")
	if err != nil {
		fatal("health unreachable: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fatal("health status %d", resp.StatusCode)
	}
	fmt.Println("probe ok")
}
`

// TestEndToEndProbe runs `nimbus test --junit ... -- go run probe.go` against
// the real binary and checks the exit code, JUnit evidence, and workdir
// cleanup.
func TestEndToEndProbe(t *testing.T) {
	// The published image starts with authentication enabled. The disposable
	// loopback test instance must remain transparent and require no bootstrap
	// token even when that image-level environment reaches the CLI.
	t.Setenv("NIMBUS_AUTH", "1")
	probeDir := t.TempDir()
	probeFile := filepath.Join(probeDir, "probe.go")
	if err := os.WriteFile(probeFile, []byte(probeSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	junitPath := filepath.Join(t.TempDir(), "junit.xml")
	evidencePath := filepath.Join(t.TempDir(), "evidence.tar.gz")
	before := listWorkdirs(t)

	stdout, stderr, code := runBin(t, "test", "--module", probeDir, "--junit", junitPath, "--evidence", evidencePath, "--", "go", "run", "probe.go")
	t.Logf("stdout:\n%s\nstderr:\n%s", stdout, stderr)
	if code != 0 {
		t.Fatalf("nimbus test exited %d, want 0", code)
	}
	if !strings.Contains(stdout, "probe ok") {
		t.Errorf("probe output missing from stdout")
	}
	if !strings.Contains(stdout, "nimbus: module "+probeDir) {
		t.Errorf("resolved module directory missing from stdout")
	}

	// JUnit evidence: valid XML, suite "nimbus-run", one testcase per request.
	data, err := os.ReadFile(junitPath)
	if err != nil {
		t.Fatalf("read junit: %v", err)
	}
	var suite junitTestSuite
	if err := xml.Unmarshal(data, &suite); err != nil {
		t.Fatalf("junit is not valid XML: %v", err)
	}
	if suite.Name != "nimbus-run" {
		t.Errorf("testsuite name = %q, want nimbus-run", suite.Name)
	}
	if suite.Tests < 1 || len(suite.Cases) != suite.Tests {
		t.Errorf("tests=%d cases=%d, want >=1 and equal", suite.Tests, len(suite.Cases))
	}
	if info, err := os.Stat(evidencePath); err != nil || info.Size() == 0 {
		t.Fatalf("session evidence missing or empty: %v", err)
	}

	// Workdir cleanup: no new nimbus-test-* dirs left behind.
	after := listWorkdirs(t)
	for name := range after {
		if !before[name] {
			t.Errorf("workdir %s leaked (expected cleanup without --keep)", name)
		}
	}
}

func TestForceEphemeralAuthOffRestoresEnvironment(t *testing.T) {
	t.Setenv("NIMBUS_AUTH", "1")
	restore, err := forceEphemeralAuthOff()
	if err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("NIMBUS_AUTH"); got != "0" {
		t.Fatalf("NIMBUS_AUTH = %q, want 0 during the test run", got)
	}
	restore()
	if got := os.Getenv("NIMBUS_AUTH"); got != "1" {
		t.Fatalf("NIMBUS_AUTH = %q, want original value after restore", got)
	}
}

func TestInvalidModuleDirectoryFailsBeforeBoot(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-module")
	_, stderr, code := runBin(t, "test", "--module", missing, "--", "true")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stderr, "module directory") {
		t.Fatalf("stderr does not explain invalid module directory: %s", stderr)
	}
}

// TestExitCodePropagation checks the child's exit code is propagated.
func TestExitCodePropagation(t *testing.T) {
	_, _, code := runBin(t, "test", "--", "sh", "-c", "exit 3")
	if code != 3 {
		t.Fatalf("exit code = %d, want 3", code)
	}
}

// TestTimeout checks a child exceeding --timeout is killed with exit 124.
func TestTimeout(t *testing.T) {
	start := time.Now()
	_, stderr, code := runBin(t, "test", "--timeout", "1s", "--", "sh", "-c", "sleep 30")
	if code != 124 {
		t.Fatalf("exit code = %d, want 124 (stderr: %s)", code, stderr)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("timeout path took %s; child was not killed promptly", elapsed)
	}
}

// TestVersion checks `nimbus version`.
func TestVersion(t *testing.T) {
	stdout, _, code := runBin(t, "version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got := strings.TrimSpace(stdout); got != "nimbus "+version {
		t.Fatalf("version output = %q, want %q", got, "nimbus "+version)
	}
}

// deadPID returns a pid that used to exist and is now reaped.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func writeFakeMeta(t *testing.T, dir string, pid int, started time.Time) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeMeta(dir, workDirMeta{PID: pid, StartedAt: started}); err != nil {
		t.Fatal(err)
	}
}

// TestReap fabricates nimbus-test-* workdirs in various states and checks the
// reaper deletes exactly the stale, ownerless ones — and nothing in dry-run.
func TestReap(t *testing.T) {
	tmp := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)

	staleDead := filepath.Join(tmp, workdirPrefix+"20000101-000000-dead01")
	writeFakeMeta(t, staleDead, deadPID(t), old) // stale + dead → reap
	staleAlive := filepath.Join(tmp, workdirPrefix+"20000101-000000-live01")
	writeFakeMeta(t, staleAlive, os.Getpid(), old) // stale but alive → keep
	freshDead := filepath.Join(tmp, workdirPrefix+"fresh01")
	writeFakeMeta(t, freshDead, deadPID(t), time.Now()) // dead but fresh → keep
	staleNoMeta := filepath.Join(tmp, workdirPrefix+"20000101-000000-nometa1")
	if err := os.MkdirAll(staleNoMeta, 0o755); err != nil { // no meta.json, old
		t.Fatal(err)
	}
	if err := os.Chtimes(staleNoMeta, old, old); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(tmp, "other-dir")
	if err := os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}

	// Dry-run: reports the reapable dirs but deletes nothing.
	var out, errBuf strings.Builder
	if code := reap(tmp, time.Hour, true, &out, &errBuf); code != 0 {
		t.Fatalf("dry-run reap exit %d: %s", code, errBuf.String())
	}
	for _, d := range []string{staleDead, staleNoMeta} {
		if !strings.Contains(out.String(), d) {
			t.Errorf("dry-run output missing %q:\n%s", d, out.String())
		}
	}
	for _, d := range []string{staleDead, staleAlive, freshDead, staleNoMeta, unrelated} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("dry-run removed or lost %s: %v", d, err)
		}
	}

	// Real run: only stale + dead/ownerless dirs are removed.
	out.Reset()
	if code := reap(tmp, time.Hour, false, &out, &errBuf); code != 0 {
		t.Fatalf("reap exit %d: %s", code, errBuf.String())
	}
	for _, d := range []string{staleDead, staleNoMeta} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("expected %s reaped, stat err = %v", d, err)
		}
	}
	for _, d := range []string{staleAlive, freshDead, unrelated} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("expected %s kept, stat err = %v", d, err)
		}
	}
	if !strings.Contains(out.String(), "reaped 2 workdir(s)") {
		t.Errorf("summary line unexpected:\n%s", out.String())
	}
}
