-- Only linked personal messages which require asynchronous parsing.
CREATE TABLE telegram_inbox (
    update_id bigint PRIMARY KEY,
    bot_id bigint NOT NULL,
    link_id bigint NOT NULL REFERENCES dictation_links ON DELETE CASCADE,
    message_id bigint NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    available_at timestamptz NOT NULL DEFAULT now(),
    use_ai boolean NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    request jsonb,
    reply jsonb,
    draft_token text REFERENCES ai_drafts(token) ON DELETE CASCADE,
    UNIQUE (link_id, message_id),
    CHECK ((request IS NULL) <> (reply IS NULL))
);
CREATE INDEX telegram_inbox_due ON telegram_inbox(bot_id, use_ai, available_at);
