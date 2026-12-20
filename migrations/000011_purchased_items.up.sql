ALTER TABLE shopping_items
    ADD COLUMN bought_at timestamptz,
    ADD COLUMN bought_by bigint REFERENCES users(id),
    ADD CONSTRAINT shopping_buyer_time CHECK ((bought_at IS NULL) = (bought_by IS NULL));
CREATE INDEX shopping_recent ON shopping_items(home_id, planned, category_id, bought_at DESC, id DESC)
    WHERE bought_at IS NOT NULL;

ALTER TABLE ai_usage ADD COLUMN local_command boolean NOT NULL DEFAULT false;
-- Previous workers charged zero only for successful local text parsing.
UPDATE ai_usage SET local_command = true WHERE completed AND voice_seconds = 0 AND cost_micro = 0;
CREATE INDEX ai_usage_local_user ON ai_usage(telegram_id, created_at) WHERE local_command;
