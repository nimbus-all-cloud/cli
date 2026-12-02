package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestInjectingProxyPreservesCloudAuthorizationAndAddsNimbusScope(t *testing.T) {
	const (
		cloudAuthorization = "AWS4-HMAC-SHA256 Credential=dummy/20260826/us-east-1/s3/aws4_request, SignedHeaders=host, Signature=abc"
		nimbusToken        = "nim_test_token"
		workspace          = "payments"
	)
	type observedRequest struct {
		authorization string
		token         string
		workspace     string
		path          string
	}
	observed := make(chan observedRequest, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed <- observedRequest{
			authorization: r.Header.Get("Authorization"),
			token:         r.Header.Get("X-Nimbus-Token"),
			workspace:     r.Header.Get("X-Nimbus-Workspace"),
			path:          r.URL.RequestURI(),
		}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(upstream.Close)
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}

	req := httptest.NewRequest(http.MethodPut, "http://sdk.local/aws/demo?versioning=1", nil)
	req.Header.Set("Authorization", cloudAuthorization)
	rec := httptest.NewRecorder()
	proxy := newInjectingProxy(target, nimbusToken, workspace)
	// The production proxy intentionally speaks h2c to an HTTP Nimbus target;
	// this tiny httptest upstream is HTTP/1.1, so use its matching transport.
	proxy.Transport = upstream.Client().Transport
	proxy.ServeHTTP(rec, req)
	res := rec.Result()
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if rec.Code != http.StatusCreated {
		t.Fatalf("proxy status = %d, want %d", rec.Code, http.StatusCreated)
	}
	got := <-observed
	if got.authorization != cloudAuthorization {
		t.Fatalf("cloud Authorization changed: %q", got.authorization)
	}
	if got.token != nimbusToken || got.workspace != workspace {
		t.Fatalf("Nimbus headers = token %q workspace %q", got.token, got.workspace)
	}
	if got.path != "/aws/demo?versioning=1" {
		t.Fatalf("upstream request URI = %q", got.path)
	}
}
