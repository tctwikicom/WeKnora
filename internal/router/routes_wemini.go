package router

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler/wemini"
)

// RegisterWeminiRoutes wires the mini-program-only endpoints under /api/v1/wemini.
// Shared session, message and chat endpoints stay on the generic /api/v1 group.
//
// The BFF forwards a tenant X-API-Key together with the X-External-User-Token,
// so the API-key gate sees an API-key scope on every authenticated call. Each
// endpoint therefore needs an explicit policy; absent one the gate fails closed.
// The handler itself enforces that the principal is an external channel user
// (CallerFromContext), so a tenant API key reaching these routes is rejected
// there; the open policy only lets the request reach that check.
func RegisterWeminiRoutes(r *gin.RouterGroup, g *rbacGuards, h *wemini.ProfileHandler) {
	if h == nil {
		return
	}
	policy := apiKeyAny()
	g.apiKeyRoute(r, http.MethodGet, "/wemini/profile", policy, h.GetProfile)
	g.apiKeyRoute(r, http.MethodPatch, "/wemini/profile", policy, h.UpdateProfile)
	g.apiKeyRoute(r, http.MethodPost, "/wemini/profile/phone", policy, h.BindPhone)
	g.apiKeyRoute(r, http.MethodPost, "/wemini/profile/avatar", policy, h.UploadAvatar)
	// Avatar is an anonymous read-only endpoint: the <image> tag attaches no
	// BFF token, so it is served by the backend public whitelist. The policy
	// entry keeps the gate consistent for any authenticated replay.
	g.apiKeyRoute(r, http.MethodGet, "/wemini/avatar", policy, h.Avatar)
	g.apiKeyRoute(r, http.MethodGet, "/wemini/usage", policy, h.Usage)
	g.apiKeyRoute(r, http.MethodGet, "/wemini/usage/bill", policy, h.UsageBill)
	g.apiKeyRoute(r, http.MethodGet, "/wemini/usage/bill/days", policy, h.UsageBillDays)
}
