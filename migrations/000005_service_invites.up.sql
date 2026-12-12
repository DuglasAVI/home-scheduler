CREATE TABLE service_invites (
    token_hash bytea PRIMARY KEY,
    created_by bigint REFERENCES users(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '24 hours')
);
-- Only one manually issued bootstrap code can exist at a time.
CREATE UNIQUE INDEX service_invites_bootstrap ON service_invites ((1)) WHERE created_by IS NULL;
