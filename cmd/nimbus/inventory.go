package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/inventorycollect"
)

const inventoryUsage = `nimbus inventory collect PROVIDER [flags]
      Collect AWS, Azure, or GCP inventory with the provider's official CLI
      and emit nimbus-inventory-v1 JSON for "nimbus replicate push".
      Flags: --input FILE (normalize an existing CLI JSON response),
             --output FILE (default stdout), --region AWS_REGION,
             --subscription AZURE_SUBSCRIPTION, --project GCP_PROJECT,
             --timeout DUR (default 2m).`

func init() { registerCommand("inventory", inventoryUsage, runInventory) }

func runInventory(args []string) int {
	if len(args) == 0 || args[0] != "collect" {
		fmt.Fprintln(os.Stderr, "nimbus inventory: expected collect PROVIDER\n\nUsage:\n  "+inventoryUsage)
		return 2
	}
	flags := flag.NewFlagSet("nimbus inventory collect", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	input := flags.String("input", "", "existing official CLI JSON response")
	output := flags.String("output", "-", "inventory output file or - for stdout")
	region := flags.String("region", envOr("AWS_REGION", "us-east-1"), "AWS region")
	subscription := flags.String("subscription", "", "Azure subscription")
	project := flags.String("project", "", "Google Cloud project")
	timeout := flags.Duration("timeout", 2*time.Minute, "official CLI timeout")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "nimbus inventory collect: PROVIDER is required")
		return 2
	}
	provider := strings.ToLower(flags.Arg(0))
	if provider != "aws" && provider != "azure" && provider != "gcp" {
		fmt.Fprintln(os.Stderr, "nimbus inventory collect: provider must be aws, azure, or gcp")
		return 2
	}
	if *timeout < time.Second || *timeout > 30*time.Minute {
		fmt.Fprintln(os.Stderr, "nimbus inventory collect: --timeout must be between 1s and 30m")
		return 2
	}

	var raw []byte
	var err error
	if *input != "" {
		raw, err = readBoundedInventoryInput(*input)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		defer cancel()
		raw, err = collectWithCLI(ctx, provider, *region, *subscription, *project)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus inventory collect:", err)
		return 1
	}
	inventory, err := inventorycollect.Normalize(provider, raw, *region)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus inventory collect:", err)
		return 1
	}
	encoded, _ := json.MarshalIndent(inventory, "", "  ")
	encoded = append(encoded, '\n')
	if *output == "-" {
		_, err = os.Stdout.Write(encoded)
	} else {
		err = os.WriteFile(*output, encoded, 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus inventory collect: write output:", err)
		return 1
	}
	return 0
}

func readBoundedInventoryInput(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	limited := &io.LimitedReader{R: file, N: 50<<20 + 1}
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(raw) > 50<<20 {
		return nil, fmt.Errorf("input exceeds 50 MiB")
	}
	return raw, nil
}

func collectWithCLI(ctx context.Context, provider, region, subscription, project string) ([]byte, error) {
	if !safeCLISelector(region, true) || !safeCLISelector(subscription, false) || !safeCLISelector(project, false) {
		return nil, errors.New("region, subscription, and project selectors must be bounded printable values and must not begin with '-'")
	}
	var command string
	var args []string
	switch provider {
	case "aws":
		command = "aws"
		args = []string{"resourcegroupstaggingapi", "get-resources", "--region", region, "--output", "json", "--no-cli-pager"}
	case "azure":
		command = "az"
		args = []string{"resource", "list", "--output", "json", "--only-show-errors"}
		if strings.TrimSpace(subscription) != "" {
			args = append(args, "--subscription", subscription)
		}
	case "gcp":
		if strings.TrimSpace(project) == "" {
			return nil, errors.New("--project is required for the GCP collector")
		}
		command = "gcloud"
		args = []string{"asset", "search-all-resources", "--scope=projects/" + project, "--format=json", "--quiet"}
	}
	binary, err := exec.LookPath(command)
	if err != nil {
		return nil, fmt.Errorf("official %s CLI %q was not found", provider, command)
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	stdout := &boundedCommandOutput{limit: 50 << 20}
	stderr := &boundedCommandOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()
	if stdout.exceeded {
		return nil, fmt.Errorf("official %s CLI output exceeds 50 MiB", provider)
	}
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if len(message) > 1024 {
			message = message[:1024]
		}
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("official %s CLI failed: %s", provider, message)
	}
	return stdout.Bytes(), nil
}

func safeCLISelector(value string, required bool) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return !required
	}
	if len(value) > 256 || strings.HasPrefix(value, "-") || strings.ContainsAny(value, "\x00\r\n") {
		return false
	}
	return true
}

type boundedCommandOutput struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
}

func (output *boundedCommandOutput) Write(value []byte) (int, error) {
	written := len(value)
	remaining := output.limit - output.buffer.Len()
	if remaining > 0 {
		if remaining > len(value) {
			remaining = len(value)
		}
		_, _ = output.buffer.Write(value[:remaining])
	}
	if written > remaining {
		output.exceeded = true
	}
	return written, nil
}

func (output *boundedCommandOutput) Bytes() []byte  { return output.buffer.Bytes() }
func (output *boundedCommandOutput) String() string { return output.buffer.String() }
