-- Автоперевод карточек. source — отпечаток текста, с которого переводили: если компания
-- поправила описание, старый перевод не показывается, пока не готов новый.
CREATE TABLE company_translations (
    company_id  bigint NOT NULL REFERENCES companies ON DELETE CASCADE,
    lang        text NOT NULL CHECK (lang IN ('ru', 'kk', 'en', 'th', 'zh')),
    source      text NOT NULL,
    tagline     text NOT NULL,
    description text NOT NULL,
    PRIMARY KEY (company_id, lang)
);
-- С какого текста карточка уже переведена и на каком языке он написан ('' — не из языков сайта).
ALTER TABLE companies
    ADD COLUMN translated_source text NOT NULL DEFAULT '',
    ADD COLUMN text_lang         text NOT NULL DEFAULT '';
