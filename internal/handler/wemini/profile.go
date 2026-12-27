package wemini

import (
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/wemini"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
)

const maxWeminiBody = 16 << 10

// profileService is the service surface the handler depends on. It is an
// interface so tests can substitute a fake without standing up the repository.
type profileService interface {
	GetProfile(ctx context.Context, caller wemini.Caller) (*wemini.ProfileView, error)
	UpsertProfile(ctx context.Context, caller wemini.Caller, in wemini.ProfileInput) (*wemini.ProfileView, error)
	BindPhone(ctx context.Context, caller wemini.Caller, code string) (*wemini.ProfileView, error)
	UploadAvatar(ctx context.Context, caller wemini.Caller, file *multipart.FileHeader) (*wemini.ProfileView, error)
	AvatarFile(ctx context.Context, path string) (io.ReadCloser, string, error)
	Usage(ctx context.Context, caller wemini.Caller, start, end string) (*wemini.UsageView, error)
	UsageBill(ctx context.Context, caller wemini.Caller, date string) (*wemini.UsageBillView, error)
	UsageBillDays(ctx context.Context, caller wemini.Caller) (*wemini.UsageBillDaysView, error)
}

// ProfileHandler serves the mini-program profile and usage endpoints under
// /api/v1/wemini. The caller identity always comes from the authenticated
// context, never from the request body.
type ProfileHandler struct {
	svc profileService
}

// NewProfileHandler builds the handler. The service is injected as its concrete
// type and kept behind the profileService interface for test substitution.
func NewProfileHandler(svc *wemini.ProfileService) *ProfileHandler {
	return &ProfileHandler{svc: svc}
}

type profileUpdateRequest struct {
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
	UnionID  string `json:"union_id"`
}

type phoneRequest struct {
	Code string `json:"code"`
}

func decodeBody(c *gin.Context, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxWeminiBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body"))
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body"))
		return false
	}
	return true
}

func caller(c *gin.Context) (wemini.Caller, bool) {
	caller, err := wemini.CallerFromContext(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		return wemini.Caller{}, false
	}
	return caller, true
}

// GetProfile godoc
// @Summary      获取当前小程序用户资料
// @Description  返回昵称、头像与脱敏手机号；资料尚未写入时返回空视图。
// @Tags         Wemini
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "{success, data}"
// @Security     Bearer
// @Router       /wemini/profile [get]
func (h *ProfileHandler) GetProfile(c *gin.Context) {
	cl, ok := caller(c)
	if !ok {
		return
	}
	view, err := h.svc.GetProfile(c.Request.Context(), cl)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// UpdateProfile godoc
// @Summary      更新当前小程序用户资料
// @Description  部分更新昵称、头像、unionid；未传或为空的字段保持不变。
// @Tags         Wemini
// @Accept       json
// @Produce      json
// @Param        request  body      profileUpdateRequest  true  "要更新的资料字段"
// @Success      200      {object}  map[string]interface{}  "更新后的资料"
// @Security     Bearer
// @Router       /wemini/profile [patch]
func (h *ProfileHandler) UpdateProfile(c *gin.Context) {
	cl, ok := caller(c)
	if !ok {
		return
	}
	var req profileUpdateRequest
	if !decodeBody(c, &req) {
		return
	}
	view, err := h.svc.UpsertProfile(c.Request.Context(), cl, wemini.ProfileInput{
		Nickname: req.Nickname,
		Avatar:   req.Avatar,
		UnionID:  req.UnionID,
	})
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// BindPhone godoc
// @Summary      绑定当前小程序用户手机号
// @Description  手机号经 AES-GCM 加密入库，对外仅返回脱敏号码。
// @Tags         Wemini
// @Accept       json
// @Produce      json
// @Param        request  body      phoneRequest  true  "已验证的手机号"
// @Success      200      {object}  map[string]interface{}  "更新后的资料"
// @Security     Bearer
// @Router       /wemini/profile/phone [post]
func (h *ProfileHandler) BindPhone(c *gin.Context) {
	cl, ok := caller(c)
	if !ok {
		return
	}
	var req phoneRequest
	if !decodeBody(c, &req) {
		return
	}
	view, err := h.svc.BindPhone(c.Request.Context(), cl, req.Code)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// UploadAvatar godoc
// @Summary      上传当前小程序用户头像
// @Description  校验图片类型与大小后持久化到本地存储，返回可访问的头像 URL。
// @Tags         Wemini
// @Accept       multipart/form-data
// @Produce      json
// @Param        file  formData  file  true  "头像图片文件"
// @Success      200   {object}  map[string]interface{}  "更新后的资料"
// @Security     Bearer
// @Router       /wemini/profile/avatar [post]
func (h *ProfileHandler) UploadAvatar(c *gin.Context) {
	cl, ok := caller(c)
	if !ok {
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		_ = c.Error(apperrors.NewBadRequestError("avatar file is required"))
		return
	}
	view, err := h.svc.UploadAvatar(c.Request.Context(), cl, file)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// Avatar godoc
// @Summary      下载当前小程序用户头像
// @Description  匿名读取已持久化的头像图片，供小程序 <image> 标签直接加载。
// @Tags         Wemini
// @Produce      image/*
// @Param        path  query  string  true  "local:// 头像存储引用"
// @Success      200   {file}    binary
// @Router       /wemini/avatar [get]
func (h *ProfileHandler) Avatar(c *gin.Context) {
	reader, contentType, err := h.svc.AvatarFile(c.Request.Context(), c.Query("path"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	defer reader.Close()
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "public, max-age=86400")
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, reader)
}

// Usage godoc
// @Summary      获取当前小程序用户用量统计
// @Description  返回今日 Token 用量与累计 Token 用量。start/end 为可选的北京时间自然日（YYYY-MM-DD，含首尾）；都不传时 total_tokens 为全部历史累计。
// @Tags         Wemini
// @Produce      json
// @Param        start  query  string  false  "起始日期 YYYY-MM-DD（北京时间）"
// @Param        end    query  string  false  "结束日期 YYYY-MM-DD（北京时间）"
// @Success      200  {object}  map[string]interface{}  "{success, data}"
// @Security     Bearer
// @Router       /wemini/usage [get]
func (h *ProfileHandler) Usage(c *gin.Context) {
	cl, ok := caller(c)
	if !ok {
		return
	}
	view, err := h.svc.Usage(c.Request.Context(), cl, c.Query("start"), c.Query("end"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// UsageBill godoc
// @Summary      获取当前小程序用户某天 Token 账单
// @Description  按问答轮次汇总当天全部 Token 消耗；每轮 = 触发该轮提问的主回答及 rerank/embedding/实体抽取等辅助调用。total_tokens 与同一日期用量接口的 today_tokens 同源，恒等于 rounds 之和加 other_tokens。
// @Tags         Wemini
// @Produce      json
// @Param        date  query  string  false  "账单日期 YYYY-MM-DD（北京时间），默认今天"
// @Success      200  {object}  map[string]interface{}  "{success, data}"
// @Security     Bearer
// @Router       /wemini/usage/bill [get]
func (h *ProfileHandler) UsageBill(c *gin.Context) {
	cl, ok := caller(c)
	if !ok {
		return
	}
	view, err := h.svc.UsageBill(c.Request.Context(), cl, c.Query("date"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// UsageBillDays godoc
// @Summary      获取当前小程序用户全部 Token 账单日期列表
// @Description  返回有消耗的北京时间自然日（新到旧）及每天总 Token；today 为当前北京时间日期，供前端标记“今天”。点击某天后用 /wemini/usage/bill?date=YYYY-MM-DD 取明细。
// @Tags         Wemini
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "{success, data}"
// @Security     Bearer
// @Router       /wemini/usage/bill/days [get]
func (h *ProfileHandler) UsageBillDays(c *gin.Context) {
	cl, ok := caller(c)
	if !ok {
		return
	}
	view, err := h.svc.UsageBillDays(c.Request.Context(), cl)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}
