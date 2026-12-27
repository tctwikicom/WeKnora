package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func mountLogin(cfg *Config) *http.ServeMux {
	gin.SetMode(gin.TestMode)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/wemini/auth/wechat-login", cfg.loginHandler())
	return mux
}

func TestLoginSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"openid": "openid-login", "errcode": 0})
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.Code2SessionURL = srv.URL
	r := mountLogin(cfg)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wemini/auth/wechat-login", strings.NewReader(`{"code":"code-123"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Token          string `json:"token"`
			ExternalUserID string `json:"external_user_id"`
			ExpiresIn      int64  `json:"expires_in"`
			ExpiresAt      int64  `json:"expires_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !resp.Success || resp.Data.Token == "" {
		t.Fatalf("unexpected response: %s", w.Body.String())
	}
	if resp.Data.ExternalUserID != "openid-login" {
		t.Fatalf("external_user_id=%q want openid-login", resp.Data.ExternalUserID)
	}
	if resp.Data.ExpiresIn <= 0 || resp.Data.ExpiresAt <= 0 {
		t.Fatalf("expires_in/expires_at missing: %+v", resp.Data)
	}

	// 返回的票据必须能被 BFF 验签并解析回同一 openid。
	openid, err := cfg.VerifyToken(resp.Data.Token)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if openid != "openid-login" {
		t.Fatalf("openid=%q want openid-login", openid)
	}
}

func TestLoginRejectsMissingCode(t *testing.T) {
	cfg := testConfig()
	r := mountLogin(cfg)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wemini/auth/wechat-login", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d want 400", w.Code)
	}
}

func TestLoginReturnsBadGatewayOnWechatFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"openid": "", "errcode": 40029, "errmsg": "invalid code"})
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.Code2SessionURL = srv.URL
	r := mountLogin(cfg)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wemini/auth/wechat-login", strings.NewReader(`{"code":"bad"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("status=%d want 502", w.Code)
	}
}

// TestLoginRouteCoexistsWithProxyAndSkipsAuth 确认登录路由与代理引擎共存于外层
// mux，且登录端点不经过 BFF token 校验（缺 code 应落到 handler 返回 400，而非被中间件拦 401）。
func TestLoginRouteCoexistsWithProxyAndSkipsAuth(t *testing.T) {
	cfg := testConfig()
	gin.SetMode(gin.TestMode)

	ginEngine := gin.New()
	api := ginEngine.Group("/api/v1", cfg.authMiddleware())
	api.Any("/*any", cfg.proxyHandler())

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/wemini/auth/wechat-login", cfg.loginHandler())
	mux.Handle("/api/v1/", ginEngine)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wemini/auth/wechat-login", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(w, req)

	if w.Code == http.StatusUnauthorized {
		t.Fatal("login route must skip the BFF token middleware")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d want 400 (code required), body=%s", w.Code, w.Body.String())
	}
}
