package wemini

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
)

// 微信小程序服务端接口地址。手机号换取必须在服务端完成，前端只回传
// getPhoneNumber 事件里的动态令牌 code（5 分钟内、一次性）。
const (
	wechatTokenURL = "https://api.weixin.qq.com/cgi-bin/token"
	wechatPhoneURL = "https://api.weixin.qq.com/wxa/business/getuserphonenumber"

	// tokenRefreshLead 提前于 access_token 过期时间刷新，避免临界时刻拿到失效令牌。
	tokenRefreshLead = 10 * time.Second
)

// PhoneExchange 用微信 getPhoneNumber 动态令牌换取已验证的手机号。
type PhoneExchange interface {
	ExchangePhone(ctx context.Context, code, openid string) (string, error)
}

// wechatPhoneClient 调用微信开放接口换取手机号，进程内缓存 access_token。
type wechatPhoneClient struct {
	appID     string
	appSecret string
	http      *http.Client

	mu       sync.Mutex
	token    string
	tokenExp time.Time
}

// NewWechatPhoneClient 构造微信手机号换取客户端；凭证来自环境变量
// WECHAT_APP_ID / WECHAT_APP_SECRET。
func NewWechatPhoneClient() PhoneExchange {
	return &wechatPhoneClient{
		appID:     strings.TrimSpace(os.Getenv("WECHAT_APP_ID")),
		appSecret: strings.TrimSpace(os.Getenv("WECHAT_APP_SECRET")),
		http:      &http.Client{Timeout: 5 * time.Second},
	}
}

type wechatTokenResp struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
	ErrCode     int    `json:"errcode"`
	ErrMsg      string `json:"errmsg"`
}

type wechatPhoneInfo struct {
	PurePhoneNumber string `json:"purePhoneNumber"`
	PhoneNumber     string `json:"phoneNumber"`
}

type wechatPhoneResp struct {
	ErrCode   int             `json:"errcode"`
	ErrMsg    string          `json:"errmsg"`
	PhoneInfo wechatPhoneInfo `json:"phone_info"`
}

// accessToken 返回进程缓存的微信 access_token，失效或缺失时重新换取。
func (c *wechatPhoneClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && time.Now().Before(c.tokenExp) {
		return c.token, nil
	}
	if c.appID == "" || c.appSecret == "" {
		return "", apperrors.NewServiceUnavailableError("wechat credentials are not configured")
	}

	q := url.Values{}
	q.Set("grant_type", "client_credential")
	q.Set("appid", c.appID)
	q.Set("secret", c.appSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wechatTokenURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", fmt.Errorf("build wechat token request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("request wechat token: %w", err)
	}
	defer resp.Body.Close()

	var tokenResp wechatTokenResp
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return "", fmt.Errorf("decode wechat token response: %w", err)
	}
	if tokenResp.ErrCode != 0 || tokenResp.AccessToken == "" {
		return "", apperrors.NewInternalServerError(
			fmt.Sprintf("wechat token exchange failed errcode=%d: %s", tokenResp.ErrCode, tokenResp.ErrMsg),
		)
	}

	expires := time.Duration(tokenResp.ExpiresIn) * time.Second
	if expires <= 0 {
		expires = 7200 * time.Second
	}
	c.token = tokenResp.AccessToken
	c.tokenExp = time.Now().Add(expires - tokenRefreshLead)
	return c.token, nil
}

// ExchangePhone 消费 code 换取手机号；openid 随请求带上，供微信校验令牌与用户绑定关系。
func (c *wechatPhoneClient) ExchangePhone(ctx context.Context, code, openid string) (string, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", apperrors.NewBadRequestError("phone code is required")
	}

	token, err := c.accessToken(ctx)
	if err != nil {
		return "", err
	}

	payload, err := json.Marshal(map[string]any{"code": code, "openid": openid})
	if err != nil {
		return "", fmt.Errorf("marshal phone request: %w", err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		wechatPhoneURL+"?access_token="+url.QueryEscape(token),
		bytes.NewReader(payload),
	)
	if err != nil {
		return "", fmt.Errorf("build wechat phone request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("request wechat phone: %w", err)
	}
	defer resp.Body.Close()

	var phoneResp wechatPhoneResp
	if err := json.NewDecoder(resp.Body).Decode(&phoneResp); err != nil {
		return "", fmt.Errorf("decode wechat phone response: %w", err)
	}
	if phoneResp.ErrCode != 0 {
		return "", apperrors.NewBadRequestError(
			fmt.Sprintf("wechat phone exchange failed errcode=%d: %s", phoneResp.ErrCode, phoneResp.ErrMsg),
		)
	}

	phone := strings.TrimSpace(phoneResp.PhoneInfo.PurePhoneNumber)
	if phone == "" {
		phone = strings.TrimSpace(phoneResp.PhoneInfo.PhoneNumber)
	}
	if phone == "" {
		return "", apperrors.NewInternalServerError("wechat returned no phone number")
	}
	return phone, nil
}
