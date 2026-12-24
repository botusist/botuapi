-- Metadados da prova funcional. As tabelas criptograficas da sessao sao
-- criadas e atualizadas exclusivamente pelo sqlstore do whatsmeow.
CREATE TABLE IF NOT EXISTS botuapi_company (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS botuapi_api_token (
    id TEXT PRIMARY KEY,
    company_id TEXT NOT NULL,
    name TEXT NOT NULL,
    token_hash BLOB NOT NULL UNIQUE,
    scopes TEXT NOT NULL,
    rate_limit_per_minute INTEGER NOT NULL DEFAULT 120,
    created_at INTEGER NOT NULL,
    last_used_at INTEGER NULL,
    revoked_at INTEGER NULL,
    FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS botuapi_session (
    id TEXT PRIMARY KEY,
    company_id TEXT NOT NULL,
    name TEXT NOT NULL,
    device_jid TEXT NULL UNIQUE,
    webhook_url TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'created',
    last_error TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    last_connected_at INTEGER NULL,
    FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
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

CREATE TABLE IF NOT EXISTS botuapi_message (
    id TEXT PRIMARY KEY,
    company_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    request_hash BLOB NOT NULL,
    message_type TEXT NOT NULL,
    recipient TEXT NOT NULL,
    provider_message_id TEXT NULL,
    status TEXT NOT NULL,
    response_json TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    delivered_at INTEGER NULL,
    read_at INTEGER NULL,
    UNIQUE(company_id, idempotency_key),
    FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE,
    FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS botuapi_message_company_created_idx
    ON botuapi_message(company_id, created_at DESC);

CREATE INDEX IF NOT EXISTS botuapi_message_provider_idx
    ON botuapi_message(session_id, provider_message_id);
