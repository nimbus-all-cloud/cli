package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMarketplaceCatalogKeygenWritesNewProtectedFiles(t *testing.T) {
	directory := t.TempDir()
	publicPath := filepath.Join(directory, "catalog-public.key")
	privatePath := filepath.Join(directory, "catalog-private.key")
	if code := marketplaceCatalogKeygen([]string{"--public-out", publicPath, "--private-out", privatePath}); code != 0 {
		t.Fatalf("keygen exit code = %d", code)
	}
	publicRaw, err := os.ReadFile(publicPath)
	if err != nil {
		t.Fatal(err)
	}
	privateRaw, err := os.ReadFile(privatePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(publicRaw) == 0 || len(privateRaw) == 0 {
		t.Fatal("keygen wrote an empty key")
	}
	privateInfo, err := os.Stat(privatePath)
	if err != nil {
		t.Fatal(err)
	}
	if privateInfo.Mode().Perm() != 0o600 {
		t.Fatalf("private key permissions = %o, want 600", privateInfo.Mode().Perm())
	}
	original := append([]byte(nil), privateRaw...)
	if code := marketplaceCatalogKeygen([]string{"--public-out", publicPath, "--private-out", privatePath}); code == 0 {
		t.Fatal("keygen overwrote existing key files")
	}
	after, err := os.ReadFile(privatePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatal("existing private key changed after refused keygen")
	}
}

func TestMarketplaceCatalogSignRejectsTrailingJSON(t *testing.T) {
	directory := t.TempDir()
	payloadPath := filepath.Join(directory, "payload.json")
	privatePath := filepath.Join(directory, "private.key")
	publicPath := filepath.Join(directory, "public.key")
	outputPath := filepath.Join(directory, "catalog.json")
	if code := marketplaceCatalogKeygen([]string{"--public-out", publicPath, "--private-out", privatePath}); code != 0 {
		t.Fatalf("keygen exit code = %d", code)
	}
	payload := `{"format":"nimbus-marketplace-catalog-v1","catalog_id":"test","generated_at":"2026-09-11T00:00:00Z","expires_at":"2027-09-11T00:00:00Z","modules":[]} {}`
	if err := os.WriteFile(payloadPath, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := marketplaceCatalogSign([]string{"--payload", payloadPath, "--key", privatePath, "--out", outputPath}); code == 0 {
		t.Fatal("catalog sign accepted trailing JSON")
	}
	if _, err := os.Stat(outputPath); !os.IsNotExist(err) {
		t.Fatalf("signed output exists after rejected payload: %v", err)
	}
}
