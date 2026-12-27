-- Migration: 000148_external_user_profiles
-- Description: Persist external channel user profile (openid, nickname, avatar, phone)
-- bound to a tenant. The existing sessions.user_id still stores the external
-- identifier directly; this table supplements it with profile details and does
-- not rewrite existing sessions.

CREATE TABLE IF NOT EXISTS external_user_profiles (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id INTEGER NOT NULL,
    external_type VARCHAR(32) NOT NULL DEFAULT 'wechat',
    external_id VARCHAR(128) NOT NULL,
    union_id VARCHAR(128),
    nickname VARCHAR(255),
    avatar VARCHAR(500),
    phone TEXT,
    phone_verified BOOLEAN NOT NULL DEFAULT FALSE,
    last_login_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMP WITH TIME ZONE
);

-- One profile per tenant + channel + openid.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_external_user_profiles_identity') THEN
        ALTER TABLE external_user_profiles
            ADD CONSTRAINT uq_external_user_profiles_identity
            UNIQUE (tenant_id, external_type, external_id);
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_external_user_profiles_tenant ON external_user_profiles(tenant_id);
CREATE INDEX IF NOT EXISTS idx_external_user_profiles_phone
    ON external_user_profiles(tenant_id, phone) WHERE phone IS NOT NULL;

COMMENT ON TABLE external_user_profiles IS 'External channel user profiles (e.g. WeChat mini-program)';
COMMENT ON COLUMN external_user_profiles.tenant_id IS 'Tenant ID the profile belongs to';
COMMENT ON COLUMN external_user_profiles.external_type IS 'Channel source: wechat, ...';
COMMENT ON COLUMN external_user_profiles.external_id IS 'Channel openid';
COMMENT ON COLUMN external_user_profiles.union_id IS 'Open Platform unionid (nullable)';
COMMENT ON COLUMN external_user_profiles.nickname IS 'Nickname from the channel';
COMMENT ON COLUMN external_user_profiles.avatar IS 'Avatar URL';
COMMENT ON COLUMN external_user_profiles.phone IS 'Bound mobile number';
COMMENT ON COLUMN external_user_profiles.phone_verified IS 'Whether the phone was verified via channel authorization';
COMMENT ON COLUMN external_user_profiles.last_login_at IS 'Last successful login time';
