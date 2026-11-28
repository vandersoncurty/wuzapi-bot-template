-- Permission roles (Discord style)
-- Roles group permissions users can have multiple roles and permissions sum up
-- The bot administrator (BOT_ADMIN_ID) always bypasses every role check

CREATE TABLE IF NOT EXISTS permission_roles (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS permission_role_members (
    role_id  TEXT NOT NULL,
    user_jid TEXT NOT NULL,
    PRIMARY KEY (role_id, user_jid)
);

CREATE TABLE IF NOT EXISTS permission_role_rules (
    role_id TEXT NOT NULL,
    action  TEXT NOT NULL,
    allowed INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (role_id, action)
);
