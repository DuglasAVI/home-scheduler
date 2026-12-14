ALTER TABLE ai_drafts
    ADD COLUMN editor_id TEXT UNIQUE,
    ADD COLUMN bot_id BIGINT,
    ADD COLUMN preview_id BIGINT,
    ADD COLUMN issued_at TIMESTAMPTZ NOT NULL DEFAULT now();

CREATE TABLE draft_receipts (
    telegram_id BIGINT NOT NULL,
    message_id BIGINT NOT NULL,
    bot_id BIGINT NOT NULL,
    status TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_try TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (telegram_id, message_id, bot_id)
);
