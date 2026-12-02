package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/fidelity"
	"github.com/nimbus-all-cloud/emulator/pkg/sanitize"
)

const captureUsage = `nimbus capture --upstream URL --provider PROVIDER --service SERVICE --name CASSETTE [flags]
      Run a local real-cloud capture proxy. GET/HEAD only unless --allow-mutations.
      Flags: --endpoint URL (or NIMBUS_ENDPOINT), --token T (or NIMBUS_TOKEN),
             --workspace NAME (or NIMBUS_WORKSPACE), --listen ADDR (default 127.0.0.1:4567),
             --description TEXT, --allow-mutations.`

func init() { registerCommand("capture", captureUsage, runCapture) }

type captureAPIClient struct {
	endpoint, token, workspace string
	client                     *http.Client
	responseLimit              int64
}

func (client captureAPIClient) request(ctx context.Context, method, path string, payload any, output any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, client.endpoint+path, body)
	if err != nil {
		return err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if client.token != "" {
		request.Header.Set("Authorization", "Bearer "+client.token)
	}
	request.Header.Set("X-Nimbus-Workspace", client.workspace)
	httpClient := client.client
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	// Never forward a Nimbus bearer token across redirects. Clone the client so
	// callers can safely reuse their transport without this request mutating it.
	safeClient := *httpClient
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return fmt.Errorf("redirects are disabled for authenticated Nimbus API requests")
	}
	response, err := safeClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	limit := client.responseLimit
	if limit <= 0 {
		limit = 2 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("HTTP response exceeds %d bytes", limit)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		if failure.Error == "" {
			failure.Error = strings.TrimSpace(string(raw))
		}
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, failure.Error)
	}
	if output != nil && len(raw) > 0 {
		return json.Unmarshal(raw, output)
	}
	return nil
}

func validateNimbusControlEndpoint(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Hostname() == "" || parsed.Opaque != "" {
		return "", fmt.Errorf("Nimbus endpoint must be an absolute HTTP(S) URL")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("Nimbus endpoint must use HTTP or HTTPS")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("Nimbus endpoint must not contain user information")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", fmt.Errorf("Nimbus endpoint must not contain a query string or fragment")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

type captureStream struct {
	digest hash.Hash
	prefix bytes.Buffer
	total  int64
}

func newCaptureStream() *captureStream { return &captureStream{digest: sha256.New()} }

func (stream *captureStream) Write(value []byte) (int, error) {
	_, _ = stream.digest.Write(value)
	stream.total += int64(len(value))
	remaining := sanitize.MaxPayloadBytes + 1 - stream.prefix.Len()
	if remaining > 0 {
		if len(value) > remaining {
			_, _ = stream.prefix.Write(value[:remaining])
		} else {
			_, _ = stream.prefix.Write(value)
		}
	}
	return len(value), nil
}

func (stream *captureStream) payload(contentType string) sanitize.Payload {
	return sanitize.PayloadPrefix(stream.prefix.Bytes(), stream.total, hex.EncodeToString(stream.digest.Sum(nil)), contentType)
}

type teeReadCloser struct {
	reader io.Reader
	closer io.Closer
}

func (reader *teeReadCloser) Read(value []byte) (int, error) { return reader.reader.Read(value) }
func (reader *teeReadCloser) Close() error                   { return reader.closer.Close() }

type observedResponseBody struct {
	io.ReadCloser
	onComplete func()
	once       sync.Once
}

func (body *observedResponseBody) Read(value []byte) (int, error) {
	count, err := body.ReadCloser.Read(value)
	if err == io.EOF {
		body.once.Do(body.onComplete)
	}
	return count, err
}

// Close intentionally does not persist a partial response: client disconnects
// cannot produce a trustworthy complete-body digest.
func (body *observedResponseBody) Close() error { return body.ReadCloser.Close() }

type captureRequestState struct {
	method, path, query, requestContentType string
	requestHeaders                          http.Header
	requestBody                             *captureStream
	started                                 time.Time
}

type captureStateKey struct{}

func newRealCloudCaptureProxy(target *url.URL, provider, service, captureID string, api captureAPIClient, allowMutations bool, logger io.Writer) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	originalDirector := proxy.Director
	proxy.Director = func(request *http.Request) {
		originalAuthorization := request.Header.Get("Authorization")
		originalDirector(request)
		if originalAuthorization != "" {
			request.Header.Set("Authorization", originalAuthorization)
		}
	}
	proxy.ModifyResponse = func(response *http.Response) error {
		state, _ := response.Request.Context().Value(captureStateKey{}).(*captureRequestState)
		if state == nil {
			return nil
		}
		responseBody := newCaptureStream()
		original := response.Body
		response.Body = &observedResponseBody{
			ReadCloser: &teeReadCloser{reader: io.TeeReader(original, responseBody), closer: original},
			onComplete: func() {
				interaction := fidelity.Interaction{
					Source: "external", Provider: provider, Service: service, Method: state.method,
					Path: state.path, Query: sanitize.Query(state.query), RequestHeaders: sanitize.Headers(state.requestHeaders),
					Request: state.requestBody.payload(state.requestContentType), ResponseStatus: response.StatusCode,
					ResponseHeaders: sanitize.Headers(response.Header), Response: responseBody.payload(response.Header.Get("Content-Type")),
					DurationMS: time.Since(state.started).Milliseconds(), CapturedAt: time.Now().UTC().Format(time.RFC3339Nano),
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := api.request(ctx, http.MethodPost, "/api/v1/fidelity/captures/"+captureID+"/interactions", interaction, nil); err != nil {
					fmt.Fprintln(logger, "nimbus capture: append interaction:", err)
				}
			},
		}
		return nil
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if !allowMutations && request.Method != http.MethodGet && request.Method != http.MethodHead {
			response.Header().Set("Content-Type", "application/json")
			response.WriteHeader(http.StatusMethodNotAllowed)
			_, _ = response.Write([]byte(`{"error":"real-cloud capture is read-only; restart with --allow-mutations to forward this method"}`))
			return
		}
		stream := newCaptureStream()
		if request.Body != nil {
			request.Body = &teeReadCloser{reader: io.TeeReader(request.Body, stream), closer: request.Body}
		}
		state := &captureRequestState{
			method: request.Method, path: request.URL.Path, query: request.URL.RawQuery,
			requestContentType: request.Header.Get("Content-Type"), requestHeaders: request.Header.Clone(),
			requestBody: stream, started: time.Now(),
		}
		proxy.ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), captureStateKey{}, state)))
	})
}

func validateCaptureUpstream(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Hostname() == "" {
		return nil, fmt.Errorf("upstream must be an absolute HTTP(S) URL")
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("upstream must not contain user information")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, fmt.Errorf("upstream must not contain a query string or fragment")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	loopback := host == "localhost"
	if address := net.ParseIP(host); address != nil {
		loopback = address.IsLoopback()
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && loopback) {
		return nil, fmt.Errorf("upstream must use HTTPS except for loopback targets")
	}
	return parsed, nil
}

func runCapture(args []string) int {
	flags := flag.NewFlagSet("nimbus capture", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	upstreamValue := flags.String("upstream", "", "real-cloud upstream URL")
	provider := flags.String("provider", "", "cloud provider")
	service := flags.String("service", "", "provider service")
	name := flags.String("name", "", "cassette name")
	description := flags.String("description", "", "cassette description")
	endpoint := flags.String("endpoint", os.Getenv("NIMBUS_ENDPOINT"), "Nimbus endpoint")
	token := flags.String("token", os.Getenv("NIMBUS_TOKEN"), "Nimbus API token")
	workspace := flags.String("workspace", envOr("NIMBUS_WORKSPACE", "default"), "Nimbus workspace")
	listen := flags.String("listen", "127.0.0.1:4567", "local listen address")
	allowMutations := flags.Bool("allow-mutations", false, "allow non-GET/HEAD upstream calls")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	upstream, err := validateCaptureUpstream(*upstreamValue)
	if strings.TrimSpace(*endpoint) == "" || *provider == "" || *service == "" || *name == "" {
		fmt.Fprintln(os.Stderr, "nimbus capture: --endpoint, --upstream, --provider, --service, and --name are required")
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus capture:", err)
		return 2
	}
	controlEndpoint, err := validateNimbusControlEndpoint(*endpoint)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus capture:", err)
		return 2
	}
	api := captureAPIClient{endpoint: controlEndpoint, token: *token, workspace: *workspace, client: &http.Client{Timeout: 15 * time.Second}}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	var capture fidelity.Capture
	err = api.request(ctx, http.MethodPost, "/api/v1/fidelity/captures", fidelity.CaptureInput{
		Name: *name, Description: *description, Source: "external", Provider: *provider, Service: *service,
	}, &capture)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "nimbus capture: create capture:", err)
		return 1
	}
	stopped := false
	stopCapture := func() {
		if stopped {
			return
		}
		stopped = true
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := api.request(ctx, http.MethodPost, "/api/v1/fidelity/captures/"+capture.ID+"/stop", nil, nil); err != nil {
			fmt.Fprintln(os.Stderr, "nimbus capture: stop capture:", err)
		}
	}
	defer stopCapture()

	server := &http.Server{
		Addr: *listen, Handler: newRealCloudCaptureProxy(upstream, *provider, *service, capture.ID, api, *allowMutations, os.Stderr),
		ReadHeaderTimeout: 30 * time.Second,
	}
	signalContext, stopSignal := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignal()
	go func() {
		<-signalContext.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	fmt.Fprintf(os.Stdout, "nimbus capture: %s -> %s (capture %s, workspace %s, mutations=%t)\n", *listen, upstream, capture.ID, *workspace, *allowMutations)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "nimbus capture:", err)
		return 1
	}
	stopCapture()
	return 0
}
