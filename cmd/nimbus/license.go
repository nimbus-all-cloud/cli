package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/licensing"
)

// runLicense implements `nimbus license verify|issue|keygen`.
func runLicense(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, licenseUsage)
		return 2
	}
	switch args[0] {
	case "verify":
		return licenseVerify(args[1:])
	case "issue":
		return licenseIssue(args[1:])
	case "keygen":
		return licenseKeygen(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "nimbus license: unknown subcommand %q\n\n%s", args[0], licenseUsage)
		return 2
	}
}

const licenseUsage = `Usage:
  nimbus license verify PATH
      Verify a license file against the compiled-in vendor public key.
  nimbus license issue --key KEY --tier TIER --subject NAME [--days N] [--offline-grace-days N]
      [--max-workspaces N] [--feature NAME ...] [--id ID] [--out PATH]
      Sign a new license. KEY is the vendor ed25519 private key as base64,
      or a path to a file containing it (64-byte key or 32-byte seed).
  nimbus license keygen
      Generate a fresh ed25519 keypair (vendor key rotation; see docs/licensing.md).
`

// licenseVerify checks a license file; exit 0 valid, 1 invalid/expired.
func licenseVerify(args []string) int {
	fs := flag.NewFlagSet("nimbus license verify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprint(os.Stderr, licenseUsage)
		return 2
	}
	path := fs.Arg(0)
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus license verify: %v\n", err)
		return 1
	}
	lic, err := licensing.Parse(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "INVALID: %v\n", err)
		return 1
	}
	status := "VALID"
	if lic.Grace {
		status = "GRACE"
	} else if lic.Expired {
		status = "EXPIRED"
	}
	fmt.Printf("%s tier=%s subject=%q id=%q expires_at=%s grace_ends_at=%s max_workspaces=%d features=%s\n",
		status, lic.Payload.Tier, lic.Payload.Subject, lic.Payload.LicenseID,
		orNever(lic.Payload.ExpiresAt), orNever(lic.GraceEndsAt), lic.Payload.MaxWorkspaces,
		formatFeatures(lic.Payload))
	if !lic.Valid && !lic.Grace {
		return 1
	}
	return 0
}

func formatFeatures(payload licensing.Payload) string {
	features := payload.Features
	if len(features) == 0 {
		features = licensing.DefaultFeatures(payload.Tier)
	}
	parts := make([]string, len(features))
	for i, feature := range features {
		parts[i] = string(feature)
	}
	return strings.Join(parts, ",")
}

type featureFlags []licensing.Feature

func (f *featureFlags) String() string { return formatFeatures(licensing.Payload{Features: *f}) }
func (f *featureFlags) Set(value string) error {
	feature := licensing.Feature(strings.TrimSpace(value))
	if !licensing.ValidFeature(feature) {
		return fmt.Errorf("unknown feature %q", value)
	}
	*f = append(*f, feature)
	return nil
}

func orNever(s string) string {
	if s == "" {
		return "never"
	}
	return s
}

// licenseIssue signs a license with the vendor private key (flag or file —
// never committed to the repo).
func licenseIssue(args []string) int {
	fs := flag.NewFlagSet("nimbus license issue", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	keyRef := fs.String("key", "", "vendor private key: base64 string or path to a key file (required)")
	tier := fs.String("tier", "", "license tier: community|team|enterprise (required)")
	subject := fs.String("subject", "", "licensee name, e.g. \"Acme Corp\" (required)")
	days := fs.Int("days", 365, "validity period in days (0 = never expires)")
	graceDays := fs.Int("offline-grace-days", 14, "signed offline grace after expiry (0-30 days)")
	maxWorkspaces := fs.Int("max-workspaces", 0, "named state-pod/workspace cap (0 = unlimited)")
	licenseID := fs.String("id", "", "vendor license identifier (default: generated)")
	var features featureFlags
	fs.Var(&features, "feature", "explicit feature entitlement; repeat to replace tier defaults")
	out := fs.String("out", "", "write the license file here (default stdout)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *keyRef == "" || *tier == "" || *subject == "" {
		fmt.Fprint(os.Stderr, licenseUsage)
		return 2
	}
	if *days < 0 || *graceDays < 0 || *graceDays > 30 {
		fmt.Fprintln(os.Stderr, "nimbus license issue: --days must be >= 0 and --offline-grace-days must be 0-30")
		return 2
	}
	priv, err := decodePrivateKey(*keyRef)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus license issue: %v\n", err)
		return 1
	}
	id := strings.TrimSpace(*licenseID)
	if id == "" {
		random := make([]byte, 16)
		if _, err := rand.Read(random); err != nil {
			fmt.Fprintf(os.Stderr, "nimbus license issue: generate id: %v\n", err)
			return 1
		}
		id = "lic_" + hex.EncodeToString(random)
	}
	issuedAt := time.Now().UTC()
	payload := licensing.Payload{
		Tier:             licensing.Tier(*tier),
		Subject:          *subject,
		MaxWorkspaces:    *maxWorkspaces,
		Version:          2,
		LicenseID:        id,
		IssuedAt:         issuedAt.Format(time.RFC3339),
		OfflineGraceDays: *graceDays,
		Features:         append([]licensing.Feature(nil), features...),
	}
	if *days > 0 {
		payload.ExpiresAt = issuedAt.Add(time.Duration(*days) * 24 * time.Hour).Format(time.RFC3339)
	}
	data, err := licensing.Issue(priv, payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus license issue: %v\n", err)
		return 1
	}
	if !ed25519.PrivateKey(priv).Public().(ed25519.PublicKey).Equal(licensing.VendorPublicKey()) {
		fmt.Fprintln(os.Stderr, "warning: --key does not match the compiled-in vendor public key;")
		fmt.Fprintln(os.Stderr, "         this license will NOT verify in stock nimbus builds.")
	}
	if *out == "" {
		os.Stdout.Write(data)
		return 0
	}
	if err := os.WriteFile(*out, data, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus license issue: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "wrote %s\n", *out)
	return 0
}

// decodePrivateKey reads a base64 ed25519 private key (64 bytes) or seed
// (32 bytes) from a file path or a literal base64 string.
func decodePrivateKey(ref string) (ed25519.PrivateKey, error) {
	raw := ref
	if info, err := os.Stat(ref); err == nil && !info.IsDir() {
		data, err := os.ReadFile(filepath.Clean(ref))
		if err != nil {
			return nil, err
		}
		raw = strings.TrimSpace(string(data))
	}
	// Allow a "base64:..." prefix in key files for clarity.
	raw = strings.TrimPrefix(raw, "base64:")
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("key is neither a readable file nor base64: %v", err)
	}
	switch len(decoded) {
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(decoded), nil
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(decoded), nil
	}
	return nil, fmt.Errorf("decoded key is %d bytes; want %d (private key) or %d (seed)",
		len(decoded), ed25519.PrivateKeySize, ed25519.SeedSize)
}

// licenseKeygen prints a fresh keypair plus rotation guidance. The vendor
// keeps the private key offline; the PUBLIC key is compiled into
// internal/licensing (vendorPublicKeyB64) at release time.
func licenseKeygen(args []string) int {
	fs := flag.NewFlagSet("nimbus license keygen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	pub, priv, err := licensing.GenerateKeyPair()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus license keygen: %v\n", err)
		return 1
	}
	fmt.Printf(`# Nimbus vendor license keypair (ed25519) — generated %s
#
# ROTATION PROCEDURE (vendor only):
#   1. Store the private key offline (secrets manager); NEVER commit it.
#   2. Replace vendorPublicKeyB64 in internal/licensing/license.go with the
#      public key below and cut a release.
#   3. Re-issue customer licenses with: nimbus license issue --key KEY ...
# Old signatures stop verifying the moment the public key is swapped, so
# overlap rotations with a release window (see docs/licensing.md).

public_key:  %s
private_key: %s   # keep secret; pass to 'nimbus license issue --key'
seed:        %s   # 32-byte equivalent of the private key
`, time.Now().UTC().Format(time.RFC3339),
		base64.StdEncoding.EncodeToString(pub),
		base64.StdEncoding.EncodeToString(priv),
		base64.StdEncoding.EncodeToString(priv.Seed()))
	return 0
}

func init() {
	registerCommand("license", `nimbus license verify|issue|keygen
      Manage tier licenses: verify a license file, issue a signed license
      (vendor private key via --key), or generate a rotation keypair.`,
		runLicense)
}
