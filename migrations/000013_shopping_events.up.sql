-- PostgreSQL dispatches notifications only after commit and coalesces
-- identical payloads from the same transaction, including Telegram lists.
CREATE FUNCTION notify_shopping() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE family bigint;
BEGIN
    IF TG_TABLE_NAME = 'shopping_items' THEN
        SELECT family_id INTO family FROM homes WHERE id = COALESCE(NEW.home_id, OLD.home_id);
    ELSE
        family := COALESCE(NEW.family_id, OLD.family_id);
    END IF;
    IF family IS NOT NULL THEN
        PERFORM pg_notify('shopping_changed', family::text);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER shopping_items_changed AFTER INSERT OR UPDATE OR DELETE ON shopping_items
    FOR EACH ROW EXECUTE FUNCTION notify_shopping();
CREATE TRIGGER homes_changed AFTER INSERT OR UPDATE OR DELETE ON homes
    FOR EACH ROW EXECUTE FUNCTION notify_shopping();
CREATE TRIGGER categories_changed AFTER INSERT OR UPDATE OR DELETE ON shopping_categories
    FOR EACH ROW EXECUTE FUNCTION notify_shopping();
