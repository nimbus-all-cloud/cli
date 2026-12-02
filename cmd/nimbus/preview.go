package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/workspacectx"
)

const previewUsage = `nimbus preview create NAME|destroy NAME [flags]
      Create or remove a workspace-backed pull-request preview on a shared Nimbus.
      Flags: --endpoint URL, --token ADMIN_TOKEN, --fixture TFSTATE,
             --retention DUR (default 72h), --source NAME, --ref REF,
             --commit SHA, --session-id ID, --env-file PATH, --replace.`

type previewFlags struct {
	endpoint, token      string
	fixture, source      string
	ref, commit, session string
	envFile              string
	retention            time.Duration
	replace              bool
	positional           []string
}

func init() { registerCommand("preview", previewUsage, runPreview) }

func parsePreviewFlags(args []string) (*previewFlags, error) {
	flags := &previewFlags{retention: 72 * time.Hour, source: "preview"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			flags.positional = append(flags.positional, arg)
			continue
		}
		key, value, present := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if key == "replace" {
			if present {
				return nil, fmt.Errorf("--replace does not accept a value")
			}
			flags.replace = true
			continue
		}
		if !present {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag --%s requires a value", key)
			}
			i++
			value = args[i]
		}
		switch key {
		case "endpoint":
			flags.endpoint = strings.TrimRight(value, "/")
		case "token":
			flags.token = value
		case "fixture":
			flags.fixture = value
		case "source":
			flags.source = value
		case "ref":
			flags.ref = value
		case "commit":
			flags.commit = value
		case "session-id":
			flags.session = value
		case "env-file":
			flags.envFile = value
		case "retention":
			parsed, err := time.ParseDuration(value)
			if err != nil || parsed <= 0 {
				return nil, fmt.Errorf("--retention requires a positive duration")
			}
			flags.retention = parsed
		default:
			return nil, fmt.Errorf("unknown flag --%s", key)
		}
	}
	return flags, nil
}

func runPreview(args []string) int {
	flags, err := parsePreviewFlags(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus preview:", err)
		return 2
	}
	if len(flags.positional) < 2 {
		fmt.Fprintln(os.Stderr, "nimbus preview: action and NAME are required\n\nUsage:\n  "+previewUsage)
		return 2
	}
	if flags.endpoint == "" {
		flags.endpoint = strings.TrimRight(os.Getenv("NIMBUS_ENDPOINT"), "/")
	}
	if flags.token == "" {
		flags.token = os.Getenv("NIMBUS_ADMIN_TOKEN")
	}
	if flags.token == "" {
		flags.token = os.Getenv("NIMBUS_TOKEN")
	}
	if flags.endpoint == "" || flags.token == "" {
		fmt.Fprintln(os.Stderr, "nimbus preview: --endpoint and an admin --token are required")
		return 2
	}
	action, name := flags.positional[0], flags.positional[1]
	if err := workspacectx.Validate(name); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus preview:", err)
		return 2
	}
	switch action {
	case "create":
		return previewCreate(flags, name)
	case "destroy":
		return previewDestroy(flags, name)
	default:
		fmt.Fprintf(os.Stderr, "nimbus preview: unknown action %q\n", action)
		return 2
	}
}

func previewAdminRequest(flags *previewFlags, method, path string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, flags.endpoint+path, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+flags.token)
	request.Header.Set("X-Nimbus-Workspace", "default")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	return response.StatusCode, raw, err
}

func previewCreate(flags *previewFlags, name string) int {
	if flags.replace {
		status, raw, err := previewAdminRequest(flags, http.MethodDelete, "/api/v1/workspaces/"+name, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "nimbus preview create: replace:", err)
			return 1
		}
		if status != http.StatusNoContent && status != http.StatusNotFound {
			return previewFailure("create(replace)", status, raw)
		}
	}
	status, raw, err := previewAdminRequest(flags, http.MethodPost, "/api/v1/workspaces", map[string]any{
		"name": name, "display_name": "Preview " + name,
		"description": "CI preview environment managed by nimbus preview",
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus preview create:", err)
		return 1
	}
	if status != http.StatusCreated {
		return previewFailure("create", status, raw)
	}
	created := true
	rollback := func() {
		if created {
			_, _, _ = previewAdminRequest(flags, http.MethodDelete, "/api/v1/workspaces/"+name, nil)
		}
	}

	status, raw, err = previewAdminRequest(flags, http.MethodPost, "/api/v1/tokens", map[string]any{
		"name": "preview-" + name, "role": "developer", "workspace": name,
		"service_scopes": []string{"*"}, "expires_in_s": int64(flags.retention / time.Second),
	})
	if err != nil || status != http.StatusCreated {
		rollback()
		if err != nil {
			fmt.Fprintln(os.Stderr, "nimbus preview create token:", err)
			return 1
		}
		return previewFailure("create(token)", status, raw)
	}
	var tokenResponse struct {
		Plaintext string `json:"plaintext"`
	}
	if err := json.Unmarshal(raw, &tokenResponse); err != nil || tokenResponse.Plaintext == "" {
		rollback()
		fmt.Fprintln(os.Stderr, "nimbus preview create: token response did not include plaintext")
		return 1
	}

	sessionID := flags.session
	if sessionID == "" {
		sessionID = "preview-" + name
	}
	sessionFlags := &sessionFlags{endpoint: flags.endpoint, token: tokenResponse.Plaintext, workspace: name}
	status, raw, _, err = sessionRequest(sessionFlags, http.MethodPost, "/api/v1/sessions", map[string]any{
		"id": sessionID, "name": "Preview " + name, "source": flags.source, "ref": flags.ref,
		"commit_sha": flags.commit, "retention_s": int64(flags.retention / time.Second),
		"metadata": map[string]any{"preview": true, "workspace": name},
	}, "")
	if err != nil || status != http.StatusCreated {
		rollback()
		if err != nil {
			fmt.Fprintln(os.Stderr, "nimbus preview create session:", err)
			return 1
		}
		return previewFailure("create(session)", status, raw)
	}

	if flags.fixture != "" {
		fixture, err := os.ReadFile(flags.fixture)
		if err != nil {
			rollback()
			fmt.Fprintln(os.Stderr, "nimbus preview create fixture:", err)
			return 1
		}
		status, raw, err = previewFixtureRequest(flags.endpoint, tokenResponse.Plaintext, name, sessionID, fixture)
		if err != nil || status != http.StatusOK {
			rollback()
			if err != nil {
				fmt.Fprintln(os.Stderr, "nimbus preview create fixture:", err)
				return 1
			}
			return previewFailure("create(fixture)", status, raw)
		}
	}

	dashboardURL := flags.endpoint + "/dashboard/sessions/" + sessionID
	environment := map[string]string{
		"NIMBUS_ENDPOINT": flags.endpoint, "NIMBUS_WORKSPACE": name,
		"NIMBUS_TOKEN": tokenResponse.Plaintext, "NIMBUS_SESSION_ID": sessionID,
		"NIMBUS_DASHBOARD_URL": dashboardURL,
	}
	if err := writePreviewEnv(flags.envFile, environment); err != nil {
		rollback()
		fmt.Fprintln(os.Stderr, "nimbus preview create env:", err)
		return 1
	}
	created = false
	fmt.Fprintf(os.Stdout, "created preview %s\ndashboard: %s\n", name, dashboardURL)
	if flags.envFile != "" {
		fmt.Fprintln(os.Stdout, "environment:", flags.envFile)
	}
	return 0
}

func previewFixtureRequest(endpoint, token, workspace, sessionID string, fixture []byte) (int, []byte, error) {
	request, err := http.NewRequest(http.MethodPost, endpoint+"/api/v1/terraform/import", bytes.NewReader(fixture))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Nimbus-Workspace", workspace)
	request.Header.Set("X-Nimbus-Session", sessionID)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	return response.StatusCode, raw, err
}

func writePreviewEnv(path string, values map[string]string) error {
	keys := []string{"NIMBUS_ENDPOINT", "NIMBUS_WORKSPACE", "NIMBUS_TOKEN", "NIMBUS_SESSION_ID", "NIMBUS_DASHBOARD_URL"}
	var output strings.Builder
	for _, key := range keys {
		value := strings.ReplaceAll(strings.ReplaceAll(values[key], "\n", ""), "\r", "")
		fmt.Fprintf(&output, "%s=%s\n", key, value)
	}
	if path == "" {
		fmt.Fprint(os.Stdout, output.String())
		return nil
	}
	if parent := filepath.Dir(path); parent != "" && parent != "." {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(output.String()), 0o600)
}

func previewDestroy(flags *previewFlags, name string) int {
	status, raw, err := previewAdminRequest(flags, http.MethodDelete, "/api/v1/workspaces/"+name, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus preview destroy:", err)
		return 1
	}
	if status != http.StatusNoContent && status != http.StatusNotFound {
		return previewFailure("destroy", status, raw)
	}
	fmt.Fprintln(os.Stdout, "destroyed preview", name)
	return 0
}

func previewFailure(action string, status int, raw []byte) int {
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	if body.Error == "" {
		body.Error = strings.TrimSpace(string(raw))
	}
	fmt.Fprintf(os.Stderr, "nimbus preview %s: HTTP %d: %s\n", action, status, body.Error)
	return 1
}
