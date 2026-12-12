CREATE TABLE member_calendars (
    id BIGSERIAL PRIMARY KEY,
    family_id BIGINT NOT NULL,
    owner_id BIGINT NOT NULL,
    name TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
    FOREIGN KEY (family_id, owner_id) REFERENCES family_members(family_id, user_id) ON DELETE CASCADE,
    UNIQUE (family_id, id)
);
CREATE UNIQUE INDEX member_calendar_names ON member_calendars(family_id, owner_id, lower(name));

-- NULL is the original shared calendar, including every pre-existing entry.
ALTER TABLE entries ADD COLUMN calendar_id BIGINT,
    ADD FOREIGN KEY (family_id, calendar_id) REFERENCES member_calendars(family_id, id),
    ADD COLUMN end_date DATE;
UPDATE entries SET end_date = entry_date;
ALTER TABLE entries ALTER COLUMN end_date SET NOT NULL,
    ADD CHECK (end_date >= entry_date);
CREATE INDEX entries_family_end ON entries(family_id, end_date) WHERE deleted_at IS NULL;
ALTER TABLE telegram_chats ADD COLUMN include_personal BOOLEAN NOT NULL DEFAULT false;
