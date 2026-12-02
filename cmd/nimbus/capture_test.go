package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/fidelity"
)

func TestRealCloudCaptureProxyIsReadOnlyPreservesAuthAndPostsSanitizedEnvelope(t *testing.T) {
	const cloudAuthorization = "AWS4-HMAC-SHA256 Credential=test/20260829/us-east-1/s3/aws4_request, Signature=secret"
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		upstreamCalls.Add(1)
		if request.Header.Get("Authorization") != cloudAuthorization {
			t.Errorf("upstream Authorization = %q", request.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(request.Body)
		if !strings.Contains(string(body), "request-secret") {
			t.Errorf("upstream body was unexpectedly changed: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"response-secret","ok":true}`))
	}))
	t.Cleanup(upstream.Close)

	interactions := make(chan fidelity.Interaction, 1)
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/fidelity/captures/cap_test/interactions" {
			t.Errorf("append path = %q", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer nim_test" || request.Header.Get("X-Nimbus-Workspace") != "payments" {
			t.Errorf("Nimbus auth headers missing: %#v", request.Header)
		}
		var interaction fidelity.Interaction
		if err := json.NewDecoder(request.Body).Decode(&interaction); err != nil {
			t.Errorf("decode interaction: %v", err)
		}
		interactions <- interaction
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(apiServer.Close)
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	api := captureAPIClient{endpoint: apiServer.URL, token: "nim_test", workspace: "payments", client: apiServer.Client()}
	handler := newRealCloudCaptureProxy(target, "aws", "s3", "cap_test", api, false, io.Discard)

	request := httptest.NewRequest(http.MethodGet, "http://capture.local/bucket?X-Amz-Credential=private&safe=yes",
		strings.NewReader(`{"password":"request-secret","value":"safe"}`))
	request.Header.Set("Authorization", cloudAuthorization)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "response-secret") {
		t.Fatalf("proxied response = HTTP %d %s", response.Code, response.Body.String())
	}
	select {
	case interaction := <-interactions:
		encoded, _ := json.Marshal(interaction)
		if strings.Contains(string(encoded), "request-secret") || strings.Contains(string(encoded), "response-secret") ||
			strings.Contains(string(encoded), cloudAuthorization) {
			t.Fatalf("capture envelope leaked a credential: %s", encoded)
		}
		if !strings.Contains(interaction.Query, "%5BREDACTED%5D") || interaction.Request.SHA256 == "" || interaction.Response.SHA256 == "" {
			t.Fatalf("capture metadata incomplete: %+v", interaction)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("capture envelope was not appended")
	}

	blocked := httptest.NewRecorder()
	handler.ServeHTTP(blocked, httptest.NewRequest(http.MethodDelete, "http://capture.local/bucket", nil))
	if blocked.Code != http.StatusMethodNotAllowed || upstreamCalls.Load() != 1 {
		t.Fatalf("mutation guard = HTTP %d, upstream calls %d", blocked.Code, upstreamCalls.Load())
	}
}

func TestParseReplicateFlagsRejectsDurationAndAcceptsExplicitSeconds(t *testing.T) {
	if _, err := parseReplicateFlags([]string{"source", "create", "pull", "--interval", "5m"}); err == nil {
		t.Fatal("duration-form interval should be rejected; CLI contract uses seconds")
	}
	flags, err := parseReplicateFlags([]string{"source", "create", "pull", "--interval=300", "--prune", "--conflict", "overwrite"})
	if err != nil {
		t.Fatal(err)
	}
	if flags.interval != 300 || !flags.prune || flags.conflict != "overwrite" {
		t.Fatalf("parsed replication flags = %+v", flags)
	}
}

func TestValidateCaptureUpstreamRequiresSafeTransportAndCredentialFreeURL(t *testing.T) {
	accepted := []string{
		"https://s3.us-east-1.amazonaws.com",
		"http://localhost:9000/base",
		"http://127.0.0.1:9000",
		"http://[::1]:9000",
	}
	for _, raw := range accepted {
		if _, err := validateCaptureUpstream(raw); err != nil {
			t.Errorf("validateCaptureUpstream(%q) = %v", raw, err)
		}
	}
	rejected := []string{
		"http://s3.example.test",
		"https://user:password@s3.example.test",
		"https://s3.example.test?token=secret",
		"https://s3.example.test/#fragment",
		"ftp://s3.example.test",
	}
	for _, raw := range rejected {
		if _, err := validateCaptureUpstream(raw); err == nil {
			t.Errorf("validateCaptureUpstream(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestValidateNimbusControlEndpoint(t *testing.T) {
	accepted := map[string]string{
		" http://localhost:1704/ ":          "http://localhost:1704",
		"https://nimbus.example.test/base/": "https://nimbus.example.test/base",
	}
	for raw, want := range accepted {
		got, err := validateNimbusControlEndpoint(raw)
		if err != nil || got != want {
			t.Errorf("validateNimbusControlEndpoint(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		"localhost:1704",
		"ftp://nimbus.example.test",
		"https://user:password@nimbus.example.test",
		"https://nimbus.example.test?token=secret",
		"https://nimbus.example.test/#fragment",
	} {
		if _, err := validateNimbusControlEndpoint(raw); err == nil {
			t.Errorf("validateNimbusControlEndpoint(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestCaptureAPIClientDoesNotForwardTokenAcrossRedirect(t *testing.T) {
	var sinkAuthorization string
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		sinkAuthorization = request.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer sink.Close()

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, sink.URL+"/stolen", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()

	client := captureAPIClient{endpoint: redirect.URL, token: "nim_secret", client: redirect.Client()}
	err := client.request(context.Background(), http.MethodGet, "/api/v1/fidelity/captures", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "redirects are disabled") {
		t.Fatalf("request error = %v; want redirect rejection", err)
	}
	if sinkAuthorization != "" {
		t.Fatalf("redirect sink received Authorization %q", sinkAuthorization)
	}
}
