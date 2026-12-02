package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/marketplace"
)

const marketplaceUsage = `nimbus marketplace catalog sign|verify|keygen
      Sign and verify self-contained offline/private Terraform module catalogs.

Usage:
  nimbus marketplace catalog sign --payload catalog-payload.json --key PRIVATE_KEY --out catalog.json
  nimbus marketplace catalog verify --key PUBLIC_KEY catalog.json
  nimbus marketplace catalog keygen [--public-out public.key --private-out private.key]
  nimbus marketplace digest MODULE_DIR
`

func init() { registerCommand("marketplace", marketplaceUsage, runMarketplace) }

func runMarketplace(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, marketplaceUsage)
		return 2
	}
	switch args[0] {
	case "catalog":
		if len(args) < 2 {
			fmt.Fprint(os.Stderr, marketplaceUsage)
			return 2
		}
		switch args[1] {
		case "sign":
			return marketplaceCatalogSign(args[2:])
		case "verify":
			return marketplaceCatalogVerify(args[2:])
		case "keygen":
			return marketplaceCatalogKeygen(args[2:])
		}
	case "digest":
		return marketplaceDigest(args[1:])
	}
	fmt.Fprint(os.Stderr, marketplaceUsage)
	return 2
}

func marketplaceCatalogSign(args []string) int {
	flags := flag.NewFlagSet("nimbus marketplace catalog sign", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	payloadPath := flags.String("payload", "", "unsigned catalog payload JSON")
	keyRef := flags.String("key", "", "base64 ed25519 private key or key file")
	output := flags.String("out", "", "signed catalog output path")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *payloadPath == "" || *keyRef == "" || *output == "" || flags.NArg() != 0 {
		fmt.Fprint(os.Stderr, marketplaceUsage)
		return 2
	}
	raw, err := os.ReadFile(filepath.Clean(*payloadPath))
	if err != nil || len(raw) > 16<<20 {
		if err == nil {
			err = fmt.Errorf("payload exceeds 16 MiB")
		}
		fmt.Fprintf(os.Stderr, "nimbus marketplace catalog sign: %v\n", err)
		return 1
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var payload marketplace.CatalogPayload
	if err := decoder.Decode(&payload); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus marketplace catalog sign: decode payload: %v\n", err)
		return 1
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		fmt.Fprintln(os.Stderr, "nimbus marketplace catalog sign: payload must contain exactly one JSON object")
		return 1
	}
	private, err := decodePrivateKey(*keyRef)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus marketplace catalog sign: %v\n", err)
		return 1
	}
	signed, err := marketplace.SignCatalog(private, payload, filepath.Dir(*payloadPath), time.Now().UTC())
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus marketplace catalog sign: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Clean(*output), append(signed, '\n'), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "nimbus marketplace catalog sign: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "wrote signed catalog %s\n", *output)
	return 0
}

func marketplaceCatalogVerify(args []string) int {
	flags := flag.NewFlagSet("nimbus marketplace catalog verify", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	keyRef := flags.String("key", "", "base64 ed25519 public key or key file")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *keyRef == "" || flags.NArg() != 1 {
		fmt.Fprint(os.Stderr, marketplaceUsage)
		return 2
	}
	public, err := marketplace.ParseCatalogPublicKey(*keyRef)
	if err != nil {
		fmt.Fprintf(os.Stderr, "INVALID: %v\n", err)
		return 1
	}
	document, err := marketplace.LoadSignedCatalog(flags.Arg(0), public, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(os.Stderr, "INVALID: %v\n", err)
		return 1
	}
	fmt.Printf("VALID catalog_id=%q modules=%d expires_at=%s key_id=%s\n",
		document.Payload.CatalogID, len(document.Payload.Modules), document.Payload.ExpiresAt, document.KeyID)
	return 0
}

func marketplaceCatalogKeygen(args []string) int {
	flags := flag.NewFlagSet("nimbus marketplace catalog keygen", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	publicOutput := flags.String("public-out", "", "write the public key to this file")
	privateOutput := flags.String("private-out", "", "write the private key to this 0600 file")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return 2
	}
	if (*publicOutput == "") != (*privateOutput == "") {
		fmt.Fprintln(os.Stderr, "nimbus marketplace catalog keygen: --public-out and --private-out must be supplied together")
		return 2
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus marketplace catalog keygen: %v\n", err)
		return 1
	}
	publicText := []byte("ed25519:" + base64.StdEncoding.EncodeToString(public) + "\n")
	privateText := []byte("base64:" + base64.StdEncoding.EncodeToString(private) + "\n")
	if *publicOutput != "" {
		if err := writeNewKeyFile(*publicOutput, publicText, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "nimbus marketplace catalog keygen: write public key: %v\n", err)
			return 1
		}
		if err := writeNewKeyFile(*privateOutput, privateText, 0o600); err != nil {
			_ = os.Remove(filepath.Clean(*publicOutput))
			fmt.Fprintf(os.Stderr, "nimbus marketplace catalog keygen: write private key: %v\n", err)
			return 1
		}
		fmt.Printf("public=%s\nprivate=%s\nkey_id=%s\n", *publicOutput, *privateOutput, marketplace.CatalogKeyID(public))
		fmt.Fprintln(os.Stderr, "Keep the private key outside the repository; mount only the public key with Nimbus.")
		return 0
	}
	fmt.Printf("public=ed25519:%s\nprivate=base64:%s\nkey_id=%s\n",
		base64.StdEncoding.EncodeToString(public), base64.StdEncoding.EncodeToString(private), marketplace.CatalogKeyID(public))
	fmt.Fprintln(os.Stderr, "Store the private key outside the repository; mount only the public key with Nimbus.")
	return 0
}

func writeNewKeyFile(path string, content []byte, mode os.FileMode) error {
	cleaned := filepath.Clean(path)
	file, err := os.OpenFile(cleaned, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(content)
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(cleaned)
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(cleaned)
		return closeErr
	}
	return nil
}

func marketplaceDigest(args []string) int {
	flags := flag.NewFlagSet("nimbus marketplace digest", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		fmt.Fprint(os.Stderr, marketplaceUsage)
		return 2
	}
	digest, err := marketplace.ModuleTreeDigest(flags.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "nimbus marketplace digest: %v\n", err)
		return 1
	}
	fmt.Println(digest)
	return 0
}
