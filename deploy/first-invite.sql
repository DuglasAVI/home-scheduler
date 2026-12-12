BEGIN;
LOCK TABLE service_invites IN EXCLUSIVE MODE;
DELETE FROM service_invites WHERE created_by IS NULL;
WITH seed AS MATERIALIZED (
    SELECT replace(gen_random_uuid()::text, '-', '') AS code
    WHERE NOT EXISTS (SELECT FROM users)
), issued AS (
    INSERT INTO service_invites(token_hash)
    SELECT sha256(convert_to(code, 'UTF8')) FROM seed RETURNING token_hash
)
SELECT code FROM seed, issued;
COMMIT;
