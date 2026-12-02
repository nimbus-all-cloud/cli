package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/idpkit"
)

const identityUsage = `nimbus identity kit okta|entra|keycloak --issuer URL --client-id ID
      --base-url NIMBUS_URL [--output FILE] [--check-discovery]
      Generate a named OIDC adoption kit without accepting or persisting the
      client secret. Optional discovery validation uses verified HTTPS.`

func init() { registerCommand("identity", identityUsage, runIdentity) }

func runIdentity(args []string) int {
	if len(args) < 2 || args[0] != "kit" {
		fmt.Fprintln(os.Stderr, "Usage:\n  "+identityUsage)
		return 2
	}
	provider := args[1]
	flags := flag.NewFlagSet("nimbus identity kit", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	issuer := flags.String("issuer", "", "exact OIDC issuer")
	clientID := flags.String("client-id", "", "OIDC client ID")
	baseURL := flags.String("base-url", "", "external Nimbus base URL")
	output := flags.String("output", "-", "environment template path or - for stdout")
	check := flags.Bool("check-discovery", false, "verify current discovery issuer and endpoints")
	if err := flags.Parse(args[2:]); err != nil || flags.NArg() != 0 {
		return 2
	}
	kit, err := idpkit.Build(idpkit.Options{Provider: provider, Issuer: *issuer, ClientID: *clientID, BaseURL: *baseURL})
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus identity kit:", err)
		return 1
	}
	if *check {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		discovery, err := idpkit.CheckDiscovery(ctx, kit, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "nimbus identity kit: discovery:", err)
			return 1
		}
		raw, _ := json.Marshal(discovery)
		fmt.Fprintln(os.Stderr, "nimbus identity kit: discovery verified", string(raw))
	}
	content := []byte(kit.Env())
	if *output == "-" {
		_, err = os.Stdout.Write(content)
	} else {
		if strings.HasSuffix(*output, string(os.PathSeparator)) {
			err = fmt.Errorf("output must be a file")
		} else {
			err = os.WriteFile(*output, content, 0o600)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus identity kit: write:", err)
		return 1
	}
	return 0
}
