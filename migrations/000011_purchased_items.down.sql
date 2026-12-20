-- Do not silently lose history or return completed purchases to active lists.
DO $$
BEGIN
    IF EXISTS (SELECT FROM shopping_items WHERE bought_at IS NOT NULL) THEN
        RAISE EXCEPTION 'Archive purchased items before rolling back migration 11';
    END IF;
END $$;
ALTER TABLE ai_usage DROP COLUMN local_command;
ALTER TABLE shopping_items DROP COLUMN bought_by, DROP COLUMN bought_at;
