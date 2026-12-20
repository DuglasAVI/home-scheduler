DO $$
BEGIN
    IF EXISTS (SELECT FROM telegram_inbox) THEN
        RAISE EXCEPTION 'Drain the Telegram inbox before rolling back';
    END IF;
END $$;
DROP TABLE telegram_inbox;
