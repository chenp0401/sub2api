package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestIsPoolExhaustedUpstreamResponse(t *testing.T) {
	poolExhausted := []byte(`{"type":"error","error":{"type":"api_error","code":"pool_exhausted","message":"no eligible available node in pool","request_id":"req-1"}}`)
	cases := []struct {
		name       string
		statusCode int
		body       []byte
		want       bool
	}{
		{"vm2api pool_exhausted 503", http.StatusServiceUnavailable, poolExhausted, true},
		{"vm2api pool_empty 503", http.StatusServiceUnavailable, []byte(`{"type":"error","error":{"type":"api_error","code":"pool_empty"}}`), true},
		{"vm2api pool_unavailable 503", http.StatusServiceUnavailable, []byte(`{"type":"error","error":{"type":"api_error","code":"pool_unavailable"}}`), true},
		{"non-503 status", http.StatusBadGateway, poolExhausted, false},
		{"503 other error code", http.StatusServiceUnavailable, []byte(`{"type":"error","error":{"type":"api_error","code":"overloaded_error","message":"busy"}}`), false},
		{"503 invalid json", http.StatusServiceUnavailable, []byte(`not-json`), false},
		{"503 empty body", http.StatusServiceUnavailable, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isPoolExhaustedUpstreamResponse(tc.statusCode, tc.body); got != tc.want {
				t.Fatalf("isPoolExhaustedUpstreamResponse(%d, %q) = %v, want %v", tc.statusCode, tc.body, got, tc.want)
			}
		})
	}
}

func TestPassthroughPoolExhaustedResponseWritesRaw503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	body := []byte(`{"type":"error","error":{"type":"api_error","code":"pool_exhausted","message":"no eligible available node in pool","request_id":"req-1"}}`)
	resp := &http.Response{
		StatusCode: http.StatusServiceUnavailable,
		Header:     http.Header{"X-Request-Id": []string{"req-1"}},
	}
	account := &Account{ID: 6, Name: "Claude-Max-04", Platform: PlatformAnthropic}

	svc := &GatewayService{}
	result, err := svc.passthroughPoolExhaustedResponse(c, resp, account, body)
	if err == nil {
		t.Fatal("expected non-nil error so the handler stops instead of failing over")
	}
	if result != nil {
		t.Fatalf("expected nil ForwardResult, got %#v", result)
	}
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
	if w.Body.String() != string(body) {
		t.Fatalf("body = %q, want raw upstream body %q", w.Body.String(), string(body))
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if !IsResponseCommitted(c) {
		t.Fatal("expected response to be marked committed so handler does not append a second error body")
	}
}
