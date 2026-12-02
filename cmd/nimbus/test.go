package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/app"
	"github.com/nimbus-all-cloud/emulator/pkg/db"
	"github.com/nimbus-all-cloud/emulator/pkg/gateway"
	"github.com/nimbus-all-cloud/emulator/pkg/workspacectx"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

// workDirMeta is the meta.json record written into every ephemeral workdir so
// `nimbus reap` can identify state leaked by force-killed runs.
type workDirMeta struct {
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"started_at"`
	Endpoint  string    `json:"endpoint,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
}

type testOptions struct {
	junitPath     string
	evidencePath  string
	keep          bool
	timeout       time.Duration
	moduleDir     string
	fixturePath   string
	workdir       string
	cmd           []string
	extraEnv      map[string]string
	sessionSource string
	stdin         io.Reader
	stdout        io.Writer
	stderr        io.Writer
}

func runTest(args []string) int {
	fs := flag.NewFlagSet("nimbus test", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	junitPath := fs.String("junit", "", "write JUnit XML request evidence to `PATH`")
	evidencePath := fs.String("evidence", "", "write the complete session evidence tar.gz to `PATH`")
	keep := fs.Bool("keep", false, "keep the ephemeral workdir after the run")
	timeout := fs.Duration("timeout", 30*time.Minute, "kill the command after `DUR` and exit 124")
	moduleDir := fs.String("module", ".", "run the test command from Terraform module `DIR`")
	fixturePath := fs.String("fixture", "", "seed the ephemeral emulator from Terraform state `PATH`")
	workdir := fs.String("workdir", "", "use `DIR` as the workdir instead of a fresh $TMPDIR/nimbus-test-* dir")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cmdArgs := fs.Args()
	if len(cmdArgs) == 0 {
		cmdArgs = []string{"go", "test", "./..."}
	}
	return executeTest(testOptions{
		junitPath:    *junitPath,
		evidencePath: *evidencePath,
		keep:         *keep,
		timeout:      *timeout,
		moduleDir:    *moduleDir,
		fixturePath:  *fixturePath,
		workdir:      *workdir,
		cmd:          cmdArgs,
		stdin:        os.Stdin,
		stdout:       os.Stdout,
		stderr:       os.Stderr,
	})
}

// executeTest runs the full `nimbus test` lifecycle and returns the process
// exit code.
func executeTest(opts testOptions) int {
	stdout, stderr := opts.stdout, opts.stderr
	moduleDir, err := resolveModuleDir(opts.moduleDir)
	if err != nil {
		fmt.Fprintf(stderr, "nimbus test: module directory: %v\n", err)
		return 2
	}

	// The official image enables authentication for its long-running gateway.
	// A nimbus test run is a private, loopback-only process with a fresh database,
	// so force it open for the lifetime of the child instead of asking users to
	// provision a token for an instance that exists only for this command.
	restoreAuth, err := forceEphemeralAuthOff()
	if err != nil {
		fmt.Fprintf(stderr, "nimbus test: configure ephemeral authentication: %v\n", err)
		return 1
	}
	defer restoreAuth()

	// 1. Ephemeral workdir + meta.json.
	dir, err := makeWorkdir(opts.workdir)
	if err != nil {
		fmt.Fprintf(stderr, "nimbus test: create workdir: %v\n", err)
		return 1
	}
	meta := workDirMeta{PID: os.Getpid(), StartedAt: time.Now()}
	if err := writeMeta(dir, meta); err != nil {
		fmt.Fprintf(stderr, "nimbus test: write meta.json: %v\n", err)
		return 1
	}
	cleanup := func() {
		if opts.keep {
			fmt.Fprintf(stdout, "nimbus: kept workdir %s\n", dir)
			return
		}
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(stderr, "nimbus: warning: remove workdir %s: %v\n", dir, err)
		}
	}

	// 2. Boot in-process Nimbus on 127.0.0.1:0 with SQLite in the workdir.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(stderr, "nimbus test: listen: %v\n", err)
		cleanup()
		return 1
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	a, err := app.New(app.Options{
		Gateway: gateway.Config{Port: "0", DefaultRegion: "us-east-1"},
		DB:      db.Config{SQLitePath: filepath.Join(dir, "nimbus.db")},
		Logger:  logger,
	})
	if err != nil {
		fmt.Fprintf(stderr, "nimbus test: boot: %v\n", err)
		listener.Close()
		cleanup()
		return 1
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- a.ListenAndServe(listener) }()
	endpoint := "http://" + listener.Addr().String()
	if err := waitHealthy(endpoint, 15*time.Second); err != nil {
		fmt.Fprintf(stderr, "nimbus test: %v\n", err)
		shutdownApp(a, serveErr)
		cleanup()
		return 1
	}
	meta.Endpoint = endpoint
	if opts.fixturePath != "" {
		if err := importRunFixture(endpoint, opts.fixturePath); err != nil {
			fmt.Fprintf(stderr, "nimbus test: import fixture: %v\n", err)
			shutdownApp(a, serveErr)
			cleanup()
			return 1
		}
		fmt.Fprintf(stdout, "nimbus: imported fixture %s\n", opts.fixturePath)
	}
	source := opts.sessionSource
	if source == "" {
		source = "nimbus-test"
	}
	sessionID, err := createRunSession(endpoint, opts.cmd, source)
	if err != nil {
		fmt.Fprintf(stderr, "nimbus test: create session: %v\n", err)
		shutdownApp(a, serveErr)
		cleanup()
		return 1
	}
	meta.SessionID = sessionID
	if err := writeMeta(dir, meta); err != nil {
		fmt.Fprintf(stderr, "nimbus: warning: update meta.json: %v\n", err)
	}
	proxyEndpoint, proxyServer, proxyServeErr, err := startSessionProxy(endpoint, sessionID)
	if err != nil {
		fmt.Fprintf(stderr, "nimbus test: start session proxy: %v\n", err)
		shutdownApp(a, serveErr)
		cleanup()
		return 1
	}
	region := a.Config().DefaultRegion
	fmt.Fprintf(stdout, "nimbus: endpoint %s (state %s)\n", proxyEndpoint, dir)
	fmt.Fprintf(stdout, "nimbus: session %s\n", sessionID)
	if os.Getenv("NIMBUS_CONTAINER_TEST") == "1" {
		fmt.Fprintln(stdout, "nimbus: disposable container session (export with --evidence)")
	} else {
		fmt.Fprintf(stdout, "nimbus: dashboard %s/dashboard/sessions/%s\n", endpoint, sessionID)
	}
	fmt.Fprintf(stdout, "nimbus: module %s\n", moduleDir)
	fmt.Fprintf(stdout, "nimbus: running %s\n", strings.Join(opts.cmd, " "))

	// 3. Run the child command with the emulator environment.
	child := exec.Command(opts.cmd[0], opts.cmd[1:]...)
	child.Env = childEnv(proxyEndpoint, region, dir, sessionID, opts.extraEnv)
	child.Dir = moduleDir
	child.Stdin = opts.stdin
	child.Stdout = stdout
	child.Stderr = stderr
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // kill the whole tree
	if err := child.Start(); err != nil {
		fmt.Fprintf(stderr, "nimbus test: start %q: %v\n", opts.cmd[0], err)
		shutdownProxy(proxyServer, proxyServeErr)
		shutdownApp(a, serveErr)
		cleanup()
		return 1
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	timer := time.NewTimer(opts.timeout)
	defer timer.Stop()
	waitCh := make(chan error, 1)
	go func() { waitCh <- child.Wait() }()

	exitCode := 0
	signaled, timedOut := false, false
	select {
	case werr := <-waitCh:
		exitCode = exitCodeFrom(werr)
	case sig := <-sigCh:
		signaled = true
		fmt.Fprintf(stderr, "\nnimbus: received %s, killing child...\n", sig)
		killTree(child)
		<-waitCh
	case <-timer.C:
		timedOut = true
		fmt.Fprintf(stderr, "\nnimbus: timeout %s exceeded, killing child...\n", opts.timeout)
		killTree(child)
		<-waitCh
	}

	// 4. Finalize the persisted session and export its correlated evidence,
	// then shut down the injecting proxy and emulator.
	finalStatus, finalCode, summary := "passed", exitCode, "command completed successfully"
	if signaled {
		finalStatus, finalCode, summary = "canceled", 130, "command interrupted by signal"
	} else if timedOut {
		finalStatus, finalCode, summary = "failed", 124, "command exceeded timeout"
	} else if exitCode != 0 {
		finalStatus, summary = "failed", fmt.Sprintf("command exited with status %d", exitCode)
	}
	if err := finishRunSession(endpoint, sessionID, finalStatus, finalCode, summary); err != nil {
		fmt.Fprintf(stderr, "nimbus: warning: finalize session %s: %v\n", sessionID, err)
		if exitCode == 0 && !signaled && !timedOut {
			exitCode = 1
		}
	}
	if opts.junitPath != "" {
		if err := writeJUnitFromSession(endpoint, opts.junitPath, sessionID); err != nil {
			fmt.Fprintf(stderr, "nimbus: write junit %s: %v\n", opts.junitPath, err)
			if exitCode == 0 && !signaled && !timedOut {
				exitCode = 1
			}
		} else {
			fmt.Fprintf(stdout, "nimbus: wrote junit evidence %s\n", opts.junitPath)
		}
	}
	if opts.evidencePath != "" {
		if err := downloadRunEvidence(endpoint, sessionID, opts.evidencePath); err != nil {
			fmt.Fprintf(stderr, "nimbus: write evidence %s: %v\n", opts.evidencePath, err)
			if exitCode == 0 && !signaled && !timedOut {
				exitCode = 1
			}
		} else {
			fmt.Fprintf(stdout, "nimbus: wrote session evidence %s\n", opts.evidencePath)
		}
	}
	shutdownProxy(proxyServer, proxyServeErr)
	shutdownApp(a, serveErr)
	cleanup()

	// 5. Exit status: signal → 130, timeout → 124, otherwise the child's code.
	if signaled {
		return 130
	}
	if timedOut {
		return 124
	}
	return exitCode
}

// resolveModuleDir validates and canonicalizes the directory containing the
// Terraform module and its test command. Keeping module source separate from
// the ephemeral state workdir prevents cleanup from deleting user files.
func resolveModuleDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", abs)
	}
	return abs, nil
}

func forceEphemeralAuthOff() (func(), error) {
	previous, present := os.LookupEnv("NIMBUS_AUTH")
	if err := os.Setenv("NIMBUS_AUTH", "0"); err != nil {
		return nil, err
	}
	return func() {
		if present {
			_ = os.Setenv("NIMBUS_AUTH", previous)
			return
		}
		_ = os.Unsetenv("NIMBUS_AUTH")
	}, nil
}

// makeWorkdir creates $TMPDIR/nimbus-test-<timestamp>-<rand>/ or, when dir is
// given (--workdir), that exact directory.
func makeWorkdir(dir string) (string, error) {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		return dir, nil
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	name := fmt.Sprintf("nimbus-test-%s-%s", time.Now().Format("20060102-150405"), hex.EncodeToString(b[:]))
	path := filepath.Join(os.TempDir(), name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		return "", err
	}
	return path, nil
}

func writeMeta(dir string, m workDirMeta) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "meta.json"), append(data, '\n'), 0o644)
}

// waitHealthy polls GET /api/v1/health until it answers 200 or the deadline
// passes.
func waitHealthy(endpoint string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: time.Second}
	var lastErr error
	for time.Now().Before(deadline) {
		resp, err := client.Get(endpoint + "/api/v1/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("health returned %s", resp.Status)
		} else {
			lastErr = err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("server did not become healthy within %s: %v", timeout, lastErr)
}

// childEnv builds os.Environ() plus the emulator overrides; any pre-existing
// variables with the same names are replaced so the child always targets the
// ephemeral instance.
func childEnv(endpoint, region, stateDir, sessionID string, extra map[string]string) []string {
	overrides := map[string]string{
		"NIMBUS_ENDPOINT":           endpoint,
		"AWS_ENDPOINT_URL":          endpoint + "/aws/",
		"AWS_REGION":                region,
		"AWS_ACCESS_KEY_ID":         "nimbus",
		"AWS_SECRET_ACCESS_KEY":     "nimbus",
		"AWS_EC2_METADATA_DISABLED": "true",
		"AZURE_ENDPOINT":            endpoint + "/azure/",
		"GCP_ENDPOINT":              endpoint + "/gcp/",
		"NIMBUS_STATE_DIR":          stateDir,
		"NIMBUS_SESSION_ID":         sessionID,
		"TF_IN_AUTOMATION":          "1",
		"CHECKPOINT_DISABLE":        "1",
	}
	for key, value := range extra {
		if key != "" && !strings.ContainsAny(key, "=\x00") && !strings.ContainsRune(value, '\x00') {
			overrides[key] = value
		}
	}
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if _, overridden := overrides[key]; !overridden {
			env = append(env, kv)
		}
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

func createRunSession(endpoint string, command []string, source string) (string, error) {
	flags := &sessionFlags{endpoint: endpoint, workspace: workspacectx.DefaultName}
	status, raw, _, err := sessionRequest(flags, http.MethodPost, "/api/v1/sessions", map[string]any{
		"name":   strings.Join(command, " "),
		"source": source,
		"metadata": map[string]any{
			"command": command,
		},
	}, "")
	if err != nil {
		return "", err
	}
	if status != http.StatusCreated {
		return "", fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var response struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return "", err
	}
	if response.Session.ID == "" {
		return "", errors.New("session API returned an empty id")
	}
	return response.Session.ID, nil
}

func importRunFixture(endpoint, path string) error {
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() || info.Size() < 1 || info.Size() > 10<<20 {
		return errors.New("fixture must be a non-empty Terraform state file no larger than 10 MiB")
	}
	request, err := http.NewRequest(http.MethodPost, strings.TrimRight(endpoint, "/")+"/api/v1/terraform/import", file)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 8<<10))
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func finishRunSession(endpoint, id, status string, exitCode int, summary string) error {
	flags := &sessionFlags{endpoint: endpoint, workspace: workspacectx.DefaultName}
	responseStatus, raw, _, err := sessionRequest(flags, http.MethodPatch, "/api/v1/sessions/"+id, map[string]any{
		"status": status, "exit_code": exitCode, "summary": summary,
	}, id)
	if err != nil {
		return err
	}
	if responseStatus != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", responseStatus, strings.TrimSpace(string(raw)))
	}
	return nil
}

func downloadRunEvidence(endpoint, id, path string) error {
	flags := &sessionFlags{endpoint: endpoint, workspace: workspacectx.DefaultName}
	status, raw, _, err := sessionRequest(flags, http.MethodGet, "/api/v1/sessions/"+id+"/evidence", nil, id)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}
	if parent := filepath.Dir(path); parent != "." && parent != "" {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, raw, 0o600)
}

func startSessionProxy(endpoint, sessionID string) (string, *http.Server, <-chan error, error) {
	target, err := url.Parse(endpoint)
	if err != nil {
		return "", nil, nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, nil, err
	}
	server := &http.Server{
		Handler:           h2c.NewHandler(newHeaderInjectingProxy(target, map[string]string{workspacectx.SessionHeader: sessionID}), &http2.Server{}),
		ReadHeaderTimeout: 30 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	return "http://" + listener.Addr().String(), server, serveErr, nil
}

func shutdownProxy(server *http.Server, serveErr <-chan error) {
	if server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	<-serveErr
}

// killTree SIGKILLs the child's whole process group (the child was started
// with Setpgid) so grandchildren such as test binaries die too.
func killTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if pgid, err := syscall.Getpgid(cmd.Process.Pid); err == nil {
		if syscall.Kill(-pgid, syscall.SIGKILL) == nil {
			return
		}
	}
	_ = cmd.Process.Kill()
}

// exitCodeFrom maps a child wait result to a shell-style exit code.
func exitCodeFrom(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return 1
}

// shutdownApp gracefully stops the server (5s budget) and drains Serve.
func shutdownApp(a *app.App, serveErr <-chan error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = a.Shutdown(ctx)
	<-serveErr
}

func init() {
	registerCommand("test", `nimbus test [--module DIR] [--fixture STATE] [--junit PATH] [--evidence PATH] [--keep] [--timeout DUR] [--workdir DIR] [-- CMD...]
      Boot an ephemeral in-process Nimbus and run CMD (default "go test ./...")
      from the Terraform module directory in a correlated session. Exit code
      propagated; 124 on timeout; 130 on interrupt.`,
		runTest)
}
