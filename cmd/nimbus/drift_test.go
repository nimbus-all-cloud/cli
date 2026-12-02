package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nimbus-all-cloud/emulator/pkg/fidelity"
)

func TestDriftReplayProducesEvidenceAndCleansCapture(t *testing.T) {
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer nim_test" || r.Header.Get("X-Nimbus-Workspace") != "customer" {
			t.Fatalf("missing auth/workspace headers")
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/fidelity/captures/import":
			_ = json.NewEncoder(w).Encode(fidelity.Capture{ID: "cap_1", Name: "real", Status: "stopped"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/fidelity/captures/cap_1/replay":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(fidelity.ReplayRun{ID: "replay_1", Status: "completed", Total: 1, Matched: 1})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/fidelity/replays/replay_1/diffs":
			_ = json.NewEncoder(w).Encode(map[string]any{"diffs": []fidelity.ReplayDiff{{Sequence: 1, Outcome: "matched"}}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/fidelity/captures/cap_1":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	directory := t.TempDir()
	cassette := filepath.Join(directory, "real.json")
	report := filepath.Join(directory, "report.json")
	junit := filepath.Join(directory, "junit.xml")
	raw := `{"format":"nimbus-cassette-v1","capture":{"name":"real"},"interactions":[]}`
	if err := os.WriteFile(cassette, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	code := runDrift([]string{"replay", "--cassette", cassette, "--endpoint", server.URL, "--token", "nim_test", "--workspace", "customer", "--report", report, "--junit", junit})
	if code != 0 || !deleted {
		t.Fatalf("exit=%d deleted=%t", code, deleted)
	}
	encoded, err := os.ReadFile(report)
	if err != nil || !strings.Contains(string(encoded), `"matched": 1`) || strings.Contains(string(encoded), "nim_test") {
		t.Fatalf("report = %s err=%v", encoded, err)
	}
	xml, err := os.ReadFile(junit)
	if err != nil || !strings.Contains(string(xml), `failures="0"`) {
		t.Fatalf("junit = %s err=%v", xml, err)
	}
}

func TestDriftReplayFailsOnMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/import"):
			_ = json.NewEncoder(w).Encode(fidelity.Capture{ID: "cap_1", Status: "stopped"})
		case strings.HasSuffix(r.URL.Path, "/replay"):
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(fidelity.ReplayRun{ID: "run_1", Status: "completed", Total: 1, Mismatched: 1})
		case strings.HasSuffix(r.URL.Path, "/diffs"):
			_ = json.NewEncoder(w).Encode(map[string]any{"diffs": []fidelity.ReplayDiff{{Sequence: 1, Outcome: "mismatched"}}})
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	directory := t.TempDir()
	cassette := filepath.Join(directory, "real.json")
	_ = os.WriteFile(cassette, []byte(`{"format":"nimbus-cassette-v1","capture":{"name":"real"},"interactions":[]}`), 0o600)
	if code := runDrift([]string{"replay", "--cassette", cassette, "--endpoint", server.URL, "--report", filepath.Join(directory, "report.json")}); code != 1 {
		t.Fatalf("exit = %d", code)
	}
}
