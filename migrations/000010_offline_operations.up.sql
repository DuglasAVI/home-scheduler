CREATE TABLE offline_operations (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    operation_id uuid NOT NULL,
    fingerprint bytea NOT NULL,
    PRIMARY KEY (user_id, operation_id)
);
