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

	"github.com/nimbus-all-cloud/emulator/pkg/fidelity"
)

const replicateUsage = `nimbus replicate source list|create NAME|sync ID|delete ID | push SOURCE --file inventory.json [flags]
      Manage live inventory replication.
      Flags: --endpoint URL (or NIMBUS_ENDPOINT), --token T (or NIMBUS_TOKEN),
             --workspace NAME (or NIMBUS_WORKSPACE), --provider NAME, --mode push|pull,
             --url HTTPS_URL, --authorization-env ENV, --interval SECONDS,
             --prune, --conflict skip|overwrite, --disabled, --file PATH.`

func init() { registerCommand("replicate", replicateUsage, runReplicate) }

type replicateFlags struct {
	endpoint, token, workspace            string
	provider, mode, url, authorizationEnv string
	conflict, file                        string
	interval                              int
	prune, disabled                       bool
	positional                            []string
}

func parseReplicateFlags(args []string) (*replicateFlags, error) {
	flags := &replicateFlags{}
	for index := 0; index < len(args); index++ {
		argument := args[index]
		if !strings.HasPrefix(argument, "--") {
			flags.positional = append(flags.positional, argument)
			continue
		}
		key, value, supplied := strings.Cut(strings.TrimPrefix(argument, "--"), "=")
		takeValue := func() error {
			if supplied {
				return nil
			}
			if index+1 >= len(args) {
				return fmt.Errorf("flag --%s requires a value", key)
			}
			index++
			value = args[index]
			return nil
		}
		switch key {
		case "prune":
			flags.prune = true
			continue
		case "disabled":
			flags.disabled = true
			continue
		case "endpoint", "token", "workspace", "provider", "mode", "url", "authorization-env", "interval", "conflict", "file":
			if err := takeValue(); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("unknown flag --%s", key)
		}
		switch key {
		case "endpoint":
			flags.endpoint = strings.TrimRight(value, "/")
		case "token":
			flags.token = value
		case "workspace":
			flags.workspace = value
		case "provider":
			flags.provider = value
		case "mode":
			flags.mode = value
		case "url":
			flags.url = value
		case "authorization-env":
			flags.authorizationEnv = value
		case "interval":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return nil, fmt.Errorf("flag --interval: %w", err)
			}
			flags.interval = parsed
		case "conflict":
			flags.conflict = value
		case "file":
			flags.file = value
		}
	}
	return flags, nil
}

func (flags *replicateFlags) defaults() {
	if flags.endpoint == "" {
		flags.endpoint = strings.TrimRight(os.Getenv("NIMBUS_ENDPOINT"), "/")
	}
	if flags.token == "" {
		flags.token = os.Getenv("NIMBUS_TOKEN")
	}
	if flags.workspace == "" {
		flags.workspace = envOr("NIMBUS_WORKSPACE", "default")
	}
}

func replicateRequest(flags *replicateFlags, method, path string, body []byte) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequest(method, flags.endpoint+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if flags.token != "" {
		request.Header.Set("Authorization", "Bearer "+flags.token)
	}
	request.Header.Set("X-Nimbus-Workspace", flags.workspace)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 12<<20))
	return response.StatusCode, raw, err
}

func replicateFailure(action string, status int, raw []byte) int {
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	if body.Error == "" {
		body.Error = strings.TrimSpace(string(raw))
	}
	fmt.Fprintf(os.Stderr, "nimbus replicate %s: HTTP %d: %s\n", action, status, body.Error)
	return 1
}

func runReplicate(args []string) int {
	flags, err := parseReplicateFlags(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate:", err)
		return 2
	}
	flags.defaults()
	if flags.endpoint == "" {
		fmt.Fprintln(os.Stderr, "nimbus replicate: --endpoint or NIMBUS_ENDPOINT is required")
		return 2
	}
	if len(flags.positional) == 0 {
		fmt.Fprintln(os.Stderr, "nimbus replicate: missing action\n\nUsage:\n  "+replicateUsage)
		return 2
	}
	if flags.positional[0] == "push" {
		if len(flags.positional) < 2 || flags.file == "" {
			fmt.Fprintln(os.Stderr, "nimbus replicate push: SOURCE and --file are required")
			return 2
		}
		return replicatePush(flags, flags.positional[1])
	}
	if flags.positional[0] != "source" || len(flags.positional) < 2 {
		fmt.Fprintln(os.Stderr, "nimbus replicate: expected source ACTION or push SOURCE")
		return 2
	}
	action := flags.positional[1]
	identifier := ""
	if len(flags.positional) > 2 {
		identifier = flags.positional[2]
	}
	switch action {
	case "list":
		return replicateSourceList(flags)
	case "create":
		return replicateSourceCreate(flags, identifier)
	case "sync":
		return replicateSourceSync(flags, identifier)
	case "delete":
		return replicateSourceDelete(flags, identifier)
	default:
		fmt.Fprintf(os.Stderr, "nimbus replicate source: unknown action %q\n", action)
		return 2
	}
}

func replicateSourceList(flags *replicateFlags) int {
	status, raw, err := replicateRequest(flags, http.MethodGet, "/api/v1/fidelity/replication/sources", nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate source list:", err)
		return 1
	}
	if status != http.StatusOK {
		return replicateFailure("source list", status, raw)
	}
	var response struct {
		Sources []fidelity.ReplicationSource `json:"sources"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate source list: decode:", err)
		return 1
	}
	if len(response.Sources) == 0 {
		fmt.Fprintln(os.Stdout, "no replication sources")
		return 0
	}
	fmt.Fprintf(os.Stdout, "%-28s %-24s %-6s %-9s %-12s %s\n", "ID", "NAME", "MODE", "PROVIDER", "STATUS", "LAST SYNC")
	for _, source := range response.Sources {
		fmt.Fprintf(os.Stdout, "%-28s %-24s %-6s %-9s %-12s %s\n", source.ID, truncateCLI(source.Name, 24), source.Mode,
			source.Provider, source.LastStatus, source.LastSyncedAt)
	}
	return 0
}

func replicateSourceCreate(flags *replicateFlags, name string) int {
	if strings.TrimSpace(name) == "" {
		fmt.Fprintln(os.Stderr, "nimbus replicate source create: NAME is required")
		return 2
	}
	if flags.mode == "" {
		flags.mode = "push"
	}
	if flags.conflict == "" {
		flags.conflict = "skip"
	}
	enabled := !flags.disabled
	input := fidelity.ReplicationSourceInput{
		Name: name, Provider: flags.provider, Mode: flags.mode, URL: flags.url,
		AuthorizationEnv: flags.authorizationEnv, IntervalSeconds: flags.interval,
		Prune: flags.prune, ConflictPolicy: flags.conflict, Enabled: &enabled,
	}
	payload, _ := json.Marshal(input)
	status, raw, err := replicateRequest(flags, http.MethodPost, "/api/v1/fidelity/replication/sources", payload)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate source create:", err)
		return 1
	}
	if status != http.StatusCreated {
		return replicateFailure("source create", status, raw)
	}
	var source fidelity.ReplicationSource
	if err := json.Unmarshal(raw, &source); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate source create: decode:", err)
		return 1
	}
	fmt.Fprintln(os.Stdout, source.ID)
	return 0
}

func replicateSourceSync(flags *replicateFlags, id string) int {
	if id == "" {
		fmt.Fprintln(os.Stderr, "nimbus replicate source sync: ID is required")
		return 2
	}
	status, raw, err := replicateRequest(flags, http.MethodPost, "/api/v1/fidelity/replication/sources/"+urlPathSegment(id)+"/sync", nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate source sync:", err)
		return 1
	}
	if status != http.StatusOK {
		return replicateFailure("source sync", status, raw)
	}
	var run fidelity.ReplicationRun
	_ = json.Unmarshal(raw, &run)
	fmt.Fprintf(os.Stdout, "run %d: %s discovered=%d imported=%d updated=%d skipped=%d conflicted=%d pruned=%d errors=%d\n",
		run.ID, run.Status, run.Discovered, run.Imported, run.Updated, run.Skipped, run.Conflicted, run.Pruned, run.Errors)
	return 0
}

func replicateSourceDelete(flags *replicateFlags, id string) int {
	if id == "" {
		fmt.Fprintln(os.Stderr, "nimbus replicate source delete: ID is required")
		return 2
	}
	status, raw, err := replicateRequest(flags, http.MethodDelete, "/api/v1/fidelity/replication/sources/"+urlPathSegment(id), nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate source delete:", err)
		return 1
	}
	if status != http.StatusNoContent {
		return replicateFailure("source delete", status, raw)
	}
	fmt.Fprintln(os.Stdout, "deleted replication source", id)
	return 0
}

func replicatePush(flags *replicateFlags, sourceID string) int {
	raw, err := os.ReadFile(flags.file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate push: read:", err)
		return 1
	}
	if len(raw) > 10<<20 {
		fmt.Fprintln(os.Stderr, "nimbus replicate push: inventory exceeds 10 MiB")
		return 1
	}
	var inventory fidelity.Inventory
	if err := json.Unmarshal(raw, &inventory); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate push: invalid inventory JSON:", err)
		return 1
	}
	status, response, err := replicateRequest(flags, http.MethodPost,
		"/api/v1/fidelity/replication/sources/"+urlPathSegment(sourceID)+"/inventory", raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus replicate push:", err)
		return 1
	}
	if status != http.StatusOK {
		return replicateFailure("push", status, response)
	}
	var run fidelity.ReplicationRun
	_ = json.Unmarshal(response, &run)
	fmt.Fprintf(os.Stdout, "run %d: %s discovered=%d imported=%d updated=%d skipped=%d conflicted=%d pruned=%d errors=%d\n",
		run.ID, run.Status, run.Discovered, run.Imported, run.Updated, run.Skipped, run.Conflicted, run.Pruned, run.Errors)
	return 0
}

func urlPathSegment(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "/", "%2F"), "?", "%3F")
}
