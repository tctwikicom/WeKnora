package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// ExternalUserProfileRepository persists external-channel profiles. Every
// method is scoped by tenant, channel type and openid; no method can reach
// another user's row.
type ExternalUserProfileRepository interface {
	// GetByIdentity loads the profile for one identity, returning (nil, nil)
	// when no row matches.
	GetByIdentity(ctx context.Context, tenantID uint64, externalType, externalID string) (*types.ExternalUserProfile, error)
	// Create inserts a new profile row.
	Create(ctx context.Context, profile *types.ExternalUserProfile) error
	// Update applies the mutable profile fields of an existing row.
	Update(ctx context.Context, profile *types.ExternalUserProfile) error
	// TouchLogin records the last successful login time.
	TouchLogin(ctx context.Context, tenantID uint64, externalType, externalID string, at time.Time) error
}
