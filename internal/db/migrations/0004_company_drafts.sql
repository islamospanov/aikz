-- Правки представителя к опубликованной карточке. До решения модератора в каталоге
-- остаётся прежняя версия, а правка лежит здесь (поля карточки и категории в JSON).
ALTER TABLE companies
    ADD COLUMN draft        jsonb,
    ADD COLUMN draft_status text CHECK (draft_status IN ('pending', 'rejected')),
    ADD COLUMN draft_note   text NOT NULL DEFAULT '', -- причина отказа в правке
    ADD COLUMN draft_at     timestamptz,              -- когда правку подали: модератор одобряет именно ту версию, что видел
    ADD CONSTRAINT companies_draft_complete CHECK ((draft IS NULL) = (draft_status IS NULL) AND (draft IS NULL) = (draft_at IS NULL));
CREATE INDEX companies_draft_pending ON companies (draft_at) WHERE draft_status = 'pending';
