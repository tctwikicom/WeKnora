package wemini

import (
	"bufio"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
)

// phonePattern matches a mainland mobile number: 11 digits, leading 1, second
// digit 3-9. Channel-issued numbers are not supported by this basic check yet.
var phonePattern = regexp.MustCompile(`^1[3-9]\d{9}$`)

// maxAvatarBytes caps the uploaded avatar image size (2 MiB).
const maxAvatarBytes = 2 << 20

// avatarContentType maps accepted image extensions to their Content-Type.
var avatarContentType = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
}

// avatarExt accepts the suffix of a persisted local:// reference for download.
func avatarExtContentType(rel string) string {
	return avatarContentType[strings.ToLower(filepath.Ext(rel))]
}

// Caller is the authenticated external-channel caller resolved from context.
type Caller struct {
	TenantID     uint64
	ExternalType string
	ExternalID   string
}

// CallerFromContext resolves the mini-program caller. It rejects web accounts,
// API-key principals and any non-external principal so profile rows cannot be
// touched by another channel's identity.
func CallerFromContext(ctx context.Context) (Caller, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return Caller{}, apperrors.NewUnauthorizedError("workspace context is required")
	}
	p, ok := types.PrincipalFromContext(ctx)
	if !ok || p.Type != types.PrincipalAPIExternalUser {
		return Caller{}, apperrors.NewForbiddenError("only an external channel user can access this resource")
	}
	// Principal.ID is "<tenantID>:<externalUserID>" built by the API auth layer.
	tenantPart, externalID, found := strings.Cut(p.ID, ":")
	if !found || strings.TrimSpace(externalID) == "" {
		return Caller{}, apperrors.NewUnauthorizedError("invalid external user identity")
	}
	idTenant, err := strconv.ParseUint(tenantPart, 10, 64)
	if err != nil || idTenant != tenantID {
		return Caller{}, apperrors.NewForbiddenError("workspace identity mismatch")
	}
	return Caller{
		TenantID:     tenantID,
		ExternalType: types.ExternalTypeWechat,
		ExternalID:   strings.TrimSpace(externalID),
	}, nil
}

// ProfileInput carries channel-supplied profile fields for an upsert. An empty
// string leaves the existing value untouched (PATCH semantics).
type ProfileInput struct {
	Nickname string
	Avatar   string
	UnionID  string
}

// ProfileView is the profile payload returned to the mini-program. The phone
// number is never returned in full; only a masked version is exposed.
type ProfileView struct {
	Nickname      string     `json:"nickname"`
	Avatar        string     `json:"avatar"`
	MaskedPhone   string     `json:"masked_phone,omitempty"`
	PhoneVerified bool       `json:"phone_verified"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
}

// UsageView is the per-user token usage summary. Both fields are always
// non-negative integers; absent usage is reported as 0.
type UsageView struct {
	TodayTokens int64 `json:"today_tokens"`
	TotalTokens int64 `json:"total_tokens"`
}

// ProfileService reads and writes external-channel profiles.
type ProfileService struct {
	repo          interfaces.ExternalUserProfileRepository
	phoneExchange PhoneExchange
	filesvc       interfaces.FileService
	db            *gorm.DB
	now           func() time.Time
}

// NewProfileService builds a service over the profile repository, phone
// exchange client, local file storage and the shared database used by the
// token usage summary.
func NewProfileService(
	repo interfaces.ExternalUserProfileRepository,
	exchange PhoneExchange,
	filesvc interfaces.FileService,
	db *gorm.DB,
) *ProfileService {
	return &ProfileService{repo: repo, phoneExchange: exchange, filesvc: filesvc, db: db, now: time.Now}
}

// GetProfile returns the caller's profile, or an empty view when no row exists
// yet (first launch before any profile has been written).
func (s *ProfileService) GetProfile(ctx context.Context, caller Caller) (*ProfileView, error) {
	profile, err := s.repo.GetByIdentity(ctx, caller.TenantID, caller.ExternalType, caller.ExternalID)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return &ProfileView{}, nil
	}
	view := viewOf(profile)
	view.Avatar = s.avatarURL(view.Avatar)
	return &view, nil
}

// UpsertProfile creates the row on first sight, or updates the mutable channel
// fields of the existing profile. Empty input fields are left unchanged.
func (s *ProfileService) UpsertProfile(ctx context.Context, caller Caller, in ProfileInput) (*ProfileView, error) {
	profile, err := s.repo.GetByIdentity(ctx, caller.TenantID, caller.ExternalType, caller.ExternalID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if profile == nil {
		profile = &types.ExternalUserProfile{
			ID:           uuid.NewString(),
			TenantID:     caller.TenantID,
			ExternalType: caller.ExternalType,
			ExternalID:   caller.ExternalID,
			Nickname:     strings.TrimSpace(in.Nickname),
			Avatar:       strings.TrimSpace(in.Avatar),
			UnionID:      strings.TrimSpace(in.UnionID),
			LastLoginAt:  &now,
		}
		if err := s.repo.Create(ctx, profile); err != nil {
			return nil, err
		}
		view := viewOf(profile)
		view.Avatar = s.avatarURL(view.Avatar)
		return &view, nil
	}
	if strings.TrimSpace(in.Nickname) != "" {
		profile.Nickname = strings.TrimSpace(in.Nickname)
	}
	if strings.TrimSpace(in.Avatar) != "" {
		profile.Avatar = strings.TrimSpace(in.Avatar)
	}
	if strings.TrimSpace(in.UnionID) != "" {
		profile.UnionID = strings.TrimSpace(in.UnionID)
	}
	profile.LastLoginAt = &now
	if err := s.repo.Update(ctx, profile); err != nil {
		return nil, err
	}
	view := viewOf(profile)
	view.Avatar = s.avatarURL(view.Avatar)
	return &view, nil
}

// BindPhone consumes the WeChat getPhoneNumber code, exchanges it for the
// verified mobile number server-side, seals it and stores it against the caller.
// The client never sends a plaintext phone number.
func (s *ProfileService) BindPhone(ctx context.Context, caller Caller, code string) (*ProfileView, error) {
	phone, err := s.phoneExchange.ExchangePhone(ctx, code, caller.ExternalID)
	if err != nil {
		return nil, err
	}
	phone = strings.TrimSpace(phone)
	if !phonePattern.MatchString(phone) {
		return nil, apperrors.NewBadRequestError("invalid phone number")
	}
	key := utils.GetAESKey()
	if key == nil {
		return nil, apperrors.NewServiceUnavailableError("phone encryption is not configured on this server")
	}
	ciphertext, err := utils.EncryptAESGCMAlways(phone, key)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to encrypt phone number")
	}

	profile, err := s.repo.GetByIdentity(ctx, caller.TenantID, caller.ExternalType, caller.ExternalID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if profile == nil {
		profile = &types.ExternalUserProfile{
			ID:            uuid.NewString(),
			TenantID:      caller.TenantID,
			ExternalType:  caller.ExternalType,
			ExternalID:    caller.ExternalID,
			Phone:         ciphertext,
			PhoneVerified: true,
			LastLoginAt:   &now,
		}
		if err := s.repo.Create(ctx, profile); err != nil {
			return nil, err
		}
	} else {
		profile.Phone = ciphertext
		profile.PhoneVerified = true
		profile.LastLoginAt = &now
		if err := s.repo.Update(ctx, profile); err != nil {
			return nil, err
		}
	}
	view := viewOf(profile)
	view.Avatar = s.avatarURL(view.Avatar)
	return &view, nil
}

// UploadAvatar validates and persists the caller's avatar image, stores the
// internal storage reference against the profile, and returns the view with a
// loadable download URL. The stored value itself is never exposed directly.
func (s *ProfileService) UploadAvatar(ctx context.Context, caller Caller, file *multipart.FileHeader) (*ProfileView, error) {
	if file == nil {
		return nil, apperrors.NewBadRequestError("avatar file is required")
	}
	if file.Size > maxAvatarBytes {
		return nil, apperrors.NewBadRequestError("avatar too large (max 2 MiB)")
	}
	if avatarExtContentType(file.Filename) == "" {
		return nil, apperrors.NewBadRequestError("unsupported image type")
	}

	rel, err := s.filesvc.SaveFile(ctx, file, caller.TenantID, "avatar")
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to store avatar")
	}

	profile, err := s.repo.GetByIdentity(ctx, caller.TenantID, caller.ExternalType, caller.ExternalID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if profile == nil {
		profile = &types.ExternalUserProfile{
			ID:           uuid.NewString(),
			TenantID:     caller.TenantID,
			ExternalType: caller.ExternalType,
			ExternalID:   caller.ExternalID,
			Avatar:       rel,
			LastLoginAt:  &now,
		}
		if err := s.repo.Create(ctx, profile); err != nil {
			return nil, err
		}
	} else {
		profile.Avatar = rel
		profile.LastLoginAt = &now
		if err := s.repo.Update(ctx, profile); err != nil {
			return nil, err
		}
	}

	view := viewOf(profile)
	view.Avatar = s.avatarURL(view.Avatar)
	return &view, nil
}

// AvatarFile opens a persisted avatar for anonymous download. Only storage
// references produced by this service are accepted: resource:// handles from
// the resource catalog (the normal path with the catalog-backed file service)
// and legacy local:// paths. Path traversal is rejected by the underlying
// FileService, which resolves the reference under the local storage base
// directory.
func (s *ProfileService) AvatarFile(ctx context.Context, path string) (io.ReadCloser, string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, "", apperrors.NewBadRequestError("avatar path is required")
	}
	isResource := strings.HasPrefix(path, "resource://")
	if !isResource && !strings.HasPrefix(path, "local://") {
		return nil, "", apperrors.NewBadRequestError("invalid avatar path")
	}
	// local:// paths carry the image extension, so the type can be derived
	// without reading the file. resource:// handles are opaque and carry no
	// extension; their type is sniffed from the stored bytes below.
	contentType := avatarExtContentType(path)
	if contentType == "" && !isResource {
		return nil, "", apperrors.NewBadRequestError("unsupported image type")
	}
	reader, err := s.filesvc.GetFile(ctx, path)
	if err != nil {
		return nil, "", apperrors.NewNotFoundError("avatar not found")
	}
	if contentType != "" {
		return reader, contentType, nil
	}
	return sniffAvatarReader(reader)
}

// sniffAvatarReader detects an image content type from the leading bytes of an
// avatar stream (resource handles have no filename extension) and wraps the
// reader so the peeked bytes are still delivered to the response body.
func sniffAvatarReader(reader io.ReadCloser) (io.ReadCloser, string, error) {
	buffered := bufio.NewReader(reader)
	head, err := buffered.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		_ = reader.Close()
		return nil, "", apperrors.NewInternalServerError("failed to read avatar")
	}
	contentType := http.DetectContentType(head)
	if !strings.HasPrefix(contentType, "image/") {
		_ = reader.Close()
		return nil, "", apperrors.NewBadRequestError("unsupported image type")
	}
	return struct {
		io.Reader
		io.Closer
	}{buffered, reader}, contentType, nil
}

// avatarURL turns an internal storage reference into a download URL the mini
// program can load directly from an <image> tag (no auth header attached).
// Catalog-backed file storage returns resource:// handles; legacy local
// storage returns local:// paths. Both are rewritten to the avatar download
// endpoint. Already-http(s) values are returned as-is; other references are
// not rewritten by this channel.
func (s *ProfileService) avatarURL(internal string) string {
	internal = strings.TrimSpace(internal)
	if internal == "" {
		return ""
	}
	if strings.HasPrefix(internal, "http://") || strings.HasPrefix(internal, "https://") {
		return internal
	}
	if !strings.HasPrefix(internal, "local://") && !strings.HasPrefix(internal, "resource://") {
		return internal
	}
	return "/api/v1/wemini/avatar?path=" + url.QueryEscape(internal)
}

// viewOf projects a stored row into the client-facing view, masking the phone.
func viewOf(profile *types.ExternalUserProfile) ProfileView {
	view := ProfileView{
		Nickname:      profile.Nickname,
		Avatar:        profile.Avatar,
		PhoneVerified: profile.PhoneVerified,
		LastLoginAt:   profile.LastLoginAt,
	}
	if phone, ok := utils.DecryptStoredSecretLenient(profile.Phone); ok && phone != "" {
		view.MaskedPhone = MaskPhone(phone)
	}
	return view
}

// MaskPhone keeps the leading three and trailing four digits, masking the
// middle. Short numbers are fully masked.
func MaskPhone(phone string) string {
	phone = strings.TrimSpace(phone)
	if len(phone) < 7 {
		return "****"
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}
