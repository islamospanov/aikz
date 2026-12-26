-- Machine translation of profiles. source is a fingerprint of the translated text: if the company
-- edits its description, the old translation is hidden until the new one is ready.
CREATE TABLE company_translations (
    company_id  bigint NOT NULL REFERENCES companies ON DELETE CASCADE,
    lang        text NOT NULL CHECK (lang IN ('ru', 'kk', 'en', 'th', 'zh')),
    source      text NOT NULL,
    tagline     text NOT NULL,
    description text NOT NULL,
    PRIMARY KEY (company_id, lang)
);
-- Which text the profile is already translated from and its language ('' if not one of the site languages).
ALTER TABLE companies
    ADD COLUMN translated_source text NOT NULL DEFAULT '',
    ADD COLUMN text_lang         text NOT NULL DEFAULT '';
