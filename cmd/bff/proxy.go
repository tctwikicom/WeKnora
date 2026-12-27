package main

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// bffTokenHeader 是 BFF 与小程序之间约定的票据头；
// 转发后端时转换为后端识别的 X-External-User-Token。
const bffTokenHeader = "X-BFF-Token"

// ctxKey 用于在 Request.Context 中传递本次请求的外部用户票据。
type ctxKey string

const externalTokenCtxKey ctxKey = "externalToken"

// authMiddleware 校验小程序带回的 BFF token，通过后把票据挂到请求上下文，
// 供反向代理注入后端鉴权头。
func (c *Config) authMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		token := strings.TrimSpace(ctx.GetHeader(bffTokenHeader))
		if token == "" {
			ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing BFF token"})
			return
		}
		if _, err := c.VerifyToken(token); err != nil {
			ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		// gin.Set 只存在 gin.Keys，不会写回 Request.Context；这里显式挂到 context，
		// 以便 ReverseProxy.Director 读取。
		ctx.Request = ctx.Request.WithContext(
			context.WithValue(ctx.Request.Context(), externalTokenCtxKey, token),
		)
		ctx.Next()
	}
}

// buildProxy 构造透传到 WeKnora 后端的反向代理，注入空间 API Key 与外部
// 用户 Token；SSE 响应逐段 flush，不缓冲整段。
func (c *Config) buildProxy() *httputil.ReverseProxy {
	target, err := url.Parse(c.BackendURL)
	if err != nil {
		panic("invalid WEKNORA_BACKEND_URL: " + err.Error())
	}

	return &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.URL.Path = strings.TrimSuffix(target.Path, "/") + req.URL.Path
			req.Header.Set("Host", target.Host)

			// 注入服务端凭证，剥离小程序侧票据头，避免旧身份透传。
			req.Header.Set("X-API-Key", c.APIKey)
			if token, _ := req.Context().Value(externalTokenCtxKey).(string); token != "" {
				req.Header.Set("X-External-User-Token", token)
			}
			req.Header.Del(bffTokenHeader)
			req.Header.Del("Authorization")
		},
		// -1：每次写入后立即 flush，保证 SSE 打字机效果。
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			w.WriteHeader(http.StatusBadGateway)
			_ = jsonWrite(w, gin.H{"error": "backend unreachable", "detail": err.Error()})
		},
	}
}

// proxyHandler 把 /api/v1/** 请求透传到后端（经 BFF token 校验）。
func (c *Config) proxyHandler() gin.HandlerFunc {
	proxy := c.buildProxy()
	return func(ctx *gin.Context) {
		proxy.ServeHTTP(ctx.Writer, ctx.Request)
	}
}

// proxyHTTP 是免鉴权的标准库代理，供 <image> 标签直接加载的公开只读端点
// （如头像下载）使用；该类端点不带 BFF token，由后端白名单放行。
func (c *Config) proxyHTTP() http.HandlerFunc {
	proxy := c.buildProxy()
	return func(w http.ResponseWriter, req *http.Request) {
		proxy.ServeHTTP(w, req)
	}
}
