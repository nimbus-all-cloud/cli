package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// podFlags holds the parsed `nimbus pod` command line. Flags may appear
// anywhere after the subcommand (`nimbus pod push NAME --file F`).
type podFlags struct {
	endpoint    string
	token       string
	file        string
	owner       string
	workspace   string
	description string
	ttlS        float64
	force       bool
	positional  []string
}

const podUsage = `nimbus pod list|save NAME|load NAME|delete NAME|push NAME --file F|pull NAME --file F
      Manage shared state pods on a Nimbus server.
      Flags: --endpoint URL (or NIMBUS_ENDPOINT), --token T (or NIMBUS_TOKEN),
             --workspace W (or NIMBUS_WORKSPACE; default "default"),
             --file F (push/pull), --owner O (load; default user@host),
             --description D (save/push), --force (load without holding the lock).`

func init() {
	registerCommand("pod", podUsage, runPod)
}

func runPod(args []string) int {
	f, err := parsePodFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod: %v\n", err)
		return 2
	}
	if len(f.positional) == 0 {
		fmt.Fprintln(os.Stderr, "nimbus pod: missing action\n\nUsage:\n  "+podUsage)
		return 2
	}
	if f.endpoint == "" {
		f.endpoint = strings.TrimRight(os.Getenv("NIMBUS_ENDPOINT"), "/")
	}
	if f.endpoint == "" {
		fmt.Fprintln(os.Stderr, "nimbus pod: no endpoint: pass --endpoint or set NIMBUS_ENDPOINT")
		return 2
	}
	if f.token == "" {
		f.token = os.Getenv("NIMBUS_TOKEN")
	}
	if f.workspace == "" {
		f.workspace = envOr("NIMBUS_WORKSPACE", "default")
	}
	action := f.positional[0]
	name := ""
	if len(f.positional) > 1 {
		name = f.positional[1]
	}

	switch action {
	case "list":
		return podList(f)
	case "save":
		return podSave(f, name)
	case "load":
		return podLoad(f, name)
	case "delete":
		return podDelete(f, name)
	case "push":
		return podPush(f, name)
	case "pull":
		return podPull(f, name)
	default:
		fmt.Fprintf(os.Stderr, "nimbus pod: unknown action %q\n\nUsage:\n  %s\n", action, podUsage)
		return 2
	}
}

// parsePodFlags scans args for --flag[=value] pairs (anywhere in the line)
// and returns the rest as positionals.
func parsePodFlags(args []string) (*podFlags, error) {
	f := &podFlags{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			f.positional = append(f.positional, a)
			continue
		}
		key, val, hasVal := strings.Cut(a[2:], "=")
		needVal := func() error {
			if hasVal {
				return nil
			}
			if i+1 >= len(args) {
				return fmt.Errorf("flag --%s requires a value", key)
			}
			i++
			val, hasVal = args[i], true
			return nil
		}
		switch key {
		case "endpoint", "token", "workspace", "file", "owner", "description":
			if err := needVal(); err != nil {
				return nil, err
			}
		}
		switch key {
		case "endpoint":
			f.endpoint = strings.TrimRight(val, "/")
		case "token":
			f.token = val
		case "workspace":
			f.workspace = val
		case "file":
			f.file = val
		case "owner":
			f.owner = val
		case "description":
			f.description = val
		case "ttl":
			if err := needVal(); err != nil {
				return nil, err
			}
			v, err := strconv.ParseFloat(val, 64)
			if err != nil {
				return nil, fmt.Errorf("flag --ttl: %v", err)
			}
			f.ttlS = v
		case "force":
			f.force = true
		default:
			return nil, fmt.Errorf("unknown flag --%s", key)
		}
	}
	return f, nil
}

// podRequest issues one API call; the Authorization Bearer header is attached
// when a token is configured (enforced once auth lands).
func podRequest(f *podFlags, method, path string, body io.Reader, contentType string, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequest(method, f.endpoint+path, body)
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	req.Header.Set("X-Nimbus-Workspace", f.workspace)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp.StatusCode, data, err
}

// podFail prints a non-2xx API response in a uniform way.
func podFail(action string, status int, body []byte) int {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != "" {
		fmt.Fprintf(os.Stderr, "nimbus pod %s: server: %s (HTTP %d)\n", action, e.Error, status)
	} else {
		fmt.Fprintf(os.Stderr, "nimbus pod %s: HTTP %d: %s\n", action, status, strings.TrimSpace(string(body)))
	}
	return 1
}

type podListEntry struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	SizeBytes   int64  `json:"size_bytes"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	Locked      bool   `json:"locked"`
	Lock        *struct {
		Owner     string `json:"owner"`
		ExpiresAt string `json:"expires_at"`
	} `json:"lock,omitempty"`
}

func podList(f *podFlags) int {
	status, body, err := podRequest(f, http.MethodGet, "/api/v1/pods", nil, "", nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod list: %v\n", err)
		return 1
	}
	if status != http.StatusOK {
		return podFail("list", status, body)
	}
	var resp struct {
		Pods []podListEntry `json:"pods"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod list: decode: %v\n", err)
		return 1
	}
	if len(resp.Pods) == 0 {
		fmt.Println("no pods")
		return 0
	}
	fmt.Printf("%-24s %10s  %-20s  %s\n", "NAME", "SIZE", "CREATED", "LOCK")
	for _, p := range resp.Pods {
		lock := "-"
		if p.Locked && p.Lock != nil {
			lock = p.Lock.Owner + " (until " + p.Lock.ExpiresAt + ")"
		}
		fmt.Printf("%-24s %10d  %-20s  %s\n", p.Name, p.SizeBytes, p.CreatedAt, lock)
	}
	return 0
}

func podSave(f *podFlags, name string) int {
	if name == "" {
		fmt.Fprintln(os.Stderr, "nimbus pod save: NAME required")
		return 2
	}
	payload, _ := json.Marshal(map[string]string{"name": name, "description": f.description})
	status, body, err := podRequest(f, http.MethodPost, "/api/v1/pods", bytes.NewReader(payload), "application/json", nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod save: %v\n", err)
		return 1
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return podFail("save", status, body)
	}
	var p podListEntry
	_ = json.Unmarshal(body, &p)
	fmt.Printf("saved pod %s (%d bytes)\n", name, p.SizeBytes)
	return 0
}

func podLoad(f *podFlags, name string) int {
	if name == "" {
		fmt.Fprintln(os.Stderr, "nimbus pod load: NAME required")
		return 2
	}
	if f.force {
		status, body, err := podRequest(f, http.MethodPost, "/api/v1/pods/"+name+"/load?force=true", nil, "", nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus pod load: %v\n", err)
			return 1
		}
		if status != http.StatusOK {
			return podFail("load", status, body)
		}
		fmt.Printf("loaded pod %s (forced)\n", name)
		return 0
	}
	owner := f.owner
	if owner == "" {
		owner = defaultPodOwner()
	}
	// Acquire the workspace lock, load, then release (best effort).
	lockBody, _ := json.Marshal(map[string]any{"owner": owner, "ttl_s": f.ttlS})
	status, body, err := podRequest(f, http.MethodPost, "/api/v1/pods/"+name+"/lock", bytes.NewReader(lockBody), "application/json", nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod load: lock: %v\n", err)
		return 1
	}
	if status != http.StatusOK {
		return podFail("load(lock)", status, body)
	}
	hdr := map[string]string{"X-Nimbus-Owner": owner}
	status, body, err = podRequest(f, http.MethodPost, "/api/v1/pods/"+name+"/load", nil, "", hdr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod load: %v\n", err)
		return 1
	}
	// Release only on success; on failure keep the lock so the caller can
	// investigate (force-unlock with the API if it was a stale failure).
	if status != http.StatusOK {
		return podFail("load", status, body)
	}
	_, _, _ = podRequest(f, http.MethodDelete, "/api/v1/pods/"+name+"/lock", nil, "", hdr)
	fmt.Printf("loaded pod %s\n", name)
	return 0
}

func podDelete(f *podFlags, name string) int {
	if name == "" {
		fmt.Fprintln(os.Stderr, "nimbus pod delete: NAME required")
		return 2
	}
	status, body, err := podRequest(f, http.MethodDelete, "/api/v1/pods/"+name, nil, "", nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod delete: %v\n", err)
		return 1
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return podFail("delete", status, body)
	}
	fmt.Printf("deleted pod %s\n", name)
	return 0
}

func podPush(f *podFlags, name string) int {
	if name == "" || f.file == "" {
		fmt.Fprintln(os.Stderr, "nimbus pod push: NAME and --file required")
		return 2
	}
	data, err := os.ReadFile(f.file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod push: read %s: %v\n", f.file, err)
		return 1
	}
	path := "/api/v1/pods/" + name
	if f.description != "" {
		path += "?description=" + url.QueryEscape(f.description)
	}
	status, body, err := podRequest(f, http.MethodPut, path, bytes.NewReader(data), "application/gzip", nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod push: %v\n", err)
		return 1
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return podFail("push", status, body)
	}
	fmt.Printf("pushed pod %s (%d bytes)\n", name, len(data))
	return 0
}

func podPull(f *podFlags, name string) int {
	if name == "" || f.file == "" {
		fmt.Fprintln(os.Stderr, "nimbus pod pull: NAME and --file required")
		return 2
	}
	status, body, err := podRequest(f, http.MethodGet, "/api/v1/pods/"+name, nil, "", nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod pull: %v\n", err)
		return 1
	}
	if status != http.StatusOK {
		return podFail("pull", status, body)
	}
	if err := os.WriteFile(f.file, body, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus pod pull: write %s: %v\n", f.file, err)
		return 1
	}
	fmt.Printf("pulled pod %s to %s (%d bytes)\n", name, f.file, len(body))
	return 0
}

// defaultPodOwner derives a lock owner identity from user@host.
func defaultPodOwner() string {
	user := os.Getenv("USER")
	if user == "" {
		user = os.Getenv("USERNAME")
	}
	if user == "" {
		user = "nimbus"
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		return user
	}
	return user + "@" + host
}
