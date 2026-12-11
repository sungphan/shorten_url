CREATE TABLE users (
    id bigserial PRIMARY KEY,
    created_at timestamptz, updated_at timestamptz, deleted_at timestamptz,
    name text NOT NULL, email text NOT NULL, password text NOT NULL,
    img_url text, is_active boolean DEFAULT false, session_version bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX idx_users_email ON users (email);
CREATE INDEX idx_users_deleted_at ON users (deleted_at);
CREATE TABLE urls (
    id bigserial PRIMARY KEY,
    created_at timestamptz, updated_at timestamptz, deleted_at timestamptz,
    long_url text NOT NULL, short_code text NOT NULL,
    user_id bigint REFERENCES users(id), click_count bigint DEFAULT 0, expires_at timestamptz
);
CREATE UNIQUE INDEX idx_urls_short_code ON urls (short_code);
CREATE INDEX idx_urls_deleted_at ON urls (deleted_at);
CREATE INDEX idx_urls_user_id ON urls (user_id);
CREATE INDEX idx_urls_expires_at ON urls (expires_at);
CREATE TABLE link_clicks_daily (
    url_id bigint NOT NULL, day date NOT NULL, count bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (url_id, day)
);
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE urls ENABLE ROW LEVEL SECURITY;
ALTER TABLE link_clicks_daily ENABLE ROW LEVEL SECURITY;
