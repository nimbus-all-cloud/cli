package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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

func TestPreviewCLIWorkspaceSessionFixtureAndDestroy(t *testing.T) {
	t.Setenv("NIMBUS_AUTH", "1")
	t.Setenv("NIMBUS_ADMIN_PASSWORD", "preview-admin-password")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	application, err := app.New(app.Options{
		Gateway: gateway.Config{Port: "0", DefaultRegion: "us-east-1"},
		DB:      db.Config{SQLitePath: ":memory:"},
	})
	if err != nil {
		listener.Close()
		t.Fatal(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- application.ListenAndServe(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = application.Shutdown(ctx)
		<-serveErr
	})
	endpoint := "http://" + listener.Addr().String()
	if err := waitHealthy(endpoint, 5*time.Second); err != nil {
		t.Fatal(err)
	}

	loginBody := bytes.NewBufferString(`{"username":"admin","password":"preview-admin-password"}`)
	response, err := http.Post(endpoint+"/api/v1/auth/login", "application/json", loginBody)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var login struct {
		Session string `json:"session"`
	}
	if err := json.NewDecoder(response.Body).Decode(&login); err != nil || login.Session == "" {
		t.Fatalf("login response: %v, session=%q", err, login.Session)
	}

	fixture := filepath.Join(t.TempDir(), "preview.tfstate")
	state := `{"version":4,"terraform_version":"1.8.0","serial":1,"lineage":"preview","outputs":{},"resources":[{"mode":"managed","type":"aws_s3_bucket","name":"fixture","provider":"provider[\"registry.terraform.io/hashicorp/aws\"]","instances":[{"schema_version":0,"attributes":{"bucket":"preview-fixture","id":"preview-fixture"}}]}]}`
	if err := os.WriteFile(fixture, []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(t.TempDir(), "preview.env")
	stdout, stderr, code := runBin(t, "preview", "create", "pr-42",
		"--endpoint", endpoint, "--token", login.Session, "--fixture", fixture,
		"--session-id", "pr-42", "--retention", "2h", "--env-file", envFile)
	if code != 0 {
		t.Fatalf("preview create exited %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, endpoint+"/dashboard/sessions/pr-42") {
		t.Fatalf("preview output missing stable dashboard URL: %s", stdout)
	}
	environment := map[string]string{}
	rawEnv, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(rawEnv)), "\n") {
		key, value, _ := strings.Cut(line, "=")
		environment[key] = value
	}
	if environment["NIMBUS_WORKSPACE"] != "pr-42" || !strings.HasPrefix(environment["NIMBUS_TOKEN"], "nim_") || environment["NIMBUS_SESSION_ID"] != "pr-42" {
		t.Fatalf("preview environment = %#v", environment)
	}
	if info, err := os.Stat(envFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("env file permissions = %v, %v", info, err)
	}

	request, _ := http.NewRequest(http.MethodGet, endpoint+"/api/v1/resources", nil)
	request.Header.Set("Authorization", "Bearer "+environment["NIMBUS_TOKEN"])
	request.Header.Set("X-Nimbus-Workspace", "pr-42")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	resourcesBody, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !bytes.Contains(resourcesBody, []byte("preview-fixture")) {
		t.Fatalf("fixture resources = HTTP %d: %s", response.StatusCode, resourcesBody)
	}

	_, stderr, code = runBin(t, "preview", "create", "pr-42", "--endpoint", endpoint, "--token", login.Session)
	if code == 0 || !strings.Contains(stderr, "already exists") {
		t.Fatalf("duplicate preview = code %d, stderr %s", code, stderr)
	}
	stdout, stderr, code = runBin(t, "preview", "destroy", "pr-42", "--endpoint", endpoint, "--token", login.Session)
	if code != 0 {
		t.Fatalf("preview destroy exited %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}

	request, _ = http.NewRequest(http.MethodGet, endpoint+"/api/v1/workspaces/pr-42", nil)
	request.Header.Set("Authorization", "Bearer "+login.Session)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("workspace after destroy = HTTP %d", response.StatusCode)
	}
}
