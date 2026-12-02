package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/nimbus-all-cloud/emulator/pkg/logging"
)

const proxyUsage = `nimbus proxy --endpoint URL --token T --workspace NAME [--session ID] [--listen ADDR]
      Run a local injecting proxy that preserves cloud Authorization headers.
      Defaults: NIMBUS_ENDPOINT, NIMBUS_TOKEN, NIMBUS_WORKSPACE, listen 127.0.0.1:4566.`

func init() { registerCommand("proxy", proxyUsage, runProxy) }

func runProxy(args []string) int {
	configuredLevel, err := logging.LevelFromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus proxy: logging configuration:", err)
		return 2
	}
	fs := flag.NewFlagSet("nimbus proxy", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	endpoint := fs.String("endpoint", os.Getenv("NIMBUS_ENDPOINT"), "Nimbus endpoint URL")
	token := fs.String("token", os.Getenv("NIMBUS_TOKEN"), "Nimbus API token")
	workspace := fs.String("workspace", envOr("NIMBUS_WORKSPACE", "default"), "Nimbus workspace")
	session := fs.String("session", os.Getenv("NIMBUS_SESSION_ID"), "Nimbus test session correlation ID")
	listen := fs.String("listen", "127.0.0.1:4566", "local listen address")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *endpoint == "" || *token == "" || *workspace == "" {
		fmt.Fprintln(os.Stderr, "nimbus proxy: --endpoint, --token, and --workspace are required")
		return 2
	}
	target, err := url.Parse(strings.TrimRight(*endpoint, "/"))
	if err != nil || target.Scheme == "" || target.Host == "" {
		fmt.Fprintln(os.Stderr, "nimbus proxy: invalid endpoint")
		return 2
	}
	headers := map[string]string{
		"X-Nimbus-Token":     *token,
		"X-Nimbus-Workspace": *workspace,
	}
	if *session != "" {
		headers["X-Nimbus-Session"] = *session
	}
	proxy := newHeaderInjectingProxy(target, headers)
	server := &http.Server{
		Addr:              *listen,
		Handler:           h2c.NewHandler(proxy, &http2.Server{}),
		ReadHeaderTimeout: 30 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if logging.Allows(configuredLevel, slog.LevelInfo) {
		fmt.Fprintf(os.Stdout, "nimbus proxy: %s -> %s (workspace %s)\n", *listen, target, *workspace)
	}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "nimbus proxy:", err)
		return 1
	}
	return 0
}

// newInjectingProxy builds the SDK-facing proxy. Keeping construction
// separate from the blocking CLI server makes the critical header-preserving
// behavior directly testable.
func newInjectingProxy(target *url.URL, token, workspace string) *httputil.ReverseProxy {
	return newHeaderInjectingProxy(target, map[string]string{
		"X-Nimbus-Token": token, "X-Nimbus-Workspace": workspace,
	})
}

// newHeaderInjectingProxy is shared by the authenticated SDK proxy and the
// ephemeral test runner's session-correlation proxy.
func newHeaderInjectingProxy(target *url.URL, headers map[string]string) *httputil.ReverseProxy {
	proxy := httputil.NewSingleHostReverseProxy(target)
	originalDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		originalAuthorization := req.Header.Get("Authorization")
		originalDirector(req)
		if originalAuthorization != "" {
			req.Header.Set("Authorization", originalAuthorization)
		}
		for name, value := range headers {
			if value != "" {
				req.Header.Set(name, value)
			}
		}
	}
	if target.Scheme == "http" {
		proxy.Transport = &http2.Transport{
			AllowHTTP: true,
			DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			},
		}
	}
	return proxy
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
