package wemini

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/service/wemini"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

type fakeProfileService struct {
	view       *wemini.ProfileView
	usage      *wemini.UsageView
	err        error
	caller     wemini.Caller
	upsert     wemini.ProfileInput
	code       string
	avatarErr  error
	avatarRC   io.ReadCloser
	usageStart string
	usageEnd   string
	billDate   string
	usageBill  *wemini.UsageBillView
	billDays   *wemini.UsageBillDaysView
}

func (f *fakeProfileService) GetProfile(_ context.Context, caller wemini.Caller) (*wemini.ProfileView, error) {
	f.caller = caller
	return f.view, f.err
}

func (f *fakeProfileService) UpsertProfile(
	_ context.Context, caller wemini.Caller, in wemini.ProfileInput,
) (*wemini.ProfileView, error) {
	f.caller = caller
	f.upsert = in
	return f.view, f.err
}

func (f *fakeProfileService) BindPhone(
	_ context.Context, caller wemini.Caller, code string,
) (*wemini.ProfileView, error) {
	f.caller = caller
	f.code = code
	return f.view, f.err
}

func (f *fakeProfileService) UploadAvatar(
	_ context.Context, caller wemini.Caller, _ *multipart.FileHeader,
) (*wemini.ProfileView, error) {
	f.caller = caller
	return f.view, f.err
}

func (f *fakeProfileService) AvatarFile(_ context.Context, _ string) (io.ReadCloser, string, error) {
	return f.avatarRC, "image/png", f.avatarErr
}

func (f *fakeProfileService) Usage(
	_ context.Context, caller wemini.Caller, start, end string,
) (*wemini.UsageView, error) {
	f.caller = caller
	f.usageStart = start
	f.usageEnd = end
	return f.usage, f.err
}

func (f *fakeProfileService) UsageBill(
	_ context.Context, caller wemini.Caller, date string,
) (*wemini.UsageBillView, error) {
	f.caller = caller
	f.billDate = date
	return f.usageBill, f.err
}

func (f *fakeProfileService) UsageBillDays(
	_ context.Context, caller wemini.Caller,
) (*wemini.UsageBillDaysView, error) {
	f.caller = caller
	return f.billDays, f.err
}

func renderErrors(c *gin.Context) {
	c.Next()
	if len(c.Errors) == 0 {
		return
	}
	if appErr, ok := apperrors.IsAppError(c.Errors.Last().Err); ok {
		c.JSON(appErr.HTTPCode, gin.H{"success": false, "error": gin.H{"message": appErr.Message}})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"success": false})
}

func testRouter(f *fakeProfileService, withIdentity bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(renderErrors)
	r.Use(func(c *gin.Context) {
		if withIdentity {
			ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(10000))
			ctx = types.WithPrincipal(ctx, types.Principal{
				Type: types.PrincipalAPIExternalUser, ID: "10000:openid-1",
			})
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	})
	h := &ProfileHandler{svc: f}
	r.GET("/wemini/profile", h.GetProfile)
	r.PATCH("/wemini/profile", h.UpdateProfile)
	r.POST("/wemini/profile/phone", h.BindPhone)
	r.POST("/wemini/profile/avatar", h.UploadAvatar)
	r.GET("/wemini/avatar", h.Avatar)
	r.GET("/wemini/usage", h.Usage)
	r.GET("/wemini/usage/bill", h.UsageBill)
	r.GET("/wemini/usage/bill/days", h.UsageBillDays)
	return r
}

func postJSON(r http.Handler, path, body string) *httptest.ResponseRecorder {
	return jsonRequest(r, http.MethodPost, path, body)
}

func patchJSON(r http.Handler, path, body string) *httptest.ResponseRecorder {
	return jsonRequest(r, http.MethodPatch, path, body)
}

func jsonRequest(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestGetProfile(t *testing.T) {
	f := &fakeProfileService{view: &wemini.ProfileView{Nickname: "小明", MaskedPhone: "138****5678"}}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/profile", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "小明")
	assert.Equal(t, uint64(10000), f.caller.TenantID)
	assert.Equal(t, "openid-1", f.caller.ExternalID)
}

func TestUpdateProfile(t *testing.T) {
	f := &fakeProfileService{view: &wemini.ProfileView{Nickname: "小红"}}
	r := testRouter(f, true)

	w := patchJSON(r, "/wemini/profile", `{"nickname":"小红","avatar":"https://x/a.png","union_id":"u-1"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "小红", f.upsert.Nickname)
	assert.Equal(t, "https://x/a.png", f.upsert.Avatar)
	assert.Equal(t, "u-1", f.upsert.UnionID)
}

func TestUpdateProfileRejectsUnknownField(t *testing.T) {
	f := &fakeProfileService{}
	r := testRouter(f, true)

	w := patchJSON(r, "/wemini/profile", `{"nickname":"x","unknown":1}`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestBindPhone(t *testing.T) {
	f := &fakeProfileService{view: &wemini.ProfileView{MaskedPhone: "138****5678", PhoneVerified: true}}
	r := testRouter(f, true)

	w := postJSON(r, "/wemini/profile/phone", `{"code":"phone-code"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "phone-code", f.code)
}

func TestUsage(t *testing.T) {
	f := &fakeProfileService{usage: &wemini.UsageView{TodayTokens: 10, TotalTokens: 20}}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/usage?start=2026-12-21&end=2026-12-22", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "today_tokens")
	assert.Equal(t, "2026-12-21", f.usageStart)
	assert.Equal(t, "2026-12-22", f.usageEnd)
}

func TestUsageWithoutRangePassesEmptyDates(t *testing.T) {
	f := &fakeProfileService{usage: &wemini.UsageView{}}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/usage", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, f.usageStart)
	assert.Empty(t, f.usageEnd)
	assert.JSONEq(t, `{"success":true,"data":{"today_tokens":0,"total_tokens":0}}`, w.Body.String())
}

func TestUsageBill(t *testing.T) {
	f := &fakeProfileService{usageBill: &wemini.UsageBillView{
		Date:        "2026-12-25",
		TotalTokens: 24243,
		Rounds:      []wemini.UsageRoundView{{Time: "09:35", Tokens: 24243}},
	}}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/usage/bill?date=2026-12-25", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "2026-12-25", f.billDate)
	assert.Contains(t, w.Body.String(), `"total_tokens":24243`)
	assert.Contains(t, w.Body.String(), `"other_tokens":0`)
}

func TestUsageBillDays(t *testing.T) {
	f := &fakeProfileService{billDays: &wemini.UsageBillDaysView{
		Today: "2026-12-25",
		Days:  []wemini.UsageBillDayView{{Date: "2026-12-25", TotalTokens: 15}},
	}}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/usage/bill/days", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"today":"2026-12-25"`)
	assert.Contains(t, w.Body.String(), `"days":[`)
	assert.Contains(t, w.Body.String(), `"total_tokens":15`)
	assert.Equal(t, uint64(10000), f.caller.TenantID)
	assert.Equal(t, "openid-1", f.caller.ExternalID)
}

func TestUsageBillDefaultsToTodayAndRejectsBadDate(t *testing.T) {
	f := &fakeProfileService{usageBill: &wemini.UsageBillView{}}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/usage/bill", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, f.billDate)

	f.err = apperrors.NewBadRequestError("invalid date, expected YYYY-MM-DD")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/usage/bill?date=bad", nil))
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestMissingIdentityIsUnauthorized(t *testing.T) {
	f := &fakeProfileService{}
	r := testRouter(f, false)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/profile", nil))
	require.Equal(t, http.StatusUnauthorized, w.Code, w.Body.String())
}

func TestServiceErrorRendersStatus(t *testing.T) {
	f := &fakeProfileService{err: apperrors.NewForbiddenError("not an external user")}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/profile", nil))
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
}

func multipartAvatarBody(t *testing.T, fileName string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	buf := &bytes.Buffer{}
	w := multipart.NewWriter(buf)
	part, err := w.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	_ = w.Close()
	return buf, w.FormDataContentType()
}

func TestUploadAvatar(t *testing.T) {
	f := &fakeProfileService{view: &wemini.ProfileView{
		Nickname: "小明",
		Avatar:   "/api/v1/wemini/avatar?path=local://10000/avatar/a.png",
	}}
	r := testRouter(f, true)

	buf, ct := multipartAvatarBody(t, "avatar.png", []byte("png-data"))
	req := httptest.NewRequest(http.MethodPost, "/wemini/profile/avatar", buf)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "小明")
	assert.Contains(t, w.Body.String(), "/api/v1/wemini/avatar?path=")
}

func TestAvatarDownload(t *testing.T) {
	f := &fakeProfileService{avatarRC: io.NopCloser(bytes.NewBufferString("png-bytes"))}
	r := testRouter(f, true)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/wemini/avatar?path=local://1/avatar/a.png", nil))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Body.String(), "png-bytes")
}
