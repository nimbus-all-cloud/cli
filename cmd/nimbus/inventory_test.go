package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nimbus-all-cloud/emulator/pkg/fidelity"
)

func TestInventoryCollectNormalizesExistingProviderOutput(t *testing.T) {
	directory := t.TempDir()
	input := filepath.Join(directory, "aws.json")
	output := filepath.Join(directory, "inventory.json")
	raw := `{"ResourceTagMappingList":[{"ResourceARN":"arn:aws:eks:us-east-1:123456789012:cluster/demo","Tags":[{"Key":"credential","Value":"must-not-copy"}]}]}`
	if err := os.WriteFile(input, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runInventory([]string{"collect", "--input", input, "--output", output, "aws"}); code != 0 {
		t.Fatalf("inventory collect exit = %d", code)
	}
	encoded, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var inventory fidelity.Inventory
	if err := json.Unmarshal(encoded, &inventory); err != nil {
		t.Fatal(err)
	}
	if len(inventory.Resources) != 1 || inventory.Resources[0].Service != "eks" || inventory.Resources[0].Type != "cluster" {
		t.Fatalf("inventory = %#v", inventory)
	}
	if string(encoded) == raw || len(inventory.Resources[0].Attributes) != 0 {
		t.Fatalf("cloud metadata was copied into safe inventory: %s", encoded)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("inventory output permissions = %v", info.Mode().Perm())
	}
}

func TestInventoryCollectRejectsUnknownProvider(t *testing.T) {
	if code := runInventory([]string{"collect", "github"}); code != 2 {
		t.Fatalf("unknown provider exit = %d", code)
	}
}

func TestInventoryCollectorBoundsSelectorsAndCommandOutput(t *testing.T) {
	for _, value := range []string{"-other-flag", "line\nvalue", strings.Repeat("x", 257)} {
		if safeCLISelector(value, true) {
			t.Fatalf("unsafe selector %q was accepted", value)
		}
	}
	if !safeCLISelector("us-east-1", true) || !safeCLISelector("", false) || safeCLISelector("", true) {
		t.Fatal("safe selector validation returned unexpected result")
	}
	output := &boundedCommandOutput{limit: 4}
	if count, err := output.Write([]byte("abcdef")); err != nil || count != 6 {
		t.Fatalf("bounded output write = %d, %v", count, err)
	}
	if !output.exceeded || string(output.Bytes()) != "abcd" {
		t.Fatalf("bounded output = %q exceeded=%t", output.Bytes(), output.exceeded)
	}
}
