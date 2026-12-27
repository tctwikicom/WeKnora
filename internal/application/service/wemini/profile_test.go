package wemini

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

const testAESKey = "kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk"

// fakeProfileRepo is an in-memory repository standing in for the GORM store.
type fakeProfileRepo struct {
	row       *types.ExternalUserProfile
	createErr error
	updateErr error
	created   bool
	updated   bool
}

func (f *fakeProfileRepo) GetByIdentity(
	_ context.Context, _ uint64, _, _ string,
) (*types.ExternalUserProfile, error) {
	if f.row == nil {
		return nil, nil
	}
	cp := *f.row
	return &cp, nil
}

func (f *fakeProfileRepo) Create(_ context.Context, p *types.ExternalUserProfile) error {
	f.created = true
	if f.createErr != nil {
		return f.createErr
	}
	cp := *p
	f.row = &cp
	return nil
}

func (f *fakeProfileRepo) Update(_ context.Context, p *types.ExternalUserProfile) error {
	f.updated = true
	if f.updateErr != nil {
		return f.updateErr
	}
	cp := *p
	f.row = &cp
	return nil
}

func (f *fakeProfileRepo) TouchLogin(_ context.Context, _ uint64, _, _ string, _ time.Time) error {
	return nil
}

// fakePhoneExchange stands in for the WeChat phone exchange client.
type fakePhoneExchange struct {
	phone      string
	err        error
	lastCode   string
	lastOpenID string
}

func (f *fakePhoneExchange) ExchangePhone(_ context.Context, code, openid string) (string, error) {
	f.lastCode = code
	f.lastOpenID = openid
	if f.err != nil {
		return "", f.err
	}
	return f.phone, nil
}

// stubFileService stands in for the persistent FileService; records the saved
// reference so avatar upload tests can assert the stored internal path.
type stubFileService struct {
	savedRel    string
	saveErr     error
	getData     []byte
	getErr      error
	lastGetPath string
}

func (s *stubFileService) CheckConnectivity(context.Context) error { return nil }

func (s *stubFileService) SaveFile(
	_ context.Context, file *multipart.FileHeader, tenantID uint64, knowledgeID string,
) (string, error) {
	if s.saveErr != nil {
		return "", s.saveErr
	}
	s.savedRel = "local://" + strconv.FormatUint(tenantID, 10) + "/" + knowledgeID + "/" + file.Filename
	return s.savedRel, nil
}

func (s *stubFileService) SaveBytes(context.Context, []byte, uint64, string, bool) (string, error) {
	return "", nil
}

func (s *stubFileService) GetFile(_ context.Context, path string) (io.ReadCloser, error) {
	s.lastGetPath = path
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.getData == nil {
		return nil, errors.New("not found")
	}
	return io.NopCloser(bytes.NewReader(s.getData)), nil
}

func (s *stubFileService) GetFileURL(context.Context, string) (string, error) { return "", nil }

func (s *stubFileService) DeleteFile(context.Context, string) error { return nil }

func (s *stubFileService) CopyFile(context.Context, string, uint64, string) (string, error) {
	return "", nil
}

func ctxWithPrincipal(tenant uint64, p types.Principal) context.Context {
	ctx := context.Background()
	if tenant != 0 {
		ctx = context.WithValue(ctx, types.TenantIDContextKey, tenant)
	}
	if p.Valid() {
		ctx = types.WithPrincipal(ctx, p)
	}
	return ctx
}

func errStatusCode(t *testing.T, err error) int {
	t.Helper()
	var appErr *apperrors.AppError
	require.True(t, errors.As(err, &appErr), "want an AppError, got %v", err)
	return appErr.HTTPCode
}

func TestCallerFromContext(t *testing.T) {
	external := types.Principal{Type: types.PrincipalAPIExternalUser, ID: "10000:openid-1"}

	cases := []struct {
		name      string
		tenant    uint64
		principal types.Principal
		wantErr   int
		wantID    string
	}{
		{
			name:      "external user resolves openid",
			tenant:    10000,
			principal: external,
			wantID:    "openid-1",
		},
		{
			name:    "missing tenant context is unauthorized",
			tenant:  0,
			wantErr: 401,
		},
		{
			name:      "web account is forbidden",
			tenant:    10000,
			principal: types.Principal{Type: types.PrincipalWebUser, ID: "u1"},
			wantErr:   403,
		},
		{
			name:      "principal without tenant separator is unauthorized",
			tenant:    10000,
			principal: types.Principal{Type: types.PrincipalAPIExternalUser, ID: "openid-only"},
			wantErr:   401,
		},
		{
			name:      "tenant mismatch is forbidden",
			tenant:    10000,
			principal: types.Principal{Type: types.PrincipalAPIExternalUser, ID: "9999:openid-1"},
			wantErr:   403,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caller, err := CallerFromContext(ctxWithPrincipal(tc.tenant, tc.principal))
			if tc.wantErr != 0 {
				require.Error(t, err)
				assert.Equal(t, tc.wantErr, errStatusCode(t, err))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.tenant, caller.TenantID)
			assert.Equal(t, types.ExternalTypeWechat, caller.ExternalType)
			assert.Equal(t, tc.wantID, caller.ExternalID)
		})
	}
}

func TestMaskPhone(t *testing.T) {
	cases := map[string]string{
		"13812345678":  "138****5678",
		" 13812345678": "138****5678",
		"12345":        "****",
		"":             "****",
	}
	for in, want := range cases {
		assert.Equal(t, want, MaskPhone(in))
	}
}

func TestGetProfileEmptyWhenAbsent(t *testing.T) {
	repo := &fakeProfileRepo{}
	svc := NewProfileService(repo, &fakePhoneExchange{}, &stubFileService{}, nil)
	view, err := svc.GetProfile(context.Background(), Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"})
	require.NoError(t, err)
	assert.Empty(t, view.Nickname)
	assert.Empty(t, view.MaskedPhone)
}

func TestUpsertProfileCreatesThenUpdates(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", testAESKey)
	repo := &fakeProfileRepo{}
	svc := NewProfileService(repo, &fakePhoneExchange{}, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	view, err := svc.UpsertProfile(context.Background(), caller, ProfileInput{Nickname: "小明", Avatar: "https://a/avatar.png"})
	require.NoError(t, err)
	assert.True(t, repo.created)
	assert.Equal(t, "小明", view.Nickname)
	assert.Equal(t, "https://a/avatar.png", view.Avatar)

	// Empty nickname leaves the existing value; a non-empty avatar replaces it.
	view, err = svc.UpsertProfile(context.Background(), caller, ProfileInput{Nickname: "", Avatar: "https://b/avatar.png"})
	require.NoError(t, err)
	assert.True(t, repo.updated)
	assert.Equal(t, "小明", view.Nickname, "empty nickname must not overwrite")
	assert.Equal(t, "https://b/avatar.png", view.Avatar)
}

func TestBindPhoneEncryptsAndMasks(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", testAESKey)
	repo := &fakeProfileRepo{}
	exchange := &fakePhoneExchange{phone: "13812345678"}
	svc := NewProfileService(repo, exchange, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	view, err := svc.BindPhone(context.Background(), caller, "phone-code")
	require.NoError(t, err)
	assert.Equal(t, "phone-code", exchange.lastCode)
	assert.Equal(t, "o1", exchange.lastOpenID)
	assert.Equal(t, "138****5678", view.MaskedPhone)
	assert.True(t, view.PhoneVerified)
	require.NotNil(t, repo.row)
	assert.Contains(t, repo.row.Phone, "enc:v1:", "stored phone is sealed ciphertext")
	assert.NotContains(t, repo.row.Phone, "13812345678", "plaintext phone must not be stored")
}

func TestBindPhoneRejectsInvalidNumber(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", testAESKey)
	exchange := &fakePhoneExchange{phone: "123"}
	svc := NewProfileService(&fakeProfileRepo{}, exchange, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	_, err := svc.BindPhone(context.Background(), caller, "bad-code")
	require.Error(t, err)
	assert.Equal(t, 400, errStatusCode(t, err))
}

func TestBindPhoneRequiresEncryptionKey(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "")
	exchange := &fakePhoneExchange{phone: "13812345678"}
	svc := NewProfileService(&fakeProfileRepo{}, exchange, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	_, err := svc.BindPhone(context.Background(), caller, "code")
	require.Error(t, err)
	assert.Equal(t, 503, errStatusCode(t, err))
}

func TestBindPhonePropagatesExchangeFailure(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", testAESKey)
	exchange := &fakePhoneExchange{err: apperrors.NewBadRequestError("invalid code")}
	svc := NewProfileService(&fakeProfileRepo{}, exchange, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	_, err := svc.BindPhone(context.Background(), caller, "stale-code")
	require.Error(t, err)
	assert.Equal(t, 400, errStatusCode(t, err))
}

func TestUploadAvatarPersistsAndReturnsDownloadURL(t *testing.T) {
	repo := &fakeProfileRepo{}
	stub := &stubFileService{}
	svc := NewProfileService(repo, &fakePhoneExchange{}, stub, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	file := &multipart.FileHeader{Filename: "avatar.png", Size: 10}
	view, err := svc.UploadAvatar(context.Background(), caller, file)
	require.NoError(t, err)

	assert.Equal(t, "local://1/avatar/avatar.png", stub.savedRel)
	require.NotNil(t, repo.row)
	assert.Equal(t, "local://1/avatar/avatar.png", repo.row.Avatar)
	assert.Contains(t, view.Avatar, "/api/v1/wemini/avatar?path=local%3A%2F%2F1%2Favatar%2Favatar.png")
}

func TestUploadAvatarRejectsUnsupportedType(t *testing.T) {
	svc := NewProfileService(&fakeProfileRepo{}, &fakePhoneExchange{}, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	file := &multipart.FileHeader{Filename: "avatar.exe", Size: 10}
	_, err := svc.UploadAvatar(context.Background(), caller, file)
	require.Error(t, err)
	assert.Equal(t, 400, errStatusCode(t, err))
}

func TestUploadAvatarRejectsOversize(t *testing.T) {
	svc := NewProfileService(&fakeProfileRepo{}, &fakePhoneExchange{}, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	file := &multipart.FileHeader{Filename: "avatar.png", Size: maxAvatarBytes + 1}
	_, err := svc.UploadAvatar(context.Background(), caller, file)
	require.Error(t, err)
	assert.Equal(t, 400, errStatusCode(t, err))
}

func TestGetProfileRewritesResourceAvatarToDownloadURL(t *testing.T) {
	const ref = "resource://7GR4DuTeWmJFxj-LX1LHtQ"
	repo := &fakeProfileRepo{row: &types.ExternalUserProfile{
		TenantID:     1,
		ExternalType: types.ExternalTypeWechat,
		ExternalID:   "o1",
		Avatar:       ref,
	}}
	svc := NewProfileService(repo, &fakePhoneExchange{}, &stubFileService{}, nil)
	caller := Caller{TenantID: 1, ExternalType: types.ExternalTypeWechat, ExternalID: "o1"}

	view, err := svc.GetProfile(context.Background(), caller)
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/wemini/avatar?path="+url.QueryEscape(ref), view.Avatar)
}

func TestAvatarFileServesResourceHandleWithSniffedType(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	stub := &stubFileService{getData: png}
	svc := NewProfileService(&fakeProfileRepo{}, &fakePhoneExchange{}, stub, nil)

	reader, contentType, err := svc.AvatarFile(context.Background(), "resource://7GR4DuTeWmJFxj-LX1LHtQ")
	require.NoError(t, err)
	defer reader.Close()
	assert.Equal(t, "image/png", contentType)
	assert.Equal(t, "resource://7GR4DuTeWmJFxj-LX1LHtQ", stub.lastGetPath)
	got, err := io.ReadAll(reader)
	require.NoError(t, err)
	assert.Equal(t, png, got, "sniffed bytes must still be delivered in full")
}

func TestAvatarFileRejectsNonImageResource(t *testing.T) {
	stub := &stubFileService{getData: []byte("<html>not an image</html>")}
	svc := NewProfileService(&fakeProfileRepo{}, &fakePhoneExchange{}, stub, nil)

	_, _, err := svc.AvatarFile(context.Background(), "resource://abc")
	require.Error(t, err)
	assert.Equal(t, 400, errStatusCode(t, err))
}

func TestAvatarFileRejectsUnsupportedScheme(t *testing.T) {
	svc := NewProfileService(&fakeProfileRepo{}, &fakePhoneExchange{}, &stubFileService{}, nil)
	for _, path := range []string{"", "s3://bucket/a.png", "https://x/a.png", "../../etc/passwd"} {
		_, _, err := svc.AvatarFile(context.Background(), path)
		require.Error(t, err, path)
		assert.Equal(t, 400, errStatusCode(t, err), path)
	}
}

func TestAvatarFileKeepsLocalPathExtensionType(t *testing.T) {
	stub := &stubFileService{getData: []byte("not-sniffed")}
	svc := NewProfileService(&fakeProfileRepo{}, &fakePhoneExchange{}, stub, nil)

	reader, contentType, err := svc.AvatarFile(context.Background(), "local://1/avatar/a.png")
	require.NoError(t, err)
	defer reader.Close()
	assert.Equal(t, "image/png", contentType)
	assert.Equal(t, "local://1/avatar/a.png", stub.lastGetPath)
}
