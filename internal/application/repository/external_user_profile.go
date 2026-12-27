package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type externalUserProfileRepository struct {
	db *gorm.DB
}

// NewExternalUserProfileRepository creates a repository backed by GORM.
func NewExternalUserProfileRepository(db *gorm.DB) interfaces.ExternalUserProfileRepository {
	return &externalUserProfileRepository{db: db}
}

func (r *externalUserProfileRepository) owned(
	ctx context.Context, tenantID uint64, externalType, externalID string,
) *gorm.DB {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND external_type = ? AND external_id = ?", tenantID, externalType, externalID)
}

func (r *externalUserProfileRepository) GetByIdentity(
	ctx context.Context, tenantID uint64, externalType, externalID string,
) (*types.ExternalUserProfile, error) {
	var profile types.ExternalUserProfile
	err := r.owned(ctx, tenantID, externalType, externalID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get external user profile: %w", err)
	}
	return &profile, nil
}

func (r *externalUserProfileRepository) Create(ctx context.Context, profile *types.ExternalUserProfile) error {
	if profile == nil || profile.ID == "" || profile.TenantID == 0 ||
		profile.ExternalType == "" || profile.ExternalID == "" {
		return errors.New("external user profile identity is required")
	}
	if err := r.db.WithContext(ctx).Create(profile).Error; err != nil {
		if isExternalProfileUniqueViolation(err) {
			return types.ErrExternalProfileConflict
		}
		return fmt.Errorf("create external user profile: %w", err)
	}
	return nil
}

func (r *externalUserProfileRepository) Update(ctx context.Context, profile *types.ExternalUserProfile) error {
	if profile == nil {
		return errors.New("external user profile is required")
	}
	// Confirm the row exists for this identity first; the affected-row count
	// alone is not relied on to detect a missing row.
	existing, err := r.GetByIdentity(ctx, profile.TenantID, profile.ExternalType, profile.ExternalID)
	if err != nil {
		return err
	}
	if existing == nil {
		return types.ErrExternalProfileNotFound
	}
	res := r.owned(ctx, profile.TenantID, profile.ExternalType, profile.ExternalID).
		Model(&types.ExternalUserProfile{}).
		Select("union_id", "nickname", "avatar", "phone", "phone_verified", "last_login_at", "updated_at").
		Updates(profile)
	if res.Error != nil {
		if isExternalProfileUniqueViolation(res.Error) {
			return types.ErrExternalProfileConflict
		}
		return fmt.Errorf("update external user profile: %w", res.Error)
	}
	return nil
}

func (r *externalUserProfileRepository) TouchLogin(
	ctx context.Context, tenantID uint64, externalType, externalID string, at time.Time,
) error {
	return r.owned(ctx, tenantID, externalType, externalID).
		Model(&types.ExternalUserProfile{}).
		UpdateColumn("last_login_at", normalizeTimeUTC(at)).Error
}

// isExternalProfileUniqueViolation recognizes the identity unique constraint
// on both dialects, translated or not.
func isExternalProfileUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint")
}
