-- Metadados da prova funcional. As tabelas criptograficas da sessao sao
-- criadas e atualizadas exclusivamente pelo sqlstore do whatsmeow.
CREATE TABLE IF NOT EXISTS botuapi_session (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    device_jid TEXT NULL UNIQUE,
    webhook_url TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'created',
    last_error TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    last_connected_at INTEGER NULL
);

CREATE TABLE IF NOT EXISTS botuapi_event (
    event_id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    type TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS botuapi_event_session_created_idx
    ON botuapi_event(session_id, created_at DESC);

CREATE TABLE IF NOT EXISTS botuapi_webhook_delivery (
    event_id TEXT PRIMARY KEY,
    webhook_url TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempt_count INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL,
    last_attempt_at INTEGER NULL,
    delivered_at INTEGER NULL,
    last_error TEXT NOT NULL DEFAULT '',
    FOREIGN KEY(event_id) REFERENCES botuapi_event(event_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS botuapi_webhook_delivery_due_idx
    ON botuapi_webhook_delivery(status, next_attempt_at);
