package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const sessionUsage = `nimbus session list|start NAME|show ID|finish ID|evidence ID|delete ID|cleanup [flags]
      Manage persisted test-run sessions and evidence.
      Flags: --endpoint URL (or NIMBUS_ENDPOINT), --token T (or NIMBUS_TOKEN),
             --workspace W (or NIMBUS_WORKSPACE), --id ID, --source NAME,
             --ref REF, --commit SHA, --retention DUR, --status STATUS,
             --exit-code N, --summary TEXT, --file PATH.`

type sessionFlags struct {
	endpoint, token, workspace string
	id, source, ref, commit    string
	status, summary, file      string
	retention                  time.Duration
	exitCode                   *int
	positional                 []string
}

type sessionView struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	Source       string `json:"source"`
	Ref          string `json:"ref"`
	StartedAt    string `json:"started_at"`
	EndedAt      string `json:"ended_at"`
	ExpiresAt    string `json:"expires_at"`
	ExitCode     *int   `json:"exit_code"`
	RequestCount int    `json:"request_count"`
	AuditCount   int    `json:"audit_count"`
}

func init() { registerCommand("session", sessionUsage, runSession) }

func parseSessionFlags(args []string) (*sessionFlags, error) {
	flags := &sessionFlags{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			flags.positional = append(flags.positional, arg)
			continue
		}
		key, value, present := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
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
		case "workspace":
			flags.workspace = value
		case "id":
			flags.id = value
		case "source":
			flags.source = value
		case "ref":
			flags.ref = value
		case "commit":
			flags.commit = value
		case "status":
			flags.status = value
		case "summary":
			flags.summary = value
		case "file":
			flags.file = value
		case "retention":
			parsed, err := time.ParseDuration(value)
			if err != nil || parsed <= 0 {
				return nil, fmt.Errorf("flag --retention requires a positive duration")
			}
			flags.retention = parsed
		case "exit-code":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return nil, fmt.Errorf("flag --exit-code: %w", err)
			}
			flags.exitCode = &parsed
		default:
			return nil, fmt.Errorf("unknown flag --%s", key)
		}
	}
	return flags, nil
}

func runSession(args []string) int {
	flags, err := parseSessionFlags(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session:", err)
		return 2
	}
	if len(flags.positional) == 0 {
		fmt.Fprintln(os.Stderr, "nimbus session: missing action\n\nUsage:\n  "+sessionUsage)
		return 2
	}
	if flags.endpoint == "" {
		flags.endpoint = strings.TrimRight(os.Getenv("NIMBUS_ENDPOINT"), "/")
	}
	if flags.token == "" {
		flags.token = os.Getenv("NIMBUS_TOKEN")
	}
	if flags.workspace == "" {
		flags.workspace = envOr("NIMBUS_WORKSPACE", "default")
	}
	if flags.endpoint == "" {
		fmt.Fprintln(os.Stderr, "nimbus session: no endpoint: pass --endpoint or set NIMBUS_ENDPOINT")
		return 2
	}
	action := flags.positional[0]
	id := ""
	if len(flags.positional) > 1 {
		id = flags.positional[1]
	}
	switch action {
	case "list":
		return sessionList(flags)
	case "start":
		return sessionStart(flags, id)
	case "show":
		return sessionShow(flags, id)
	case "finish":
		return sessionFinish(flags, id)
	case "evidence":
		return sessionEvidence(flags, id)
	case "delete":
		return sessionDelete(flags, id)
	case "cleanup":
		return sessionCleanup(flags)
	default:
		fmt.Fprintf(os.Stderr, "nimbus session: unknown action %q\n", action)
		return 2
	}
}

func sessionRequest(flags *sessionFlags, method, path string, payload any, sessionID string) (int, []byte, http.Header, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, nil, err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, flags.endpoint+path, body)
	if err != nil {
		return 0, nil, nil, err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if flags.token != "" {
		request.Header.Set("Authorization", "Bearer "+flags.token)
	}
	request.Header.Set("X-Nimbus-Workspace", flags.workspace)
	if sessionID != "" {
		request.Header.Set("X-Nimbus-Session", sessionID)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	return response.StatusCode, raw, response.Header.Clone(), err
}

func sessionFailure(action string, status int, raw []byte) int {
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	if body.Error == "" {
		body.Error = strings.TrimSpace(string(raw))
	}
	fmt.Fprintf(os.Stderr, "nimbus session %s: HTTP %d: %s\n", action, status, body.Error)
	return 1
}

func sessionList(flags *sessionFlags) int {
	path := "/api/v1/sessions?limit=100"
	if flags.status != "" {
		path += "&status=" + flags.status
	}
	status, raw, _, err := sessionRequest(flags, http.MethodGet, path, nil, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session list:", err)
		return 1
	}
	if status != http.StatusOK {
		return sessionFailure("list", status, raw)
	}
	var response struct {
		Sessions []sessionView `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session list: decode:", err)
		return 1
	}
	if len(response.Sessions) == 0 {
		fmt.Fprintln(os.Stdout, "no sessions")
		return 0
	}
	fmt.Fprintf(os.Stdout, "%-28s %-10s %-28s %8s %8s %s\n", "ID", "STATUS", "NAME", "REQUESTS", "AUDITS", "STARTED")
	for _, session := range response.Sessions {
		fmt.Fprintf(os.Stdout, "%-28s %-10s %-28s %8d %8d %s\n", session.ID, session.Status, truncateCLI(session.Name, 28), session.RequestCount, session.AuditCount, session.StartedAt)
	}
	return 0
}

func sessionStart(flags *sessionFlags, name string) int {
	if strings.TrimSpace(name) == "" {
		fmt.Fprintln(os.Stderr, "nimbus session start: NAME required")
		return 2
	}
	payload := map[string]any{"name": name, "source": flags.source, "ref": flags.ref, "commit_sha": flags.commit}
	if flags.id != "" {
		payload["id"] = flags.id
	}
	if flags.retention > 0 {
		payload["retention_s"] = int64(flags.retention / time.Second)
	}
	status, raw, _, err := sessionRequest(flags, http.MethodPost, "/api/v1/sessions", payload, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session start:", err)
		return 1
	}
	if status != http.StatusCreated {
		return sessionFailure("start", status, raw)
	}
	var response struct {
		Session sessionView `json:"session"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session start: decode:", err)
		return 1
	}
	fmt.Fprintln(os.Stdout, response.Session.ID)
	fmt.Fprintf(os.Stdout, "dashboard: %s/dashboard/sessions/%s\n", flags.endpoint, response.Session.ID)
	return 0
}

func sessionShow(flags *sessionFlags, id string) int {
	if id == "" {
		fmt.Fprintln(os.Stderr, "nimbus session show: ID required")
		return 2
	}
	status, raw, _, err := sessionRequest(flags, http.MethodGet, "/api/v1/sessions/"+id, nil, id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session show:", err)
		return 1
	}
	if status != http.StatusOK {
		return sessionFailure("show", status, raw)
	}
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		fmt.Fprintln(os.Stdout, string(raw))
		return 0
	}
	formatted, _ := json.MarshalIndent(decoded, "", "  ")
	fmt.Fprintln(os.Stdout, string(formatted))
	return 0
}

func sessionFinish(flags *sessionFlags, id string) int {
	if id == "" {
		fmt.Fprintln(os.Stderr, "nimbus session finish: ID required")
		return 2
	}
	if flags.status == "" {
		flags.status = "passed"
	}
	payload := map[string]any{"status": flags.status, "summary": flags.summary}
	if flags.exitCode != nil {
		payload["exit_code"] = *flags.exitCode
	}
	status, raw, _, err := sessionRequest(flags, http.MethodPatch, "/api/v1/sessions/"+id, payload, id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session finish:", err)
		return 1
	}
	if status != http.StatusOK {
		return sessionFailure("finish", status, raw)
	}
	fmt.Fprintf(os.Stdout, "finished session %s (%s)\n", id, flags.status)
	return 0
}

func sessionEvidence(flags *sessionFlags, id string) int {
	if id == "" || flags.file == "" {
		fmt.Fprintln(os.Stderr, "nimbus session evidence: ID and --file are required")
		return 2
	}
	status, raw, _, err := sessionRequest(flags, http.MethodGet, "/api/v1/sessions/"+id+"/evidence", nil, id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session evidence:", err)
		return 1
	}
	if status != http.StatusOK {
		return sessionFailure("evidence", status, raw)
	}
	if err := os.WriteFile(flags.file, raw, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session evidence: write:", err)
		return 1
	}
	fmt.Fprintf(os.Stdout, "wrote evidence %s (%d bytes)\n", flags.file, len(raw))
	return 0
}

func sessionDelete(flags *sessionFlags, id string) int {
	if id == "" {
		fmt.Fprintln(os.Stderr, "nimbus session delete: ID required")
		return 2
	}
	status, raw, _, err := sessionRequest(flags, http.MethodDelete, "/api/v1/sessions/"+id, nil, id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session delete:", err)
		return 1
	}
	if status != http.StatusNoContent {
		return sessionFailure("delete", status, raw)
	}
	fmt.Fprintln(os.Stdout, "deleted session", id)
	return 0
}

func sessionCleanup(flags *sessionFlags) int {
	status, raw, _, err := sessionRequest(flags, http.MethodPost, "/api/v1/sessions/cleanup", map[string]any{}, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus session cleanup:", err)
		return 1
	}
	if status != http.StatusOK {
		return sessionFailure("cleanup", status, raw)
	}
	var response struct {
		Deleted int `json:"deleted"`
	}
	_ = json.Unmarshal(raw, &response)
	fmt.Fprintf(os.Stdout, "deleted %d expired session(s)\n", response.Deleted)
	return 0
}

func truncateCLI(value string, width int) string {
	if len(value) <= width {
		return value
	}
	if width <= 1 {
		return value[:width]
	}
	return value[:width-1] + "…"
}
