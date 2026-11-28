-- Initial schema for the WhatsApp bot template.
-- SQLite is the single source of truth for settings, permissions and AI memory.

CREATE TABLE IF NOT EXISTS settings (
    scope      TEXT NOT NULL CHECK (scope IN ('bot', 'chat')),
    scope_id   TEXT NOT NULL DEFAULT '',
    key        TEXT NOT NULL,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (scope, scope_id, key)
);

CREATE TABLE IF NOT EXISTS access_policies (
    scope       TEXT NOT NULL CHECK (scope IN ('dm', 'chat')),
    scope_id    TEXT NOT NULL DEFAULT '',
    allow_mode  TEXT NOT NULL CHECK (allow_mode IN ('all', 'admin', 'users', 'none')),
    allow_users TEXT NOT NULL DEFAULT '[]',
    deny_mode   TEXT NOT NULL CHECK (deny_mode IN ('all', 'users', 'none')),
    deny_users  TEXT NOT NULL DEFAULT '[]',
    updated_by  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    PRIMARY KEY (scope, scope_id)
);

CREATE TABLE IF NOT EXISTS chats (
    jid           TEXT PRIMARY KEY,
    is_group      INTEGER NOT NULL DEFAULT 0,
    push_name     TEXT NOT NULL DEFAULT '',
    title         TEXT NOT NULL DEFAULT '',
    first_seen_at TEXT NOT NULL,
    last_seen_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ai_messages (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_jid      TEXT NOT NULL,
    sender_jid    TEXT NOT NULL,
    sender_name   TEXT NOT NULL DEFAULT '',
    wa_message_id TEXT NOT NULL DEFAULT '',
    role          TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    content       TEXT NOT NULL,
    created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ai_messages_chat ON ai_messages(chat_jid, id DESC);

CREATE TABLE IF NOT EXISTS memory_docs (
    scope       TEXT NOT NULL CHECK (scope IN ('chat', 'dm')),
    scope_id    TEXT NOT NULL,
    personality TEXT NOT NULL DEFAULT '',
    updated_at  TEXT NOT NULL,
    PRIMARY KEY (scope, scope_id)
);

CREATE TABLE IF NOT EXISTS memory_facts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    scope      TEXT NOT NULL CHECK (scope IN ('chat', 'participant', 'dm')),
    scope_id   TEXT NOT NULL,
    fact       TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE (scope, scope_id, fact)
);

CREATE INDEX IF NOT EXISTS idx_memory_facts_scope ON memory_facts(scope, scope_id, id);

CREATE TABLE IF NOT EXISTS processed_events (
    key         TEXT PRIMARY KEY,
    received_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_processed_events_at ON processed_events(received_at);

CREATE TABLE IF NOT EXISTS audit_log (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    actor      TEXT NOT NULL DEFAULT '',
    action     TEXT NOT NULL,
    target     TEXT NOT NULL DEFAULT '',
    details    TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_log_at ON audit_log(created_at);
