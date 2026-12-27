package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// wechatSession 是微信 jscode2session 的响应结构。
type wechatSession struct {
	OpenID     string `json:"openid"`
	SessionKey string `json:"session_key"`
	UnionID    string `json:"unionid"`
	ErrCode    int    `json:"errcode"`
	ErrMsg     string `json:"errmsg"`
}

// code2Session 用小程序 wx.login() 拿到的临时 code 换取 openid。
// AppSecret 只在 BFF 服务端使用，绝不下发小程序。
func (c *Config) code2Session(ctx context.Context, code string) (string, error) {
	q := url.Values{}
	q.Set("appid", c.WeChatAppID)
	q.Set("secret", c.WeChatAppSecret)
	q.Set("js_code", code)
	q.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Code2SessionURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var session wechatSession
	if err := json.NewDecoder(resp.Body).Decode(&session); err != nil {
		return "", fmt.Errorf("解析微信响应失败: %w", err)
	}
	if session.ErrCode != 0 {
		return "", fmt.Errorf("微信登录失败 errcode=%d: %s", session.ErrCode, session.ErrMsg)
	}
	if session.OpenID == "" {
		return "", fmt.Errorf("微信未返回 openid")
	}
	return session.OpenID, nil
}

// IssueToken 用 HMAC 密钥签发外部用户 JWT，claims 与后端验签约定一致：
// sub=openid, tenant_id, aud=weknora, iat, exp（有效期不超过 24 小时）。
func (c *Config) IssueToken(openid string) (string, int64, error) {
	now := time.Now()
	expiresAt := now.Add(c.TokenTTL)
	claims := jwt.MapClaims{
		"sub":       openid,
		"tenant_id": c.TenantID,
		"aud":       "weknora",
		"iat":       now.Unix(),
		"exp":       expiresAt.Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(c.HMACSecret))
	if err != nil {
		return "", 0, err
	}
	return signed, expiresAt.Unix(), nil
}

// VerifyToken 校验小程序带回的 BFF token：签名有效、aud/tenant 匹配、未过期，
// 并返回其中的 openid。验签通过前不信任 token 里的任何身份信息。
func (c *Config) VerifyToken(tokenStr string) (string, error) {
	parser := jwt.NewParser(
		jwt.WithAudience("weknora"),
		jwt.WithExpirationRequired(),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)
	token, err := parser.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		return []byte(c.HMACSecret), nil
	})
	if err != nil {
		return "", err
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return "", fmt.Errorf("invalid token")
	}

	tenantID, _ := claims["tenant_id"].(string)
	if tenantID != c.TenantID {
		return "", fmt.Errorf("workspace mismatch")
	}
	openid, _ := claims["sub"].(string)
	if openid == "" {
		return "", fmt.Errorf("missing subject")
	}

	// 复核有效期上限，与后端 24 小时上限保持一致。
	if exp, ok := claims["exp"].(float64); ok {
		if time.Until(time.Unix(int64(exp), 0)) > 24*time.Hour {
			return "", fmt.Errorf("token lifetime exceeds 24h")
		}
	}
	return openid, nil
}
