package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/testgen"
)

const generateUsage = `nimbus generate terratest [--module DIR] [--out FILE] [--package NAME]
      [--ai] [--force]
      Generate a review-gated, plan-only Terratest for a Terraform module.

AI mode is explicitly opt-in and requires NIMBUS_TESTGEN_AI_ENDPOINT and
NIMBUS_TESTGEN_AI_MODEL. Only extracted names/types/resources/outputs leave
the process; Terraform source, values, state, and credentials are not sent.
`

func init() { registerCommand("generate", generateUsage, runGenerate) }

func runGenerate(args []string) int {
	if len(args) == 0 || args[0] != "terratest" {
		fmt.Fprint(os.Stderr, generateUsage)
		return 2
	}
	flags := flag.NewFlagSet("nimbus generate terratest", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	moduleDir := flags.String("module", ".", "Terraform module directory")
	output := flags.String("out", "", "generated Go test path (default MODULE/test/nimbus_generated_test.go)")
	packageName := flags.String("package", "test", "generated Go package name")
	useAI := flags.Bool("ai", false, "request schema-only test cases from the configured AI endpoint")
	force := flags.Bool("force", false, "replace an existing generated file")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprint(os.Stderr, generateUsage)
		return 2
	}
	module, err := filepath.Abs(*moduleDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: %v\n", err)
		return 1
	}
	schema, err := testgen.Inspect(module)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: inspect module: %v\n", err)
		return 1
	}
	cases := []testgen.TestCase{testgen.BaselineCase(schema)}
	if *useAI {
		endpoint := strings.TrimSpace(os.Getenv("NIMBUS_TESTGEN_AI_ENDPOINT"))
		model := strings.TrimSpace(os.Getenv("NIMBUS_TESTGEN_AI_MODEL"))
		if endpoint == "" || model == "" {
			fmt.Fprintln(os.Stderr, "nimbus generate terratest: --ai requires NIMBUS_TESTGEN_AI_ENDPOINT and NIMBUS_TESTGEN_AI_MODEL")
			return 2
		}
		cases, err = testgen.Suggest(context.Background(), testgen.AIConfig{
			Endpoint: endpoint, Model: model, Token: os.Getenv("NIMBUS_TESTGEN_AI_TOKEN"), Timeout: 30 * time.Second,
		}, schema)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus generate terratest: AI suggestion: %v\n", err)
			return 1
		}
	}
	outputPath := *output
	if outputPath == "" {
		outputPath = filepath.Join(module, "test", "nimbus_generated_test.go")
	} else if !filepath.IsAbs(outputPath) {
		outputPath, err = filepath.Abs(outputPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus generate terratest: %v\n", err)
			return 1
		}
	}
	if _, err := os.Stat(outputPath); err == nil && !*force {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: %s already exists; review it or pass --force\n", outputPath)
		return 1
	} else if err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: %v\n", err)
		return 1
	}
	testDir := filepath.Dir(outputPath)
	terraformDir, err := filepath.Rel(testDir, module)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: resolve module path: %v\n", err)
		return 1
	}
	source, err := testgen.Generate(schema, cases, *packageName, terraformDir, *useAI)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: %v\n", err)
		return 1
	}
	if err := os.WriteFile(outputPath, source, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: %v\n", err)
		return 1
	}
	metadata := struct {
		Format      string         `json:"format"`
		GeneratedAt string         `json:"generated_at"`
		AIAssisted  bool           `json:"ai_assisted"`
		Schema      testgen.Schema `json:"schema"`
		Cases       int            `json:"cases"`
	}{"nimbus-terratest-generation-v1", time.Now().UTC().Format(time.RFC3339), *useAI, schema, len(cases)}
	encoded, _ := json.MarshalIndent(metadata, "", "  ")
	metadataPath := strings.TrimSuffix(outputPath, ".go") + ".metadata.json"
	if err := os.WriteFile(metadataPath, append(encoded, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus generate terratest: write metadata: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stdout, "generated %s\nmetadata %s\n", outputPath, metadataPath)
	fmt.Fprintln(os.Stdout, "review every placeholder and assertion, then run: NIMBUS_RUN_GENERATED_TESTS=1 nimbus test --module <module> -- go test ./...")
	return 0
}
