package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type cnRecorder struct {
	*httptest.ResponseRecorder
	ch chan bool
}

func newCNRecorder() *cnRecorder {
	return &cnRecorder{ResponseRecorder: httptest.NewRecorder(), ch: make(chan bool)}
}

func (r *cnRecorder) CloseNotify() <-chan bool { return r.ch }

func runAuthMiddleware(cfg *Config, token string) (reached bool, status int) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(cfg.authMiddleware())
	reached = false
	r.Any("/api/v1/*any", func(c *gin.Context) {
		reached = true
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	if token != "" {
		req.Header.Set(bffTokenHeader, token)
	}
	r.ServeHTTP(w, req)
	return reached, w.Code
}

func TestAuthMiddlewareRejectsMissingOrInvalid(t *testing.T) {
	cfg := testConfig()
	valid, _, err := cfg.IssueToken("openid-mw")
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	cases := []struct {
		name  string
		token string
	}{
		{name: "missing token", token: ""},
		{name: "garbage", token: "garbage"},
		{name: "valid token passes", token: valid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reached, status := runAuthMiddleware(cfg, tc.token)
			if tc.name == "valid token passes" {
				if !reached || status != http.StatusOK {
					t.Fatalf("valid token should reach handler: reached=%v status=%d", reached, status)
				}
				return
			}
			if reached || status != http.StatusUnauthorized {
				t.Fatalf("should be rejected: reached=%v status=%d", reached, status)
			}
		})
	}
}

func TestProxyInjectsHeadersStripsAndForwardsPath(t *testing.T) {
	var gotHeader http.Header
	var gotPath string
	backendCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backendCalled = true
		gotHeader = r.Header.Clone()
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.BackendURL = srv.URL
	valid, _, err := cfg.IssueToken("openid-proxy")
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1", cfg.authMiddleware())
	api.Any("/*any", cfg.proxyHandler())

	w := newCNRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", nil)
	req.Header.Set(bffTokenHeader, valid)
	req.Header.Set("Authorization", "Bearer legacy")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("proxy status=%d", w.Code)
	}
	if !backendCalled {
		t.Fatal("backend should have been called")
	}
	if gotHeader.Get("X-API-Key") != cfg.APIKey {
		t.Fatalf("X-API-Key=%q want %q", gotHeader.Get("X-API-Key"), cfg.APIKey)
	}
	if gotHeader.Get("X-External-User-Token") != valid {
		t.Fatalf("X-External-User-Token=%q want valid token", gotHeader.Get("X-External-User-Token"))
	}
	if gotHeader.Get(bffTokenHeader) != "" {
		t.Fatal("X-BFF-Token must be stripped before forwarding")
	}
	if gotHeader.Get("Authorization") != "" {
		t.Fatal("Authorization must be stripped before forwarding")
	}
	if gotPath != "/api/v1/sessions" {
		t.Fatalf("path=%q want /api/v1/sessions", gotPath)
	}
}

func TestProxyRejectsWithoutTokenBeforeBackend(t *testing.T) {
	backendCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backendCalled = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.BackendURL = srv.URL

	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1", cfg.authMiddleware())
	api.Any("/*any", cfg.proxyHandler())

	w := newCNRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d want 401", w.Code)
	}
	if backendCalled {
		t.Fatal("backend must not be called when token missing")
	}
}

func TestProxyReturnsBadGatewayWhenBackendUnreachable(t *testing.T) {
	cfg := testConfig()
	// 关闭端口，拨号失败触发代理 ErrorHandler。
	cfg.BackendURL = "http://127.0.0.1:1"
	valid, _, err := cfg.IssueToken("openid-down")
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1", cfg.authMiddleware())
	api.Any("/*any", cfg.proxyHandler())

	w := newCNRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.Header.Set(bffTokenHeader, valid)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("status=%d want 502", w.Code)
	}
	if !strings.Contains(w.Body.String(), "backend unreachable") {
		t.Fatalf("body=%s should describe backend unreachable", w.Body.String())
	}
}
