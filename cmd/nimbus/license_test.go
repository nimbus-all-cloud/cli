package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLicenseKeygenIssueVerifyRoundTrip drives the compiled CLI:
// keygen → issue with the printed private key → parse/verify the license
// structure (signature can't verify under the embedded vendor key since
// keygen produced a fresh pair — verified separately in internal/licensing).
func TestLicenseKeygenIssueVerifyRoundTrip(t *testing.T) {
	dir := t.TempDir()

	// 1. keygen prints a parseable keypair.
	stdout, _, code := runBin(t, "license", "keygen")
	if code != 0 {
		t.Fatalf("keygen exit %d", code)
	}
	var pubLine, privLine string
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(line, "public_key:") {
			pubLine = strings.TrimSpace(strings.TrimPrefix(line, "public_key:"))
		}
		if strings.HasPrefix(line, "private_key:") {
			privLine = strings.Fields(strings.TrimPrefix(line, "private_key:"))[0]
		}
	}
	if pubLine == "" || privLine == "" {
		t.Fatalf("keygen output missing keys:\n%s", stdout)
	}
	if !strings.Contains(stdout, "ROTATION PROCEDURE") {
		t.Fatal("keygen should print rotation instructions")
	}

	// 2. issue with the private key from a file.
	keyFile := filepath.Join(dir, "vendor.key")
	if err := os.WriteFile(keyFile, []byte(privLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	licFile := filepath.Join(dir, "license.json")
	_, stderr, code := runBin(t, "license", "issue",
		"--key", keyFile, "--tier", "team", "--subject", "Acme Corp",
		"--days", "365", "--max-workspaces", "10", "--out", licFile)
	if code != 0 {
		t.Fatalf("issue exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "does not match the compiled-in vendor public key") {
		t.Fatalf("issue should warn for a non-vendor key, stderr: %s", stderr)
	}
	data, err := os.ReadFile(licFile)
	if err != nil {
		t.Fatal(err)
	}
	var issued struct {
		Payload struct {
			Version          int    `json:"version"`
			LicenseID        string `json:"license_id"`
			OfflineGraceDays int    `json:"offline_grace_days"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(data, &issued); err != nil {
		t.Fatal(err)
	}
	if issued.Payload.Version != 2 || issued.Payload.LicenseID == "" || issued.Payload.OfflineGraceDays != 14 {
		t.Fatalf("issued v2 payload = %+v", issued.Payload)
	}

	// 3. verify rejects it (fresh key ≠ embedded vendor key) with exit 1.
	stdout, stderr, code = runBin(t, "license", "verify", licFile)
	if code != 1 {
		t.Fatalf("verify of non-vendor license: exit %d (want 1), out=%s err=%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "INVALID") {
		t.Fatalf("verify should print INVALID, got: %s", stderr)
	}

	// 4. Usage errors.
	if _, _, code := runBin(t, "license"); code != 2 {
		t.Fatalf("bare 'license' exit %d, want 2", code)
	}
	if _, _, code := runBin(t, "license", "verify"); code != 2 {
		t.Fatalf("verify without path: exit %d, want 2", code)
	}
	if _, _, code := runBin(t, "license", "issue", "--tier", "team"); code != 2 {
		t.Fatalf("issue missing flags: exit %d, want 2", code)
	}
}

// TestLicenseVerifyMalformed: garbage files fail verification.
func TestLicenseVerifyMalformed(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, code := runBin(t, "license", "verify", bad)
	if code != 1 {
		t.Fatalf("verify malformed: exit %d, want 1", code)
	}
}
