package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func testConfig() *Config {
	return &Config{
		ListenAddr:      ":8090",
		BackendURL:      "http://app:8080",
		APIKey:          "sk-test",
		HMACSecret:      "hmac-test-secret",
		WeChatAppID:     "wx-test",
		WeChatAppSecret: "secret-test",
		TenantID:        "10000",
		TokenTTL:        24 * time.Hour,
		Code2SessionURL: "https://api.weixin.qq.com/sns/jscode2session",
	}
}

func TestIssueAndVerifyTokenRoundTrip(t *testing.T) {
	cfg := testConfig()
	token, _, err := cfg.IssueToken("openid-abc")
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	openid, err := cfg.VerifyToken(token)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if openid != "openid-abc" {
		t.Fatalf("openid=%q want openid-abc", openid)
	}

	// 签出的 token 必须带后端约定的 aud 与 tenant_id。
	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("ParseUnverified: %v", err)
	}
	claims := parsed.Claims.(jwt.MapClaims)
	if claims["aud"] != "weknora" {
		t.Fatalf("aud=%v want weknora", claims["aud"])
	}
	if claims["tenant_id"] != "10000" {
		t.Fatalf("tenant_id=%v want 10000", claims["tenant_id"])
	}
}

func TestVerifyTokenRejectsInvalid(t *testing.T) {
	cfg := testConfig()

	// 用另一把密钥签出的 token，验签必须失败。
	other := testConfig()
	other.HMACSecret = "another-secret"
	otherToken, _, err := other.IssueToken("openid-x")
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	// 过期 token。
	now := time.Now()
	expired := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":       "openid-exp",
		"tenant_id": cfg.TenantID,
		"aud":       "weknora",
		"iat":       now.Add(-2 * time.Hour).Unix(),
		"exp":       now.Add(-time.Hour).Unix(),
	})
	expiredToken, err := expired.SignedString([]byte(cfg.HMACSecret))
	if err != nil {
		t.Fatalf("sign expired: %v", err)
	}

	// 空间不匹配的 token。
	wrongTenant := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":       "openid-wt",
		"tenant_id": "99999",
		"aud":       "weknora",
		"iat":       now.Unix(),
		"exp":       now.Add(time.Hour).Unix(),
	})
	wrongTenantToken, err := wrongTenant.SignedString([]byte(cfg.HMACSecret))
	if err != nil {
		t.Fatalf("sign wrong tenant: %v", err)
	}

	// 缺少 sub 的 token。
	noSub := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"tenant_id": cfg.TenantID,
		"aud":       "weknora",
		"iat":       now.Unix(),
		"exp":       now.Add(time.Hour).Unix(),
	})
	noSubToken, err := noSub.SignedString([]byte(cfg.HMACSecret))
	if err != nil {
		t.Fatalf("sign no-sub: %v", err)
	}

	cases := []struct {
		name  string
		token string
	}{
		{name: "empty", token: ""},
		{name: "garbage", token: "not-a-jwt"},
		{name: "wrong secret", token: otherToken},
		{name: "expired", token: expiredToken},
		{name: "tenant mismatch", token: wrongTenantToken},
		{name: "missing sub", token: noSubToken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := cfg.VerifyToken(tc.token); err == nil {
				t.Fatalf("expected rejection for %s", tc.name)
			}
		})
	}
}

func TestVerifyTokenRejectsNonHS256(t *testing.T) {
	cfg := testConfig()
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"sub":       "openid-none",
		"tenant_id": cfg.TenantID,
		"aud":       "weknora",
		"iat":       now.Unix(),
		"exp":       now.Add(time.Hour).Unix(),
	})
	noneToken, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none: %v", err)
	}
	if _, err := cfg.VerifyToken(noneToken); err == nil {
		t.Fatal("alg=none token must be rejected")
	}
}

func TestCode2SessionSuccess(t *testing.T) {
	var body struct {
		OpenID     string `json:"openid"`
		SessionKey string `json:"session_key"`
		ErrCode    int    `json:"errcode"`
		ErrMsg     string `json:"errmsg"`
	}
	body.OpenID = "openid-from-wx"
	body.SessionKey = "sk"
	body.ErrCode = 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 校验请求带上了 appid/secret/js_code。
		if r.URL.Query().Get("appid") == "" || r.URL.Query().Get("secret") == "" || r.URL.Query().Get("js_code") == "" {
			http.Error(w, "missing params", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.Code2SessionURL = srv.URL

	openid, err := cfg.code2Session(context.Background(), "code-123")
	if err != nil {
		t.Fatalf("code2Session: %v", err)
	}
	if openid != "openid-from-wx" {
		t.Fatalf("openid=%q want openid-from-wx", openid)
	}
}

func TestCode2SessionRejectsFailure(t *testing.T) {
	cases := []struct {
		name    string
		payload string
	}{
		{name: "wechat errcode", payload: `{"openid":"","session_key":"","errcode":40029,"errmsg":"invalid code"}`},
		{name: "empty openid", payload: `{"openid":"","session_key":"","errcode":0,"errmsg":""}`},
		{name: "invalid json", payload: `{not-json`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			}))
			defer srv.Close()

			cfg := testConfig()
			cfg.Code2SessionURL = srv.URL
			if _, err := cfg.code2Session(context.Background(), "code"); err == nil {
				t.Fatal("expected error for " + tc.name)
			}
		})
	}
}

func TestCode2SessionUnreachable(t *testing.T) {
	cfg := testConfig()
	// 127.0.0.1:1 端口关闭，连接应快速失败。
	cfg.Code2SessionURL = "http://127.0.0.1:1/sns/jscode2session"
	if _, err := cfg.code2Session(context.Background(), "code"); err == nil {
		t.Fatal("expected error when WeChat endpoint unreachable")
	}
}

func TestCode2SessionPassesAppCredentials(t *testing.T) {
	var gotAppID, gotSecret string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAppID = r.URL.Query().Get("appid")
		gotSecret = r.URL.Query().Get("secret")
		_ = json.NewEncoder(w).Encode(map[string]any{"openid": "openid-c", "errcode": 0})
	}))
	defer srv.Close()

	cfg := testConfig()
	cfg.Code2SessionURL = srv.URL
	if _, err := cfg.code2Session(context.Background(), "code"); err != nil {
		t.Fatalf("code2Session: %v", err)
	}
	if gotAppID != cfg.WeChatAppID || gotSecret != cfg.WeChatAppSecret {
		t.Fatalf("credentials not forwarded: appid=%q secret=%q", gotAppID, gotSecret)
	}
}
