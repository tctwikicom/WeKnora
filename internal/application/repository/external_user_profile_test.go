package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

func newExternalProfileTestRepo(t *testing.T) interfaces.ExternalUserProfileRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&types.ExternalUserProfile{}))
	// AutoMigrate cannot express the composite unique identity index; match the migration.
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX uq_external_user_profiles_identity
		ON external_user_profiles(tenant_id, external_type, external_id) WHERE deleted_at IS NULL`).Error)
	return NewExternalUserProfileRepository(db)
}

func externalProfileRow(id, externalID string) *types.ExternalUserProfile {
	now := time.Now()
	return &types.ExternalUserProfile{
		ID:           id,
		TenantID:     1,
		ExternalType: types.ExternalTypeWechat,
		ExternalID:   externalID,
		Nickname:     "nickname",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

func TestExternalProfileRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newExternalProfileTestRepo(t)

	require.NoError(t, repo.Create(ctx, externalProfileRow("p1", "openid-1")))
	require.NoError(t, repo.Create(ctx, externalProfileRow("p2", "openid-2")))

	// Reusing the same tenant + channel + openid conflicts.
	err := repo.Create(ctx, externalProfileRow("p3", "openid-1"))
	require.ErrorIs(t, err, types.ErrExternalProfileConflict)

	// Identity lookup returns only the matching row.
	found, err := repo.GetByIdentity(ctx, 1, types.ExternalTypeWechat, "openid-1")
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, "p1", found.ID)

	other, err := repo.GetByIdentity(ctx, 1, types.ExternalTypeWechat, "openid-other")
	require.NoError(t, err)
	assert.Nil(t, other, "unknown openid is invisible")

	tenantOther, err := repo.GetByIdentity(ctx, 2, types.ExternalTypeWechat, "openid-1")
	require.NoError(t, err)
	assert.Nil(t, tenantOther, "other tenant cannot see the row")

	// Update mutates mutable fields.
	found.Nickname = "新昵称"
	found.Avatar = "https://a/avatar.png"
	require.NoError(t, repo.Update(ctx, found))
	got, err := repo.GetByIdentity(ctx, 1, types.ExternalTypeWechat, "openid-1")
	require.NoError(t, err)
	assert.Equal(t, "新昵称", got.Nickname)
	assert.Equal(t, "https://a/avatar.png", got.Avatar)

	// A row scoped to an unknown identity cannot be updated through this owner.
	stranger := *got
	stranger.ExternalID = "openid-other"
	require.ErrorIs(t, repo.Update(ctx, &stranger), types.ErrExternalProfileNotFound)

	// TouchLogin records the last login time.
	at := time.Now().Add(time.Minute).UTC().Truncate(time.Second)
	require.NoError(t, repo.TouchLogin(ctx, 1, types.ExternalTypeWechat, "openid-1", at))
	got, err = repo.GetByIdentity(ctx, 1, types.ExternalTypeWechat, "openid-1")
	require.NoError(t, err)
	require.NotNil(t, got.LastLoginAt)
	assert.True(t, got.LastLoginAt.Equal(at))
}
