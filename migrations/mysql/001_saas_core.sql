CREATE TABLE IF NOT EXISTS botuapi_company (
    id VARCHAR(40) PRIMARY KEY,
    name VARCHAR(160) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX botuapi_company_status_idx(status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_api_token (
    id VARCHAR(40) PRIMARY KEY,
    company_id VARCHAR(40) NOT NULL,
    name VARCHAR(160) NOT NULL,
    token_hash BINARY(32) NOT NULL UNIQUE,
    scopes TEXT NOT NULL,
    rate_limit_per_minute INT NOT NULL DEFAULT 120,
    created_at BIGINT NOT NULL,
    last_used_at BIGINT NULL,
    revoked_at BIGINT NULL,
    INDEX botuapi_api_token_company_idx(company_id),
    CONSTRAINT botuapi_api_token_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_user (
    id VARCHAR(40) PRIMARY KEY,
    company_id VARCHAR(40) NOT NULL,
    name VARCHAR(160) NOT NULL,
    email VARCHAR(254) NOT NULL UNIQUE,
    password_hash VARBINARY(255) NOT NULL,
    role VARCHAR(24) NOT NULL DEFAULT 'owner',
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    INDEX botuapi_user_company_idx(company_id),
    CONSTRAINT botuapi_user_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_web_session (
    id VARCHAR(40) PRIMARY KEY,
    user_id VARCHAR(40) NOT NULL,
    token_hash BINARY(32) NOT NULL UNIQUE,
    expires_at BIGINT NOT NULL,
    created_at BIGINT NOT NULL,
    last_seen_at BIGINT NOT NULL,
    INDEX botuapi_web_session_expires_idx(expires_at),
    CONSTRAINT botuapi_web_session_user_fk FOREIGN KEY(user_id) REFERENCES botuapi_user(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_session (
    id VARCHAR(40) PRIMARY KEY,
    company_id VARCHAR(40) NOT NULL,
    name VARCHAR(160) NOT NULL,
    device_jid VARCHAR(191) NULL UNIQUE,
    webhook_url TEXT NOT NULL,
    state VARCHAR(40) NOT NULL DEFAULT 'created',
    last_error TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    last_connected_at BIGINT NULL,
    INDEX botuapi_session_company_created_idx(company_id, created_at),
    CONSTRAINT botuapi_session_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_event (
    event_id VARCHAR(40) PRIMARY KEY,
    session_id VARCHAR(40) NOT NULL,
    type VARCHAR(80) NOT NULL,
    payload_json JSON NOT NULL,
    created_at BIGINT NOT NULL,
    INDEX botuapi_event_session_created_idx(session_id, created_at DESC),
    CONSTRAINT botuapi_event_session_fk FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_webhook_delivery (
    event_id VARCHAR(40) PRIMARY KEY,
    webhook_url TEXT NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    attempt_count INT NOT NULL DEFAULT 0,
    next_attempt_at BIGINT NOT NULL,
    last_attempt_at BIGINT NULL,
    delivered_at BIGINT NULL,
    last_error TEXT NOT NULL,
    INDEX botuapi_webhook_delivery_due_idx(status, next_attempt_at),
    CONSTRAINT botuapi_webhook_event_fk FOREIGN KEY(event_id) REFERENCES botuapi_event(event_id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_message (
    id VARCHAR(40) PRIMARY KEY,
    company_id VARCHAR(40) NOT NULL,
    session_id VARCHAR(40) NOT NULL,
    idempotency_key VARCHAR(191) NOT NULL,
    request_hash BINARY(32) NOT NULL,
    message_type VARCHAR(40) NOT NULL,
    recipient VARCHAR(32) NOT NULL,
    provider_message_id VARCHAR(191) NULL,
    status VARCHAR(32) NOT NULL,
    response_json JSON NULL,
    last_error TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    delivered_at BIGINT NULL,
    read_at BIGINT NULL,
    UNIQUE KEY botuapi_message_idempotency_uq(company_id, idempotency_key),
    INDEX botuapi_message_company_created_idx(company_id, created_at DESC),
    INDEX botuapi_message_provider_idx(session_id, provider_message_id),
    CONSTRAINT botuapi_message_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE,
    CONSTRAINT botuapi_message_session_fk FOREIGN KEY(session_id) REFERENCES botuapi_session(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_plan (
    id VARCHAR(40) PRIMARY KEY, name VARCHAR(120) NOT NULL, max_sessions INT NOT NULL,
    messages_per_month BIGINT NOT NULL, media_bytes_per_month BIGINT NOT NULL, created_at BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_subscription (
    company_id VARCHAR(40) PRIMARY KEY, plan_id VARCHAR(40) NOT NULL, status VARCHAR(24) NOT NULL,
    current_period_start BIGINT NOT NULL, current_period_end BIGINT NOT NULL, updated_at BIGINT NOT NULL,
    CONSTRAINT botuapi_subscription_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE,
    CONSTRAINT botuapi_subscription_plan_fk FOREIGN KEY(plan_id) REFERENCES botuapi_plan(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_usage (
    company_id VARCHAR(40) NOT NULL, period_start BIGINT NOT NULL, message_count BIGINT NOT NULL DEFAULT 0,
    media_bytes BIGINT NOT NULL DEFAULT 0, updated_at BIGINT NOT NULL, PRIMARY KEY(company_id, period_start),
    CONSTRAINT botuapi_usage_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS botuapi_audit_log (
    id VARCHAR(40) PRIMARY KEY, company_id VARCHAR(40) NOT NULL, token_id VARCHAR(40) NOT NULL,
    action VARCHAR(80) NOT NULL, resource VARCHAR(255) NOT NULL, status_code INT NOT NULL,
    remote_addr VARCHAR(255) NOT NULL, user_agent VARCHAR(500) NOT NULL, created_at BIGINT NOT NULL,
    INDEX botuapi_audit_company_created_idx(company_id, created_at DESC),
    CONSTRAINT botuapi_audit_company_fk FOREIGN KEY(company_id) REFERENCES botuapi_company(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
