-- Do not silently restore access to removed accounts.
DO $$ BEGIN IF EXISTS(SELECT 1 FROM family_members WHERE removed) THEN
 RAISE EXCEPTION 'Restore a pre-upgrade backup to preserve membership boundaries';
END IF; END $$;
DROP TABLE reminder_deliveries;
ALTER TABLE entries DROP COLUMN schedule, DROP COLUMN excluded;
ALTER TABLE member_calendars DROP COLUMN state;
ALTER TABLE family_members DROP COLUMN removed;
UPDATE entry_revisions SET action='update' WHERE action='restore';
ALTER TABLE entry_revisions DROP CONSTRAINT entry_revisions_action_check,
    ADD CHECK (action IN ('create','update','delete'));
