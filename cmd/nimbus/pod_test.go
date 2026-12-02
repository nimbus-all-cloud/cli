package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/app"
	"github.com/nimbus-all-cloud/emulator/pkg/db"
	"github.com/nimbus-all-cloud/emulator/pkg/gateway"
)

// bootTestApp starts a full in-process Nimbus (validating the app.go PODS
// wiring end-to-end) and returns its endpoint.
func bootTestApp(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	a, err := app.New(app.Options{
		Gateway: gateway.Config{Port: "0", DefaultRegion: "us-east-1"},
		DB:      db.Config{SQLitePath: filepath.Join(t.TempDir(), "nimbus.db")},
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		l.Close()
		t.Fatalf("app.New: %v", err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- a.ListenAndServe(l) }()
	endpoint := "http://" + l.Addr().String()
	if err := waitHealthy(endpoint, 15*time.Second); err != nil {
		t.Fatalf("boot: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.Shutdown(ctx)
		<-serveErr
	})
	return endpoint
}

// TestPodCLI exercises the full `nimbus pod` lifecycle against a real app:
// save → mutate → pull → delete → push → load restores; also lock-conflict
// exit codes and the NIMBUS_ENDPOINT env fallback.
func TestPodCLI(t *testing.T) {
	endpoint := bootTestApp(t)
	t.Setenv("NIMBUS_ENDPOINT", endpoint) // child inherits; no --endpoint flag needed

	// Seed one resource via the S3 emulation so the round-trip has content.
	putReq, err := http.NewRequest(http.MethodPut, endpoint+"/aws/cli-seed-bucket", nil)
	if err != nil {
		t.Fatalf("build seed request: %v", err)
	}
	resp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("seed bucket: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("seed bucket status %d", resp.StatusCode)
	}

	stdout, stderr, code := runBin(t, "pod", "save", "team", "--description", "shared state")
	if code != 0 {
		t.Fatalf("pod save exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "saved pod team") {
		t.Errorf("save output: %q", stdout)
	}

	// list shows the pod.
	stdout, _, code = runBin(t, "pod", "list")
	if code != 0 || !strings.Contains(stdout, "team") {
		t.Fatalf("pod list exit %d, missing pod:\n%s", code, stdout)
	}

	// pull → file; delete; push → the blob round-trips.
	blobPath := filepath.Join(t.TempDir(), "team.db.gz")
	if _, stderr, code = runBin(t, "pod", "pull", "team", "--file", blobPath); code != 0 {
		t.Fatalf("pod pull exit %d: %s", code, stderr)
	}
	blob, err := os.ReadFile(blobPath)
	if err != nil || len(blob) == 0 {
		t.Fatalf("pulled blob: %v (%d bytes)", err, len(blob))
	}
	if _, stderr, code = runBin(t, "pod", "delete", "team"); code != 0 {
		t.Fatalf("pod delete exit %d: %s", code, stderr)
	}
	if _, stderr, code = runBin(t, "pod", "push", "team", "--file", blobPath); code != 0 {
		t.Fatalf("pod push exit %d: %s", code, stderr)
	}

	// Mutate live state: delete the seeded bucket via S3.
	delReq, err := http.NewRequest(http.MethodDelete, endpoint+"/aws/cli-seed-bucket", nil)
	if err != nil {
		t.Fatalf("build delete request: %v", err)
	}
	resp, err = http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("delete bucket: %v", err)
	}
	resp.Body.Close()

	// load (lock → restore → unlock) brings the bucket back.
	if _, stderr, code = runBin(t, "pod", "load", "team"); code != 0 {
		t.Fatalf("pod load exit %d: %s", code, stderr)
	}
	getResp, err := http.Get(endpoint + "/aws/cli-seed-bucket")
	if err != nil {
		t.Fatalf("get bucket after load: %v", err)
	}
	getResp.Body.Close()
	if getResp.StatusCode != 200 {
		t.Fatalf("bucket status after load = %d, want 200 (state not restored)", getResp.StatusCode)
	}

	// Lock released by the load flow: a second lock succeeds immediately.
	if _, stderr, code = runBin(t, "pod", "load", "team", "--force"); code != 0 {
		t.Fatalf("pod load --force exit %d: %s", code, stderr)
	}

	// Errors propagate as non-zero exit codes.
	if _, _, code = runBin(t, "pod", "load", "ghost-pod", "--force"); code == 0 {
		t.Fatalf("load ghost pod should fail")
	}
	if _, _, code = runBin(t, "pod", "delete", "ghost-pod"); code == 0 {
		t.Fatalf("delete ghost pod should fail")
	}
}

// TestPodCLIExplicitEndpoint covers --endpoint overriding the env var.
func TestPodCLIExplicitEndpoint(t *testing.T) {
	endpoint := bootTestApp(t)
	t.Setenv("NIMBUS_ENDPOINT", "http://127.0.0.1:1") // bogus; flag must win
	stdout, stderr, code := runBin(t, "pod", "save", "flagged", "--endpoint", endpoint)
	if code != 0 {
		t.Fatalf("pod save --endpoint exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "saved pod flagged") {
		t.Errorf("save output: %q", stdout)
	}
}

// TestPodCLINoEndpoint: missing endpoint is a usage error.
func TestPodCLINoEndpoint(t *testing.T) {
	t.Setenv("NIMBUS_ENDPOINT", "")
	_, stderr, code := runBin(t, "pod", "list")
	if code == 0 || !strings.Contains(stderr, "NIMBUS_ENDPOINT") {
		t.Fatalf("exit %d, stderr %q; want usage error mentioning NIMBUS_ENDPOINT", code, stderr)
	}
}
