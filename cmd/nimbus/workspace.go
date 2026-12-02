package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

const workspaceUsage = `nimbus workspace list|create NAME|delete NAME|current [flags]
      Manage Nimbus workspaces.
      Flags: --endpoint URL (or NIMBUS_ENDPOINT), --token T (or NIMBUS_TOKEN),
             --workspace NAME (or NIMBUS_WORKSPACE), --description TEXT.`

type workspaceFlags struct {
	endpoint, token, workspace, description string
	positional                              []string
}

func init() { registerCommand("workspace", workspaceUsage, runWorkspace) }

func runWorkspace(args []string) int {
	f, err := parseWorkspaceFlags(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus workspace:", err)
		return 2
	}
	if f.endpoint == "" {
		f.endpoint = strings.TrimRight(os.Getenv("NIMBUS_ENDPOINT"), "/")
	}
	if f.token == "" {
		f.token = os.Getenv("NIMBUS_TOKEN")
	}
	if f.workspace == "" {
		f.workspace = os.Getenv("NIMBUS_WORKSPACE")
	}
	if f.workspace == "" {
		f.workspace = "default"
	}
	if len(f.positional) == 0 {
		fmt.Fprintln(os.Stderr, "nimbus workspace: missing action\n\nUsage:\n  "+workspaceUsage)
		return 2
	}
	if f.positional[0] == "current" {
		fmt.Fprintln(os.Stdout, f.workspace)
		return 0
	}
	if f.endpoint == "" {
		fmt.Fprintln(os.Stderr, "nimbus workspace: no endpoint: pass --endpoint or set NIMBUS_ENDPOINT")
		return 2
	}
	switch f.positional[0] {
	case "list":
		return workspaceList(f)
	case "create":
		if len(f.positional) < 2 {
			fmt.Fprintln(os.Stderr, "nimbus workspace create: NAME required")
			return 2
		}
		return workspaceCreate(f, f.positional[1])
	case "delete":
		if len(f.positional) < 2 {
			fmt.Fprintln(os.Stderr, "nimbus workspace delete: NAME required")
			return 2
		}
		return workspaceDelete(f, f.positional[1])
	default:
		fmt.Fprintf(os.Stderr, "nimbus workspace: unknown action %q\n", f.positional[0])
		return 2
	}
}

func parseWorkspaceFlags(args []string) (*workspaceFlags, error) {
	f := &workspaceFlags{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			f.positional = append(f.positional, arg)
			continue
		}
		key, value, set := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if !set {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag --%s requires a value", key)
			}
			i++
			value = args[i]
		}
		switch key {
		case "endpoint":
			f.endpoint = strings.TrimRight(value, "/")
		case "token":
			f.token = value
		case "workspace":
			f.workspace = value
		case "description":
			f.description = value
		default:
			return nil, fmt.Errorf("unknown flag --%s", key)
		}
	}
	return f, nil
}

func workspaceRequest(f *workspaceFlags, method, path string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, f.endpoint+path, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	req.Header.Set("X-Nimbus-Workspace", f.workspace)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	return res.StatusCode, raw, err
}

func workspaceList(f *workspaceFlags) int {
	status, raw, err := workspaceRequest(f, http.MethodGet, "/api/v1/workspaces", nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus workspace list:", err)
		return 1
	}
	if status != http.StatusOK {
		return workspaceFail("list", status, raw)
	}
	var response struct {
		Workspaces []struct {
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus workspace list: decode:", err)
		return 1
	}
	if len(response.Workspaces) == 0 {
		fmt.Fprintln(os.Stdout, "no workspaces")
		return 0
	}
	fmt.Fprintf(os.Stdout, "%-24s %-24s %s\n", "NAME", "DISPLAY NAME", "ROLE")
	for _, item := range response.Workspaces {
		fmt.Fprintf(os.Stdout, "%-24s %-24s %s\n", item.Name, item.DisplayName, item.Role)
	}
	return 0
}

func workspaceCreate(f *workspaceFlags, name string) int {
	status, raw, err := workspaceRequest(f, http.MethodPost, "/api/v1/workspaces", map[string]string{
		"name": name, "display_name": name, "description": f.description,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus workspace create:", err)
		return 1
	}
	if status != http.StatusCreated {
		return workspaceFail("create", status, raw)
	}
	fmt.Fprintln(os.Stdout, "created workspace", name)
	return 0
}

func workspaceDelete(f *workspaceFlags, name string) int {
	status, raw, err := workspaceRequest(f, http.MethodDelete, "/api/v1/workspaces/"+name, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus workspace delete:", err)
		return 1
	}
	if status != http.StatusNoContent {
		return workspaceFail("delete", status, raw)
	}
	fmt.Fprintln(os.Stdout, "deleted workspace", name)
	return 0
}

func workspaceFail(action string, status int, raw []byte) int {
	var response map[string]any
	_ = json.Unmarshal(raw, &response)
	message, _ := response["error"].(string)
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	fmt.Fprintf(os.Stderr, "nimbus workspace %s: HTTP %d: %s\n", action, status, message)
	return 1
}
