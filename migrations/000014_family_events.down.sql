DROP TRIGGER family_changed ON families;
DROP TRIGGER members_changed ON family_members;
DROP TRIGGER calendars_changed ON member_calendars;
DROP TRIGGER entries_changed ON entries;
DROP FUNCTION notify_family_change();
