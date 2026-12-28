-- Workspace mailboxes: Gmail and Outlook accounts connected through OAuth.
--
-- Tokens live in secure_blobs (token_ref); no token ever reaches the browser.
-- Mailboxes are separated by workspace so a Pentest task cannot read a Bounty
-- mailbox, even when the same provider account is connected to both.

CREATE TABLE IF NOT EXISTS mailboxes (
    id                  BIGSERIAL PRIMARY KEY,
    owner_user_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    workspace           TEXT NOT NULL CHECK (workspace IN ('pentest', 'bounty')),
    provider            TEXT NOT NULL CHECK (provider IN ('gmail', 'outlook')),
    provider_account_id TEXT NOT NULL,
    email_address       TEXT NOT NULL,
    label               TEXT NOT NULL DEFAULT '',
    token_ref           TEXT NOT NULL,
    scopes              TEXT[] NOT NULL DEFAULT '{}'::text[],
    capabilities        TEXT[] NOT NULL DEFAULT '{}'::text[],
    status              TEXT NOT NULL DEFAULT 'connected'
                        CHECK (status IN ('connected', 'needs_reauth')),
    last_error          TEXT NOT NULL DEFAULT '',
    last_verified_at    TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT mailboxes_token_ref_nonblank CHECK (btrim(token_ref) <> ''),
    CONSTRAINT mailboxes_email_nonblank CHECK (btrim(email_address) <> '')
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_mailboxes_account
    ON mailboxes(owner_user_id, workspace, provider, provider_account_id);
CREATE INDEX IF NOT EXISTS idx_mailboxes_owner_workspace
    ON mailboxes(owner_user_id, workspace, provider, id);

-- Project defaults are used by every task in the project that has no explicit
-- task grant. The Bounty program's hidden project uses the same table.
CREATE TABLE IF NOT EXISTS project_mailboxes (
    project_id    BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    mailbox_id    BIGINT NOT NULL REFERENCES mailboxes(id) ON DELETE CASCADE,
    owner_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    allow_send    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, mailbox_id)
);
CREATE INDEX IF NOT EXISTS idx_project_mailboxes_mailbox
    ON project_mailboxes(mailbox_id);

-- A task/run may narrow or extend the project defaults. An explicit set of
-- rows replaces the project defaults for that task.
CREATE TABLE IF NOT EXISTS task_mailboxes (
    task_id       BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    mailbox_id    BIGINT NOT NULL REFERENCES mailboxes(id) ON DELETE CASCADE,
    owner_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    allow_send    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, mailbox_id)
);
CREATE INDEX IF NOT EXISTS idx_task_mailboxes_mailbox
    ON task_mailboxes(mailbox_id);

-- Standalone chat selection. A chat with a project falls back to that project's
-- defaults when it has no explicit rows.
CREATE TABLE IF NOT EXISTS conversation_mailboxes (
    conversation_id BIGINT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    mailbox_id      BIGINT NOT NULL REFERENCES mailboxes(id) ON DELETE CASCADE,
    owner_user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    allow_send      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, mailbox_id)
);
CREATE INDEX IF NOT EXISTS idx_conversation_mailboxes_mailbox
    ON conversation_mailboxes(mailbox_id);

-- Agent-initiated sends are queued here. An operator must approve a queued
-- message before it is sent; Turbo never approves it. Operator UI sends bypass
-- this table and call the provider directly.
CREATE TABLE IF NOT EXISTS mail_outbox (
    id              BIGSERIAL PRIMARY KEY,
    mailbox_id      BIGINT NOT NULL REFERENCES mailboxes(id) ON DELETE CASCADE,
    owner_user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    task_id         BIGINT REFERENCES tasks(id) ON DELETE CASCADE,
    conversation_id BIGINT REFERENCES conversations(id) ON DELETE CASCADE,
    requested_by    TEXT NOT NULL DEFAULT '',
    to_addrs        JSONB NOT NULL DEFAULT '[]'::jsonb,
    cc_addrs        JSONB NOT NULL DEFAULT '[]'::jsonb,
    bcc_addrs       JSONB NOT NULL DEFAULT '[]'::jsonb,
    subject         TEXT NOT NULL DEFAULT '',
    body            TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'approved', 'denied', 'sent', 'failed')),
    error           TEXT NOT NULL DEFAULT '',
    provider_message_id TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at      TIMESTAMPTZ,
    sent_at         TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_mail_outbox_owner_status
    ON mail_outbox(owner_user_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mail_outbox_mailbox
    ON mail_outbox(mailbox_id, created_at DESC);
