package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config 保存 BFF 运行所需配置，全部来自环境变量。
// BFF 是独立部署单元：持有空间 API Key 与 HMAC 密钥，
// 不向小程序下发任何服务端密钥。
type Config struct {
	ListenAddr      string
	BackendURL      string
	APIKey          string
	HMACSecret      string
	WeChatAppID     string
	WeChatAppSecret string
	TenantID        string
	TokenTTL        time.Duration
	Code2SessionURL string
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// LoadConfig 读取环境变量并做必填校验。缺失关键凭证时直接报错，
// 避免带空密钥启动后在运行时才暴露鉴权问题。
func LoadConfig() (*Config, error) {
	ttlHours, _ := strconv.Atoi(getEnv("BFF_TOKEN_TTL_HOURS", "24"))
	if ttlHours <= 0 || ttlHours > 24 {
		ttlHours = 24
	}

	cfg := &Config{
		ListenAddr:      getEnv("BFF_LISTEN_ADDR", ":8090"),
		BackendURL:      getEnv("WEKNORA_BACKEND_URL", "http://app:8080"),
		APIKey:          os.Getenv("WEKNORA_API_KEY"),
		HMACSecret:      os.Getenv("WEKNORA_HMAC_SECRET"),
		WeChatAppID:     os.Getenv("WECHAT_APP_ID"),
		WeChatAppSecret: os.Getenv("WECHAT_APP_SECRET"),
		TenantID:        getEnv("BFF_TENANT_ID", "10000"),
		TokenTTL:        time.Duration(ttlHours) * time.Hour,
		Code2SessionURL: getEnv("WECHAT_CODE2SESSION_URL", "https://api.weixin.qq.com/sns/jscode2session"),
	}

	var missing []string
	for name, v := range map[string]string{
		"WEKNORA_API_KEY":     cfg.APIKey,
		"WEKNORA_HMAC_SECRET": cfg.HMACSecret,
		"WECHAT_APP_ID":       cfg.WeChatAppID,
		"WECHAT_APP_SECRET":   cfg.WeChatAppSecret,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("缺少必要环境变量: %v", missing)
	}
	return cfg, nil
}
