// Package main 是 WeKnora 小程序的 BFF 中间服务。
//
// 职责：
//   - 微信 code2session 换取 openid，签发后端认可的外部用户 JWT；
//   - 持有空间 API Key 与 HMAC 密钥，向 WeKnora 后端注入鉴权头；
//   - 全量透传 /api/v1/** 请求，SSE 响应逐段转发。
//
// 小程序不直接接触后端地址与服务端密钥。
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/envfile"
)

// maxLoginBody 限制登录请求体大小，避免异常大报文占用内存。
const maxLoginBody = 16 << 10

func main() {
	if err := envfile.Load(false); err != nil {
		// dotenv 仅为本地开发便利，进程环境变量为准；缺失只告警。
		_, _ = os.Stderr.WriteString("warning: load .env: " + err.Error() + "\n")
	}

	cfg, err := LoadConfig()
	if err != nil {
		_, _ = os.Stderr.WriteString("fatal: " + err.Error() + "\n")
		os.Exit(1)
	}

	if os.Getenv("GIN_MODE") == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	// 业务代理：gin 路由树承载 /api/v1/** 透传，先校验 BFF token 再转发后端。
	// 通用会话/消息/聊天接口与 wemini 专属接口均经此透传，路径原样转发。
	ginEngine := gin.New()
	ginEngine.Use(gin.Logger(), gin.Recovery())
	api := ginEngine.Group("/api/v1", cfg.authMiddleware())
	api.Any("/*any", cfg.proxyHandler())

	// 外层标准库 mux 区分登录与代理：gin 的 catch-all 与静态段 wemini 同层会
	// 冲突，因此登录端点挂在 mux 上，不走代理的 BFF token 校验；其余 /api/v1/
	// 请求交给 gin 代理引擎。
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/wemini/auth/wechat-login", cfg.loginHandler())
	// 头像下载是公开只读端点：小程序 <image> 标签不附 BFF token，走免鉴权代理。
	mux.HandleFunc("GET /api/v1/wemini/avatar", cfg.proxyHTTP())
	mux.Handle("/api/v1/", ginEngine)

	srv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: mux,
		// SSE 为长连接：不设置过短的读写超时，避免流式中途被掐断。
		ReadTimeout:  0,
		WriteTimeout: 0,
	}

	if err := srv.ListenAndServe(); err != nil {
		_, _ = os.Stderr.WriteString("fatal: serve: " + err.Error() + "\n")
		os.Exit(1)
	}
}

// loginHandler 处理小程序微信登录请求。
func (c *Config) loginHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Code string `json:"code"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxLoginBody))
		if err := dec.Decode(&body); err != nil || len(strings.TrimSpace(body.Code)) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			_ = jsonWrite(w, map[string]any{"success": false, "error": "code is required"})
			return
		}

		openid, err := c.code2Session(req.Context(), body.Code)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			_ = jsonWrite(w, map[string]any{"success": false, "error": err.Error()})
			return
		}

		token, expAt, err := c.IssueToken(openid)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = jsonWrite(w, map[string]any{"success": false, "error": "issue token failed"})
			return
		}

		_ = jsonWrite(w, map[string]any{
			"success": true,
			"data": map[string]any{
				"token":            token,
				"external_user_id": openid,
				"expires_in":       int(c.TokenTTL.Seconds()),
				"expires_at":       expAt,
			},
		})
	}
}

// jsonWrite 写入 JSON 响应（代理错误回退用）。
func jsonWrite(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	return json.NewEncoder(w).Encode(v)
}
