package main

import (
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nimbus-all-cloud/emulator/pkg/conformancepack"
)

const conformanceUsage = `nimbus conformance validate --pack FILE
nimbus conformance run --pack FILE [--endpoint URL] [--token TOKEN]
      [--workspace NAME] [--var NAME=VALUE] [--report FILE] [--junit FILE]
      Validate or run a bounded declarative customer conformance pack.
      Packs issue HTTP requests only; they cannot execute host commands.`

func init() { registerCommand("conformance", conformanceUsage, runConformance) }

type conformanceVariables map[string]string

func (values conformanceVariables) String() string { return "NAME=VALUE" }
func (values conformanceVariables) Set(value string) error {
	name, content, found := strings.Cut(value, "=")
	if !found || strings.TrimSpace(name) == "" {
		return fmt.Errorf("variables must use NAME=VALUE")
	}
	values[name] = content
	return nil
}

func runConformance(args []string) int {
	if len(args) == 0 || (args[0] != "validate" && args[0] != "run") {
		fmt.Fprintln(os.Stderr, "Usage:\n  "+conformanceUsage)
		return 2
	}
	action := args[0]
	flags := flag.NewFlagSet("nimbus conformance "+action, flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	packPath := flags.String("pack", "", "conformance pack JSON")
	endpoint := flags.String("endpoint", firstNonempty(os.Getenv("NIMBUS_SDK_ENDPOINT"), os.Getenv("NIMBUS_ENDPOINT")), "Nimbus endpoint")
	token := flags.String("token", os.Getenv("NIMBUS_TOKEN"), "Nimbus API token")
	workspace := flags.String("workspace", envOr("NIMBUS_WORKSPACE", "default"), "Nimbus workspace")
	reportPath := flags.String("report", "-", "JSON report path or - for stdout")
	junitPath := flags.String("junit", "", "optional JUnit XML path")
	variables := conformanceVariables{}
	flags.Var(variables, "var", "pack variable NAME=VALUE (repeatable)")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if *packPath == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "nimbus conformance: --pack FILE is required")
		return 2
	}
	raw, err := os.ReadFile(*packPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus conformance: read pack:", err)
		return 1
	}
	pack, digest, err := conformancepack.Parse(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus conformance: invalid pack:", err)
		return 1
	}
	if action == "validate" {
		fmt.Fprintf(os.Stdout, "%s %s (%d steps) sha256:%s\n", pack.Name, pack.Version, len(pack.Steps), digest)
		return 0
	}
	if strings.TrimSpace(*endpoint) == "" {
		fmt.Fprintln(os.Stderr, "nimbus conformance: --endpoint, NIMBUS_SDK_ENDPOINT, or NIMBUS_ENDPOINT is required")
		return 2
	}
	report, err := (conformancepack.Runner{Endpoint: *endpoint, Token: *token, Workspace: *workspace, Variables: variables}).Run(pack, digest)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus conformance:", err)
		return 1
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil || writeConformanceArtifact(*reportPath, append(encoded, '\n'), 0o600) != nil {
		fmt.Fprintln(os.Stderr, "nimbus conformance: write report failed")
		return 1
	}
	if *junitPath != "" {
		encoded, err := conformanceJUnit(report)
		if err != nil || writeConformanceArtifact(*junitPath, encoded, 0o600) != nil {
			fmt.Fprintln(os.Stderr, "nimbus conformance: write JUnit failed")
			return 1
		}
	}
	fmt.Fprintf(os.Stderr, "nimbus conformance: %d passed, %d failed\n", report.Passed, report.Failed)
	if report.Failed > 0 {
		return 1
	}
	return 0
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func writeConformanceArtifact(path string, content []byte, mode os.FileMode) error {
	if path == "-" {
		_, err := os.Stdout.Write(content)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, mode)
}

type conformanceJUnitSuite struct {
	XMLName  xml.Name               `xml:"testsuite"`
	Name     string                 `xml:"name,attr"`
	Tests    int                    `xml:"tests,attr"`
	Failures int                    `xml:"failures,attr"`
	Cases    []conformanceJUnitCase `xml:"testcase"`
}

type conformanceJUnitCase struct {
	Name      string                   `xml:"name,attr"`
	Classname string                   `xml:"classname,attr"`
	Time      string                   `xml:"time,attr"`
	Failure   *conformanceJUnitFailure `xml:"failure,omitempty"`
}

type conformanceJUnitFailure struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

func conformanceJUnit(report conformancepack.Report) ([]byte, error) {
	suite := conformanceJUnitSuite{Name: "nimbus-conformance-" + report.Pack, Tests: len(report.Results), Failures: report.Failed}
	for _, result := range report.Results {
		item := conformanceJUnitCase{Name: result.Name, Classname: report.Pack, Time: fmt.Sprintf("%.3f", float64(result.DurationMS)/1000)}
		if len(result.Failures) > 0 {
			item.Failure = &conformanceJUnitFailure{Message: result.Failures[0], Body: strings.Join(result.Failures, "\n")}
		}
		suite.Cases = append(suite.Cases, item)
	}
	raw, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(raw, '\n')...), nil
}
