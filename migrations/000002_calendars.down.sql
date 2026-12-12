ALTER TABLE telegram_chats DROP COLUMN include_personal;
ALTER TABLE entries DROP COLUMN end_date, DROP COLUMN calendar_id;
DROP TABLE member_calendars;
