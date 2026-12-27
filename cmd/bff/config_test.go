package main

import (
	"strings"
	"testing"
	"time"
)

func TestLoadConfigRejectsMissingCredentials(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		missing string
	}{
		{name: "missing api key", env: map[string]string{"WEKNORA_HMAC_SECRET": "h", "WECHAT_APP_ID": "w", "WECHAT_APP_SECRET": "s"}, missing: "WEKNORA_API_KEY"},
		{name: "missing hmac", env: map[string]string{"WEKNORA_API_KEY": "k", "WECHAT_APP_ID": "w", "WECHAT_APP_SECRET": "s"}, missing: "WEKNORA_HMAC_SECRET"},
		{name: "missing app id", env: map[string]string{"WEKNORA_API_KEY": "k", "WEKNORA_HMAC_SECRET": "h", "WECHAT_APP_SECRET": "s"}, missing: "WECHAT_APP_ID"},
		{name: "missing app secret", env: map[string]string{"WEKNORA_API_KEY": "k", "WEKNORA_HMAC_SECRET": "h", "WECHAT_APP_ID": "w"}, missing: "WECHAT_APP_SECRET"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WEKNORA_API_KEY", tc.env["WEKNORA_API_KEY"])
			t.Setenv("WEKNORA_HMAC_SECRET", tc.env["WEKNORA_HMAC_SECRET"])
			t.Setenv("WECHAT_APP_ID", tc.env["WECHAT_APP_ID"])
			t.Setenv("WECHAT_APP_SECRET", tc.env["WECHAT_APP_SECRET"])

			_, err := LoadConfig()
			if err == nil {
				t.Fatal("expected error when credential missing, got nil")
			}
			if !strings.Contains(err.Error(), tc.missing) {
				t.Fatalf("error %q should mention missing %s", err.Error(), tc.missing)
			}
		})
	}
}

func TestLoadConfigDefaultsAndTTLClamp(t *testing.T) {
	t.Setenv("WEKNORA_API_KEY", "k")
	t.Setenv("WEKNORA_HMAC_SECRET", "h")
	t.Setenv("WECHAT_APP_ID", "w")
	t.Setenv("WECHAT_APP_SECRET", "s")

	cases := []struct {
		name    string
		ttl     string
		wantTTL time.Duration
	}{
		{name: "default 24h", ttl: "", wantTTL: 24 * time.Hour},
		{name: "zero falls back", ttl: "0", wantTTL: 24 * time.Hour},
		{name: "negative falls back", ttl: "-3", wantTTL: 24 * time.Hour},
		{name: "over 24h clamped", ttl: "48", wantTTL: 24 * time.Hour},
		{name: "valid 2h", ttl: "2", wantTTL: 2 * time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BFF_TOKEN_TTL_HOURS", tc.ttl)
			cfg, err := LoadConfig()
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if cfg.TokenTTL != tc.wantTTL {
				t.Fatalf("TokenTTL=%v want %v", cfg.TokenTTL, tc.wantTTL)
			}
			if cfg.TenantID != "10000" {
				t.Fatalf("default TenantID=%q want 10000", cfg.TenantID)
			}
		})
	}
}

func TestLoadConfigReadsCustomValues(t *testing.T) {
	t.Setenv("WEKNORA_API_KEY", "sk-custom")
	t.Setenv("WEKNORA_HMAC_SECRET", "hmac-custom")
	t.Setenv("WECHAT_APP_ID", "wx-custom")
	t.Setenv("WECHAT_APP_SECRET", "secret-custom")
	t.Setenv("BFF_TENANT_ID", "20000")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.APIKey != "sk-custom" || cfg.HMACSecret != "hmac-custom" ||
		cfg.WeChatAppID != "wx-custom" || cfg.WeChatAppSecret != "secret-custom" ||
		cfg.TenantID != "20000" {
		t.Fatalf("custom values not loaded: %+v", cfg)
	}
}
