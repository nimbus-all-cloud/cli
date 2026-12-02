package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundleCLIKeygenCreateVerify(t *testing.T) {
	stdout, stderr, code := runBin(t, "bundle", "keygen")
	if code != 0 {
		t.Fatalf("keygen = %d stderr=%s", code, stderr)
	}
	var public, private string
	for _, line := range strings.Split(stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "public_key":
			public = fields[1]
		case "private_key":
			private = fields[1]
		}
	}
	if public == "" || private == "" {
		t.Fatalf("missing keys:\n%s", stdout)
	}
	directory := t.TempDir()
	artifact := filepath.Join(directory, "image.tar")
	if err := os.WriteFile(artifact, []byte("offline image"), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(directory, "nimbus-airgap.tar.gz")
	stdout, stderr, code = runBin(t, "bundle", "create", "--output", bundle, "--version", "1.0.0",
		"--key", private, "--created-at", "2026-08-30T00:00:00Z", "--image", "github.com/nimbus-all-cloud/emulator/emulator:1.0.0@sha256:abc",
		"--artifact", "images/nimbus-emulator.tar="+artifact)
	if code != 0 || !strings.Contains(stdout, "CREATED") {
		t.Fatalf("create = %d stdout=%s stderr=%s", code, stdout, stderr)
	}
	stdout, stderr, code = runBin(t, "bundle", "verify", "--public-key", public, bundle)
	if code != 0 || !strings.Contains(stdout, "VERIFIED") {
		t.Fatalf("verify = %d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if _, _, code := runBin(t, "bundle", "verify", bundle); code != 1 {
		t.Fatalf("stock trust root should reject private test key, got %d", code)
	}
}

func TestBundleCLIUsage(t *testing.T) {
	for _, args := range [][]string{{"bundle"}, {"bundle", "create"}, {"bundle", "verify"}, {"bundle", "wat"}} {
		if _, _, code := runBin(t, args...); code != 2 {
			t.Fatalf("%v exit = %d, want 2", args, code)
		}
	}
}
