package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/distribution"
)

const bundleUsage = `Usage:
  nimbus bundle create --output FILE --version VERSION --key KEY \
      --artifact DEST=SOURCE [--artifact DEST=SOURCE ...] \
      [--platforms linux/amd64,linux/arm64] [--image REF ...] [--created-at RFC3339]
      Build a deterministic signed nimbus-airgap-v1 archive. DEST is stored
      below artifacts/; KEY is a base64 ed25519 key or a path containing it.
  nimbus bundle verify [--public-key KEY] FILE
      Verify signature, trust root, checksums, manifest, SPDX inventory, and
      provenance without extracting or contacting a network service.
  nimbus bundle keygen
      Generate a dedicated ed25519 distribution-signing keypair.
`

type repeatedFlag []string

func (f *repeatedFlag) String() string { return strings.Join(*f, ",") }
func (f *repeatedFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

func runBundle(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, bundleUsage)
		return 2
	}
	switch args[0] {
	case "create":
		return bundleCreate(args[1:])
	case "verify":
		return bundleVerify(args[1:])
	case "keygen":
		return bundleKeygen(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "nimbus bundle: unknown subcommand %q\n\n%s", args[0], bundleUsage)
		return 2
	}
}

func bundleCreatedAt(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) != "" {
		return time.Parse(time.RFC3339, strings.TrimSpace(raw))
	}
	if epoch := strings.TrimSpace(os.Getenv("SOURCE_DATE_EPOCH")); epoch != "" {
		seconds, err := strconv.ParseInt(epoch, 10, 64)
		if err != nil || seconds < 0 {
			return time.Time{}, fmt.Errorf("SOURCE_DATE_EPOCH must be a non-negative Unix timestamp")
		}
		return time.Unix(seconds, 0).UTC(), nil
	}
	return time.Now().UTC().Truncate(time.Second), nil
}

func bundleCreate(args []string) int {
	fs := flag.NewFlagSet("nimbus bundle create", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	output := fs.String("output", "", "output .tar.gz file (required)")
	version := fs.String("version", "", "Nimbus version (required)")
	keyRef := fs.String("key", "", "distribution private key or key file (required)")
	platforms := fs.String("platforms", "linux/amd64,linux/arm64", "comma-separated delivered platforms")
	createdAtRaw := fs.String("created-at", "", "RFC3339 build time (default SOURCE_DATE_EPOCH or now)")
	var artifacts, images repeatedFlag
	fs.Var(&artifacts, "artifact", "DEST=SOURCE artifact mapping (repeatable)")
	fs.Var(&images, "image", "immutable image reference included in provenance (repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *output == "" || *version == "" || *keyRef == "" || len(artifacts) == 0 {
		fmt.Fprint(os.Stderr, bundleUsage)
		return 2
	}
	private, err := decodePrivateKey(*keyRef)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus bundle create: %v\n", err)
		return 1
	}
	createdAt, err := bundleCreatedAt(*createdAtRaw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus bundle create: %v\n", err)
		return 2
	}
	inputs := make([]distribution.ArtifactInput, 0, len(artifacts))
	for _, mapping := range artifacts {
		parts := strings.SplitN(mapping, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			fmt.Fprintf(os.Stderr, "nimbus bundle create: invalid --artifact %q (want DEST=SOURCE)\n", mapping)
			return 2
		}
		destination := strings.TrimSpace(parts[0])
		if !strings.HasPrefix(destination, "artifacts/") {
			destination = "artifacts/" + destination
		}
		inputs = append(inputs, distribution.ArtifactInput{Path: destination, Source: strings.TrimSpace(parts[1])})
	}
	manifest, err := distribution.Create(distribution.CreateConfig{
		Output: *output, Version: *version, CreatedAt: createdAt, PrivateKey: private,
		Platforms: strings.Split(*platforms, ","), Images: images, Artifacts: inputs,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus bundle create: %v\n", err)
		return 1
	}
	fmt.Printf("CREATED %s format=%s version=%s artifacts=%d key_id=%s\n",
		*output, manifest.Format, manifest.NimbusVersion, len(manifest.Artifacts), manifest.Verification.KeyID)
	if !private.Public().(ed25519.PublicKey).Equal(distribution.VendorPublicKey()) {
		fmt.Fprintln(os.Stderr, "warning: signing key does not match the public key compiled into stock Nimbus;")
		fmt.Fprintln(os.Stderr, "         distribute the matching public key and verify with --public-key.")
	}
	return 0
}

func decodePublicKey(ref string) (ed25519.PublicKey, error) {
	raw := strings.TrimSpace(ref)
	if info, err := os.Stat(ref); err == nil && !info.IsDir() {
		data, readErr := os.ReadFile(filepath.Clean(ref))
		if readErr != nil {
			return nil, readErr
		}
		raw = strings.TrimSpace(string(data))
	}
	raw = strings.TrimPrefix(raw, "ed25519:")
	raw = strings.TrimPrefix(raw, "base64:")
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must be a readable file or base64-encoded 32-byte ed25519 key")
	}
	return ed25519.PublicKey(decoded), nil
}

func bundleVerify(args []string) int {
	fs := flag.NewFlagSet("nimbus bundle verify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	publicRef := fs.String("public-key", "", "trusted base64 public key or file (default compiled vendor key)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprint(os.Stderr, bundleUsage)
		return 2
	}
	public := distribution.VendorPublicKey()
	var err error
	if *publicRef != "" {
		public, err = decodePublicKey(*publicRef)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nimbus bundle verify: %v\n", err)
			return 2
		}
	}
	manifest, err := distribution.Verify(distribution.VerifyConfig{Bundle: fs.Arg(0), PublicKey: public})
	if err != nil {
		fmt.Fprintf(os.Stderr, "INVALID: %v\n", err)
		return 1
	}
	fmt.Printf("VERIFIED format=%s version=%s created_at=%s artifacts=%d key_id=%s\n",
		manifest.Format, manifest.NimbusVersion, manifest.CreatedAt, len(manifest.Artifacts), manifest.Verification.KeyID)
	return 0
}

func bundleKeygen(args []string) int {
	fs := flag.NewFlagSet("nimbus bundle keygen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return 2
	}
	public, private, err := distribution.GenerateKeyPair()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus bundle keygen: %v\n", err)
		return 1
	}
	fmt.Printf(`# Nimbus distribution keypair (ed25519) — generated %s
# Keep private_key offline. Compile or distribute public_key as the verifier
# trust root. Do not reuse the customer-license signing key.

key_id:      %s
public_key:  %s
private_key: %s   # secret
seed:        %s   # secret 32-byte equivalent
`, time.Now().UTC().Format(time.RFC3339), distribution.KeyID(public),
		base64.StdEncoding.EncodeToString(public), base64.StdEncoding.EncodeToString(private),
		base64.StdEncoding.EncodeToString(private.Seed()))
	return 0
}

func init() {
	registerCommand("bundle", `nimbus bundle create|verify|keygen
      Build and authenticate deterministic signed air-gap delivery bundles.`, runBundle)
}
