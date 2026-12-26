CREATE TABLE users (
    id            bigserial PRIMARY KEY,
    email         text NOT NULL UNIQUE, -- lowercase
    name          text NOT NULL,
    password_hash text NOT NULL,
    role          text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY, -- sha256 of the cookie token
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

CREATE TABLE categories (
    slug     text PRIMARY KEY,
    name     text NOT NULL,
    position int NOT NULL DEFAULT 0
);

INSERT INTO categories (slug, name, position) VALUES
    ('chatbots', 'Чат-боты и ассистенты', 1),
    ('genai', 'Генеративный ИИ и LLM', 2),
    ('automation', 'Автоматизация процессов', 3),
    ('vision', 'Компьютерное зрение', 4),
    ('speech', 'Речевые технологии', 5),
    ('analytics', 'Аналитика и прогнозы', 6),
    ('nlp', 'Обработка текстов и документов', 7),
    ('consulting', 'Консалтинг и обучение', 8);

CREATE TABLE companies (
    id           bigserial PRIMARY KEY,
    slug         text NOT NULL UNIQUE,
    name         text NOT NULL,
    tagline      text NOT NULL DEFAULT '',
    description  text NOT NULL DEFAULT '',
    city         text NOT NULL DEFAULT '',
    website      text NOT NULL DEFAULT '',
    email        text NOT NULL DEFAULT '', -- requests are sent here too
    phone        text NOT NULL DEFAULT '',
    telegram     text NOT NULL DEFAULT '',
    founded_year int,
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'published', 'rejected')),
    owner_id     bigint REFERENCES users ON DELETE SET NULL, -- company representative
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX companies_status ON companies (status);
CREATE INDEX companies_owner ON companies (owner_id);

CREATE TABLE company_categories (
    company_id    bigint NOT NULL REFERENCES companies ON DELETE CASCADE,
    category_slug text NOT NULL REFERENCES categories ON DELETE CASCADE,
    PRIMARY KEY (company_id, category_slug)
);

-- A user's request to a company. user_id is null if the request was sent without signing in.
CREATE TABLE requests (
    id         bigserial PRIMARY KEY,
    company_id bigint NOT NULL REFERENCES companies ON DELETE CASCADE,
    user_id    bigint REFERENCES users ON DELETE SET NULL,
    name       text NOT NULL,
    contact    text NOT NULL,
    message    text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX requests_company ON requests (company_id, created_at DESC);
CREATE INDEX requests_user ON requests (user_id);

-- One review per user per company. verified: the author has sent the company a request.
CREATE TABLE reviews (
    id         bigserial PRIMARY KEY,
    company_id bigint NOT NULL REFERENCES companies ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    rating     smallint NOT NULL CHECK (rating BETWEEN 1 AND 5),
    body       text NOT NULL,
    verified   boolean NOT NULL DEFAULT false,
    hidden     boolean NOT NULL DEFAULT false,
    reply      text NOT NULL DEFAULT '',
    replied_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, user_id)
);

-- A "this is my company" claim.
CREATE TABLE claims (
    id         bigserial PRIMARY KEY,
    company_id bigint NOT NULL REFERENCES companies ON DELETE CASCADE,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    comment    text NOT NULL DEFAULT '',
    status     text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, user_id)
);

-- topical: the whole feed is about AI, no topic filtering needed.
CREATE TABLE news_sources (
    id      bigserial PRIMARY KEY,
    name    text NOT NULL,
    url     text NOT NULL UNIQUE,
    topical boolean NOT NULL DEFAULT false,
    enabled boolean NOT NULL DEFAULT true
);

INSERT INTO news_sources (name, url, topical) VALUES
    ('Profit.kz', 'https://profit.kz/rss/', false),
    ('Digital Business', 'https://digitalbusiness.kz/feed/', false),
    ('ER10', 'https://er10.kz/feed/', false),
    ('Bluescreen', 'https://bluescreen.kz/feed/', false),
    ('The Tech', 'https://the-tech.kz/feed/', false),
    ('Хабр: ИИ', 'https://habr.com/ru/rss/hubs/artificial_intelligence/articles/', true),
    ('TechCrunch AI', 'https://techcrunch.com/category/artificial-intelligence/feed/', true);

-- Irrelevant articles are stored too (relevant = false) so they aren't processed again.
CREATE TABLE news (
    id           bigserial PRIMARY KEY,
    source_id    bigint NOT NULL REFERENCES news_sources ON DELETE CASCADE,
    url          text NOT NULL UNIQUE,
    title        text NOT NULL,
    summary      text NOT NULL DEFAULT '',
    published_at timestamptz NOT NULL,
    relevant     boolean NOT NULL DEFAULT true,
    hidden       boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX news_feed ON news (published_at DESC) WHERE relevant AND NOT hidden;
