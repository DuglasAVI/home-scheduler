CREATE TABLE homes (
    id BIGSERIAL PRIMARY KEY,
    family_id BIGINT NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    main BOOLEAN NOT NULL DEFAULT false,
    archived BOOLEAN NOT NULL DEFAULT false,
    CHECK (NOT (main AND archived))
);
CREATE UNIQUE INDEX homes_family_name ON homes(family_id, lower(name));
CREATE UNIQUE INDEX homes_primary ON homes(family_id) WHERE main;
INSERT INTO homes (family_id, name, main) SELECT id, 'Дом', true FROM families;

CREATE TABLE shopping_items (
    id BIGSERIAL PRIMARY KEY,
    home_id BIGINT NOT NULL REFERENCES homes(id) ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 160),
    planned BOOLEAN NOT NULL DEFAULT false,
    created_by BIGINT NOT NULL REFERENCES users(id),
    version BIGINT NOT NULL DEFAULT 1
);
CREATE INDEX shopping_home ON shopping_items(home_id);
