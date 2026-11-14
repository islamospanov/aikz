-- Подтверждение почты. Аккаунты, заведённые до этой миграции, считаем подтверждёнными:
-- иначе у их владельцев пропадёт доступ к уже поданным карточкам и отзывам.
ALTER TABLE users ADD COLUMN email_verified_at timestamptz;
UPDATE users SET email_verified_at = created_at;

-- Одноразовые ссылки для подтверждения почты. В письме токен, здесь его sha256.
CREATE TABLE email_verifications (
    token_hash bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX email_verifications_user ON email_verifications (user_id);

-- Причина отказа, которую модератор пишет представителю. При публикации стирается.
ALTER TABLE companies ADD COLUMN moderation_note text NOT NULL DEFAULT '';
