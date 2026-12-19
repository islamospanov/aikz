-- Статистика сайта: просмотры страниц и поиск по каталогу. Посещения
-- администраторов и ботов сюда не пишутся. Посетитель — пара (ip, user_agent).
CREATE TABLE events (
    id           bigserial PRIMARY KEY,
    kind         text NOT NULL CHECK (kind IN ('view', 'search')),
    at           timestamptz NOT NULL DEFAULT now(),
    ip           text NOT NULL,
    user_agent   text NOT NULL DEFAULT '',
    user_id      bigint REFERENCES users ON DELETE SET NULL,
    -- view: адрес без параметров; источник и метки есть только у первого просмотра захода
    path         text NOT NULL DEFAULT '',
    referrer     text NOT NULL DEFAULT '', -- домен
    utm_source   text NOT NULL DEFAULT '',
    utm_medium   text NOT NULL DEFAULT '',
    utm_campaign text NOT NULL DEFAULT '',
    entry        boolean NOT NULL DEFAULT false, -- первый просмотр захода
    -- search
    query        text NOT NULL DEFAULT '',
    category     text NOT NULL DEFAULT '', -- slug услуги
    city         text NOT NULL DEFAULT '',
    results      int NOT NULL DEFAULT 0
);
CREATE INDEX events_at ON events (at);
CREATE INDEX events_user ON events (user_id);
