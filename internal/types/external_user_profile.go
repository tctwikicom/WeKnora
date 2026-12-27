package types

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

const (
	// ExternalTypeWechat is the WeChat mini-program channel source.
	ExternalTypeWechat = "wechat"
)

var (
	// ErrExternalProfileNotFound means no profile matches the caller's identity.
	ErrExternalProfileNotFound = errors.New("external user profile not found")
	// ErrExternalProfileConflict means the identity already holds a profile row.
	ErrExternalProfileConflict = errors.New("external user profile already exists")
)

// ExternalUserProfile persists channel-visible profile details for an external
// (non-account) user bound to a tenant. Identity is
// (tenant_id, external_type, external_id); ExternalID is the channel openid.
// Phone is AES-256-GCM sealed and must never be serialized back to a client.
type ExternalUserProfile struct {
	ID            string         `json:"id"            gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64         `json:"-"             gorm:"not null;index"`
	ExternalType  string         `json:"external_type" gorm:"type:varchar(32);not null;default:'wechat'"`
	ExternalID    string         `json:"-"             gorm:"type:varchar(128);not null"`
	UnionID       string         `json:"union_id,omitempty"  gorm:"type:varchar(128)"`
	Nickname      string         `json:"nickname"       gorm:"type:varchar(255)"`
	Avatar        string         `json:"avatar"         gorm:"type:varchar(500)"`
	Phone         string         `json:"-"              gorm:"type:text"`
	PhoneVerified bool           `json:"phone_verified" gorm:"not null;default:false"`
	LastLoginAt   *time.Time     `json:"last_login_at,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	DeletedAt     gorm.DeletedAt `json:"-"              gorm:"index"`
}

// TableName pins the table name.
func (ExternalUserProfile) TableName() string { return "external_user_profiles" }
