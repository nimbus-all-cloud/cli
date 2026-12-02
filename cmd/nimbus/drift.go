package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/fidelity"
)

const driftUsage = `nimbus drift replay --cassette FILE [--endpoint URL] [--token TOKEN]
      [--workspace NAME] [--report FILE] [--junit FILE] [--keep]
      Import a reviewed, sanitized real-cloud cassette, replay it against
      Nimbus in an isolated workspace, and emit deterministic drift evidence.`

func init() { registerCommand("drift", driftUsage, runDrift) }

type driftReport struct {
	Format         string                `json:"format"`
	Cassette       string                `json:"cassette"`
	CassetteSHA256 string                `json:"cassette_sha256"`
	CaptureID      string                `json:"capture_id"`
	Replay         fidelity.ReplayRun    `json:"replay"`
	Diffs          []fidelity.ReplayDiff `json:"diffs"`
	CalibratedAt   string                `json:"calibrated_at"`
}

func runDrift(args []string) int {
	if len(args) == 0 || args[0] != "replay" {
		fmt.Fprintln(os.Stderr, "Usage:\n  "+driftUsage)
		return 2
	}
	flags := flag.NewFlagSet("nimbus drift replay", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	cassettePath := flags.String("cassette", "", "sanitized nimbus-cassette-v1 JSON")
	endpoint := flags.String("endpoint", os.Getenv("NIMBUS_ENDPOINT"), "Nimbus admin endpoint")
	token := flags.String("token", os.Getenv("NIMBUS_TOKEN"), "Nimbus API token")
	workspace := flags.String("workspace", envOr("NIMBUS_WORKSPACE", "default"), "Nimbus workspace")
	reportPath := flags.String("report", "-", "JSON report path or - for stdout")
	junitPath := flags.String("junit", "", "optional JUnit XML path")
	keep := flags.Bool("keep", false, "keep imported capture and replay evidence in Nimbus")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if *cassettePath == "" || strings.TrimSpace(*endpoint) == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: --cassette and --endpoint/NIMBUS_ENDPOINT are required")
		return 2
	}
	controlEndpoint, err := validateNimbusControlEndpoint(*endpoint)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus drift replay:", err)
		return 2
	}
	raw, err := os.ReadFile(*cassettePath)
	if err != nil || len(raw) == 0 || len(raw) > 64<<20 {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: cassette is unreadable, empty, or exceeds 64 MiB")
		return 1
	}
	var cassette fidelity.Cassette
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&cassette); err != nil || cassette.Format != "nimbus-cassette-v1" {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: cassette must be nimbus-cassette-v1 JSON")
		return 1
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: cassette must contain exactly one JSON document")
		return 1
	}
	client := captureAPIClient{
		endpoint: controlEndpoint, token: *token, workspace: *workspace,
		client: &httpClientNoRedirect, responseLimit: 64 << 20,
	}
	var capture fidelity.Capture
	if err := client.request(context.Background(), "POST", "/api/v1/fidelity/captures/import", cassette, &capture); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: import:", err)
		return 1
	}
	if !*keep {
		defer func() {
			_ = client.request(context.Background(), "DELETE", "/api/v1/fidelity/captures/"+urlPathSegment(capture.ID), nil, nil)
		}()
	}
	isolated := true
	var replay fidelity.ReplayRun
	if err := client.request(context.Background(), "POST", "/api/v1/fidelity/captures/"+urlPathSegment(capture.ID)+"/replay", fidelity.ReplayInput{Isolated: &isolated}, &replay); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: replay:", err)
		return 1
	}
	var response struct {
		Diffs []fidelity.ReplayDiff `json:"diffs"`
	}
	if err := client.request(context.Background(), "GET", "/api/v1/fidelity/replays/"+urlPathSegment(replay.ID)+"/diffs", nil, &response); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: diffs:", err)
		return 1
	}
	digest := sha256.Sum256(raw)
	report := driftReport{Format: "nimbus-drift-report-v1", Cassette: filepath.Base(*cassettePath), CassetteSHA256: hex.EncodeToString(digest[:]), CaptureID: capture.ID, Replay: replay, Diffs: response.Diffs, CalibratedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	encoded, _ := json.MarshalIndent(report, "", "  ")
	if err := writeConformanceArtifact(*reportPath, append(encoded, '\n'), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "nimbus drift replay: write report:", err)
		return 1
	}
	if *junitPath != "" {
		encoded, err := driftJUnit(report)
		if err != nil || writeConformanceArtifact(*junitPath, encoded, 0o600) != nil {
			fmt.Fprintln(os.Stderr, "nimbus drift replay: write JUnit failed")
			return 1
		}
	}
	fmt.Fprintf(os.Stderr, "nimbus drift replay: matched=%d mismatched=%d skipped=%d errors=%d\n", replay.Matched, replay.Mismatched, replay.Skipped, replay.Errors)
	if replay.Status != "completed" || replay.Mismatched > 0 || replay.Skipped > 0 || replay.Errors > 0 {
		return 1
	}
	return 0
}

// Kept at package scope so tests can replace neither TLS policy nor redirects.
var httpClientNoRedirect = http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("redirects are disabled") }}

func driftJUnit(report driftReport) ([]byte, error) {
	suite := conformanceJUnitSuite{Name: "nimbus-drift-" + report.Replay.ID, Tests: len(report.Diffs), Failures: report.Replay.Mismatched + report.Replay.Errors + report.Replay.Skipped}
	for _, diff := range report.Diffs {
		item := conformanceJUnitCase{Name: fmt.Sprintf("interaction-%d", diff.Sequence), Classname: "nimbus.drift", Time: fmt.Sprintf("%.3f", float64(diff.LatencyMS)/1000)}
		if diff.Outcome != "matched" {
			message := diff.Error
			if message == "" {
				message = diff.Outcome
			}
			details, _ := json.Marshal(diff.Differences)
			item.Failure = &conformanceJUnitFailure{Message: message, Body: string(details)}
		}
		suite.Cases = append(suite.Cases, item)
	}
	raw, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(raw, '\n')...), nil
}
