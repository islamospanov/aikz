-- Клики по контактам и заявка: contact — нажали на контакт (channel), form — начали
-- заполнять заявку, request — отправили её.
ALTER TABLE events DROP CONSTRAINT events_kind_check;
ALTER TABLE events ADD CONSTRAINT events_kind_check CHECK (kind IN ('view', 'search', 'contact', 'form', 'request'));
ALTER TABLE events ADD COLUMN company_id bigint REFERENCES companies ON DELETE SET NULL;
ALTER TABLE events ADD COLUMN channel text NOT NULL DEFAULT '';
CREATE INDEX events_company ON events (company_id);
