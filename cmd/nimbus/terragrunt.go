package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/terragruntadapter"
)

const terragruntUsage = `nimbus terragrunt run|render-mocks
      Run a plan/validate across a Terragrunt stack against an ephemeral Nimbus,
      or render a reviewed native dependency mock include.

Usage:
  nimbus terragrunt run [--root DIR] [--action plan|validate] [--tf-path PATH]
      [--mocks CONTRACT.json] [--junit PATH] [--evidence PATH] [--timeout DUR]
      [--keep] [--workdir DIR] [-- TERRAGRUNT_ARGS...]
  nimbus terragrunt render-mocks --contract CONTRACT.json --out nimbus-mocks.hcl
`

func init() { registerCommand("terragrunt", terragruntUsage, runTerragrunt) }

func runTerragrunt(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, terragruntUsage)
		return 2
	}
	switch args[0] {
	case "run":
		return runTerragruntStack(args[1:])
	case "render-mocks":
		return renderTerragruntMocks(args[1:])
	default:
		fmt.Fprint(os.Stderr, terragruntUsage)
		return 2
	}
}

func renderTerragruntMocks(args []string) int {
	flags := flag.NewFlagSet("nimbus terragrunt render-mocks", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	contractPath := flags.String("contract", "", "Nimbus Terragrunt mock contract JSON")
	output := flags.String("out", "", "generated HCL path")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *contractPath == "" || *output == "" || flags.NArg() != 0 {
		fmt.Fprint(os.Stderr, terragruntUsage)
		return 2
	}
	contract, err := terragruntadapter.Load(*contractPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus terragrunt render-mocks: %v\n", err)
		return 1
	}
	rendered, err := terragruntadapter.Render(contract)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus terragrunt render-mocks: %v\n", err)
		return 1
	}
	if parent := filepath.Dir(*output); parent != "." && parent != "" {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			fmt.Fprintf(os.Stderr, "nimbus terragrunt render-mocks: %v\n", err)
			return 1
		}
	}
	if err := os.WriteFile(filepath.Clean(*output), rendered, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus terragrunt render-mocks: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stdout, "wrote %s\n", *output)
	return 0
}

func runTerragruntStack(args []string) int {
	flags := flag.NewFlagSet("nimbus terragrunt run", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	root := flags.String("root", ".", "Terragrunt stack root")
	action := flags.String("action", "plan", "safe Terragrunt action: plan or validate")
	binary := flags.String("binary", "terragrunt", "Terragrunt executable")
	tfPath := flags.String("tf-path", "tofu", "OpenTofu or Terraform executable used by Terragrunt")
	mocks := flags.String("mocks", "", "dependency mock contract JSON")
	fixture := flags.String("fixture", "", "Terraform state fixture imported before the stack runs")
	junit := flags.String("junit", "", "JUnit request evidence output")
	evidence := flags.String("evidence", "", "complete session evidence tar.gz output")
	timeout := flags.Duration("timeout", 30*time.Minute, "maximum stack runtime")
	keep := flags.Bool("keep", false, "keep the ephemeral Nimbus state directory")
	workdir := flags.String("workdir", "", "explicit Nimbus state directory")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	*action = strings.ToLower(strings.TrimSpace(*action))
	if *action != "plan" && *action != "validate" {
		fmt.Fprintln(os.Stderr, "nimbus terragrunt run: --action must be plan or validate; apply/destroy are intentionally unavailable")
		return 2
	}
	resolvedBinary, err := exec.LookPath(*binary)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus terragrunt run: find Terragrunt: %v\n", err)
		return 1
	}
	resolvedTF, err := exec.LookPath(*tfPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus terragrunt run: find OpenTofu/Terraform: %v\n", err)
		return 1
	}
	extraEnv := map[string]string{
		"TG_TF_PATH": resolvedTF, "TERRAGRUNT_TFPATH": resolvedTF,
		"TG_NON_INTERACTIVE": "true", "TERRAGRUNT_NON_INTERACTIVE": "true",
	}
	var generatedMocks string
	if *mocks != "" {
		included, err := terragruntadapter.ReferencesMockInclude(*root)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus terragrunt run: inspect mock include: %v\n", err)
			return 1
		}
		if !included {
			fmt.Fprintln(os.Stderr, "nimbus terragrunt run: --mocks requires a reviewed include block that reads NIMBUS_TERRAGRUNT_MOCKS_FILE; see the Nimbus testing guide")
			return 2
		}
		contract, err := terragruntadapter.Load(*mocks)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus terragrunt run: mock contract: %v\n", err)
			return 1
		}
		rendered, err := terragruntadapter.Render(contract)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus terragrunt run: render mocks: %v\n", err)
			return 1
		}
		file, err := os.CreateTemp("", "nimbus-terragrunt-mocks-*.hcl")
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus terragrunt run: create mock include: %v\n", err)
			return 1
		}
		generatedMocks = file.Name()
		if err := file.Chmod(0o600); err == nil {
			_, err = file.Write(rendered)
		}
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			_ = os.Remove(generatedMocks)
			fmt.Fprintf(os.Stderr, "nimbus terragrunt run: write mock include: %v\n", errorsJoin(err, closeErr))
			return 1
		}
		defer os.Remove(generatedMocks)
		extraEnv["NIMBUS_TERRAGRUNT_MOCKS_FILE"] = generatedMocks
		fmt.Fprintf(os.Stdout, "nimbus: dependency mocks %s (exposed as NIMBUS_TERRAGRUNT_MOCKS_FILE)\n", generatedMocks)
	}
	command := []string{resolvedBinary, "run", "--all", *action}
	command = append(command, flags.Args()...)
	return executeTest(testOptions{
		junitPath: *junit, evidencePath: *evidence, keep: *keep, timeout: *timeout,
		moduleDir: *root, fixturePath: *fixture, workdir: *workdir, cmd: command,
		extraEnv: extraEnv, sessionSource: "nimbus-terragrunt",
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr,
	})
}

func errorsJoin(first, second error) error {
	if first != nil {
		return first
	}
	return second
}
