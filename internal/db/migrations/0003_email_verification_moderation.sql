-- Email verification. Accounts created before this migration count as verified:
-- otherwise their owners would lose access to profiles and reviews they already submitted.
ALTER TABLE users ADD COLUMN email_verified_at timestamptz;
UPDATE users SET email_verified_at = created_at;

-- One-time email verification links. The email has the token, this table has its sha256.
CREATE TABLE email_verifications (
    token_hash bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX email_verifications_user ON email_verifications (user_id);

-- Rejection reason the moderator writes to the representative. Cleared on publication.
ALTER TABLE companies ADD COLUMN moderation_note text NOT NULL DEFAULT '';
