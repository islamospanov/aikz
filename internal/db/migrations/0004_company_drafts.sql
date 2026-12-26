-- A representative's edits to a published profile. Until the moderator decides, the catalog
-- keeps the previous version and the edit is stored here (profile fields and categories as JSON).
ALTER TABLE companies
    ADD COLUMN draft        jsonb,
    ADD COLUMN draft_status text CHECK (draft_status IN ('pending', 'rejected')),
    ADD COLUMN draft_note   text NOT NULL DEFAULT '', -- why the edit was rejected
    ADD COLUMN draft_at     timestamptz,              -- when the edit was submitted: the moderator approves exactly the version they saw
    ADD CONSTRAINT companies_draft_complete CHECK ((draft IS NULL) = (draft_status IS NULL) AND (draft IS NULL) = (draft_at IS NULL));
CREATE INDEX companies_draft_pending ON companies (draft_at) WHERE draft_status = 'pending';
