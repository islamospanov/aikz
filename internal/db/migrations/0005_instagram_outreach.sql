-- Instagram компании: ник без @, в нижнем регистре.
ALTER TABLE companies ADD COLUMN instagram text NOT NULL DEFAULT '';

-- Код приглашения для компании без представителя. Администратор отправляет ссылку
-- с ним в Direct; кто откроет её с подтверждённой почтой, сразу станет представителем.
-- Пустая строка — кода нет. Код гасится, когда у карточки появляется представитель.
ALTER TABLE companies ADD COLUMN invite_token text NOT NULL DEFAULT '';

-- Когда администратор сообщил компании без почты о заявке (вручную, например в Direct).
ALTER TABLE requests ADD COLUMN relayed_at timestamptz;
CREATE INDEX requests_unrelayed ON requests (company_id) WHERE relayed_at IS NULL;
