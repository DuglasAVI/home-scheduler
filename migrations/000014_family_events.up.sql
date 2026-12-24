-- Only a family ID and a fixed scope cross the listener connection.
-- The old shopping channel remains compatible with existing clients.
CREATE FUNCTION notify_family_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE family bigint;
BEGIN
    IF TG_TABLE_NAME = 'families' THEN
        family := COALESCE(NEW.id, OLD.id);
    ELSE
        family := COALESCE(NEW.family_id, OLD.family_id);
    END IF;
    PERFORM pg_notify('family_changed', family::text || ':' || TG_ARGV[0]);
    RETURN NULL;
END $$;

CREATE TRIGGER entries_changed AFTER INSERT OR UPDATE OR DELETE ON entries
    FOR EACH ROW EXECUTE FUNCTION notify_family_change('entries');
CREATE TRIGGER calendars_changed AFTER INSERT OR UPDATE OR DELETE ON member_calendars
    FOR EACH ROW EXECUTE FUNCTION notify_family_change('calendars');
CREATE TRIGGER members_changed AFTER INSERT OR UPDATE OR DELETE ON family_members
    FOR EACH ROW EXECUTE FUNCTION notify_family_change('family');
CREATE TRIGGER family_changed AFTER UPDATE OR DELETE ON families
    FOR EACH ROW EXECUTE FUNCTION notify_family_change('family');
