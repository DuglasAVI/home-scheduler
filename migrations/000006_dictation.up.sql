CREATE TABLE dictation_codes (
    user_id bigint PRIMARY KEY,
    family_id bigint NOT NULL,
    digest bytea UNIQUE NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT now() + interval '15 minutes',
    FOREIGN KEY(family_id,user_id) REFERENCES family_members(family_id,user_id) ON DELETE CASCADE
);
CREATE TABLE dictation_links (
    id bigserial PRIMARY KEY,
    user_id bigint UNIQUE NOT NULL,
    telegram_id bigint UNIQUE NOT NULL,
    family_id bigint NOT NULL,
    FOREIGN KEY(family_id,user_id) REFERENCES family_members(family_id,user_id) ON DELETE CASCADE
);
CREATE TABLE ai_drafts (
    token text PRIMARY KEY,
    link_id bigint NOT NULL REFERENCES dictation_links ON DELETE CASCADE,
    payload jsonb NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT now() + interval '15 minutes'
);
CREATE TABLE ai_usage (
    telegram_id bigint NOT NULL,
    message_id bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    voice_seconds int NOT NULL,
    cost_micro bigint NOT NULL,
    completed boolean NOT NULL DEFAULT false,
    PRIMARY KEY (telegram_id,message_id)
);
CREATE INDEX ai_usage_time ON ai_usage(created_at);
