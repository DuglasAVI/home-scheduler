CREATE TABLE shopping_categories (
    id BIGSERIAL PRIMARY KEY,
    family_id BIGINT NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 48),
    normalized TEXT NOT NULL,
    UNIQUE (family_id, normalized)
);
ALTER TABLE shopping_items ADD COLUMN category_id BIGINT REFERENCES shopping_categories(id),
    ADD CONSTRAINT shopping_single_list CHECK (category_id IS NULL OR NOT planned);
CREATE INDEX shopping_category ON shopping_items(category_id) WHERE category_id IS NOT NULL;
