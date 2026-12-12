ALTER TABLE entries ADD COLUMN schedule JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN excluded TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE member_calendars ADD COLUMN state TEXT NOT NULL DEFAULT 'active'
    CHECK (state IN ('active','archived','deleted'));
ALTER TABLE family_members ADD COLUMN removed BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE entry_revisions DROP CONSTRAINT entry_revisions_action_check,
    ADD CHECK (action IN ('create','update','delete','restore'));

CREATE TABLE reminder_deliveries (
    chat_row_id BIGINT NOT NULL REFERENCES telegram_chats(id) ON DELETE CASCADE,
    entry_id BIGINT NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
    due_at TIMESTAMPTZ NOT NULL,
    retry_at TIMESTAMPTZ,
    attempts INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (chat_row_id,entry_id,due_at)
);
