-- Contact clicks and requests: contact is a click on a contact (channel), form means the visitor
-- started filling in a request, request means they sent it.
ALTER TABLE events DROP CONSTRAINT events_kind_check;
ALTER TABLE events ADD CONSTRAINT events_kind_check CHECK (kind IN ('view', 'search', 'contact', 'form', 'request'));
ALTER TABLE events ADD COLUMN company_id bigint REFERENCES companies ON DELETE SET NULL;
ALTER TABLE events ADD COLUMN channel text NOT NULL DEFAULT '';
CREATE INDEX events_company ON events (company_id);
