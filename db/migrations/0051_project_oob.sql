-- OOB control plane + reverse-shell session metadata + 7-day retention tables.

CREATE TABLE IF NOT EXISTS oob_nodes (
    id             BIGSERIAL PRIMARY KEY,
    name           TEXT NOT NULL UNIQUE,
    kind           TEXT NOT NULL DEFAULT 'artex_node' CHECK (kind IN ('artex_node', 'interactsh')),
    api_url        TEXT NOT NULL,
    base_domain    TEXT NOT NULL,
    auth_sealed    TEXT,
    capabilities   JSONB NOT NULL DEFAULT '{}'::jsonb,
    status         TEXT NOT NULL DEFAULT 'unknown' CHECK (status IN ('unknown','online','offline','degraded')),
    sync_cursor    TEXT NOT NULL DEFAULT '',
    session_cursor TEXT NOT NULL DEFAULT '',
    is_default     BOOLEAN NOT NULL DEFAULT FALSE,
    last_poll_at   TIMESTAMPTZ,
    last_seen_at   TIMESTAMPTZ,
    last_error     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS oob_node_listeners (
    id            BIGSERIAL PRIMARY KEY,
    node_id       BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE CASCADE,
    port          INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    transport     TEXT NOT NULL CHECK (transport IN ('tcp', 'udp')),
    mode          TEXT NOT NULL CHECK (mode IN ('auto','http','https','dns','smtp','smtps','ldap','ldaps','tls','raw_tcp','raw_udp')),
    tls           BOOLEAN NOT NULL DEFAULT FALSE,
    enabled       BOOLEAN NOT NULL DEFAULT TRUE,
    interactive   BOOLEAN NOT NULL DEFAULT FALSE,
    record_input  BOOLEAN NOT NULL DEFAULT FALSE,
    max_sessions  INTEGER NOT NULL DEFAULT 16 CHECK (max_sessions BETWEEN 1 AND 256),
    idle_timeout_s INTEGER NOT NULL DEFAULT 900 CHECK (idle_timeout_s BETWEEN 30 AND 86400),
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','listening','error','disabled')),
    status_detail TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (node_id, port, transport),
    CONSTRAINT ck_oob_listeners_interactive
        CHECK (NOT interactive OR (transport = 'tcp' AND mode IN ('raw_tcp', 'tls')))
);

CREATE TABLE IF NOT EXISTS oob_endpoints (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    node_id     BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE RESTRICT,
    name        TEXT NOT NULL,
    subdomain   TEXT,
    domain      TEXT NOT NULL UNIQUE,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('pending','active','disabled')),
    settings    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    verified_at TIMESTAMPTZ,
    UNIQUE (project_id, name),
    UNIQUE (node_id, subdomain),
    UNIQUE (id, project_id)
);

CREATE TABLE IF NOT EXISTS oob_probes (
    id                UUID PRIMARY KEY,
    project_id        BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    endpoint_id       BIGINT NOT NULL REFERENCES oob_endpoints(id) ON DELETE CASCADE,
    task_id           BIGINT,
    intent_id         BIGINT,
    label             TEXT NOT NULL DEFAULT 'probe',
    payload_class     TEXT NOT NULL DEFAULT '',
    target            TEXT NOT NULL DEFAULT '',
    param             TEXT NOT NULL DEFAULT '',
    note              TEXT NOT NULL DEFAULT '',
    token_hash        BYTEA NOT NULL UNIQUE,
    token_sealed      TEXT,
    callback_domain   TEXT NOT NULL,
    callback_services JSONB NOT NULL DEFAULT '[]'::jsonb,
    origin_exchange_id TEXT,
    origin_host       TEXT,
    origin_method     TEXT,
    origin_template   TEXT,
    origin_ambiguous  BOOLEAN NOT NULL DEFAULT FALSE,
    status            TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','closed','expired')),
    expires_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_interaction_at TIMESTAMPTZ,
    UNIQUE (id, project_id),
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_oob_probes_task    ON oob_probes(task_id, status);
CREATE INDEX IF NOT EXISTS idx_oob_probes_project ON oob_probes(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS oob_interactions (
    id               BIGSERIAL PRIMARY KEY,
    project_id       BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    probe_id         UUID NOT NULL REFERENCES oob_probes(id) ON DELETE CASCADE,
    endpoint_id      BIGINT NOT NULL REFERENCES oob_endpoints(id) ON DELETE RESTRICT,
    node_id          BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE RESTRICT,
    node_event_id    TEXT NOT NULL,
    interaction_kind TEXT NOT NULL DEFAULT 'callback' CHECK (interaction_kind IN ('callback','shell_session')),
    protocol         TEXT NOT NULL CHECK (protocol IN ('dns','http','https','smtp','smtps','ldap','ldaps','tcp','tls','udp','raw')),
    attribution      TEXT NOT NULL DEFAULT 'token' CHECK (attribution IN ('token','sni','dns_ip_time','operator_claim')),
    observed_at      TIMESTAMPTZ NOT NULL,
    received_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    remote_addr      INET,
    remote_pseudonym TEXT,
    remote_port      INTEGER,
    server_name      TEXT,
    query_name       TEXT,
    qtype            TEXT,
    method           TEXT,
    path             TEXT,
    status_code      INTEGER,
    mail_from        TEXT,
    rcpt_to          TEXT[],
    headers          JSONB NOT NULL DEFAULT '{}'::jsonb,
    body_sha256      BYTEA,
    body_size        INTEGER,
    body_ref         TEXT,
    summary          TEXT NOT NULL DEFAULT '',
    dedupe_key       TEXT,
    expires_at       TIMESTAMPTZ NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (node_id, node_event_id)
);
CREATE INDEX IF NOT EXISTS idx_oob_interactions_probe_time   ON oob_interactions(probe_id, observed_at DESC);
CREATE INDEX IF NOT EXISTS idx_oob_interactions_project_time ON oob_interactions(project_id, observed_at DESC);
CREATE INDEX IF NOT EXISTS idx_oob_interactions_expires      ON oob_interactions(expires_at);
CREATE INDEX IF NOT EXISTS idx_oob_interactions_remote_time  ON oob_interactions(node_id, remote_addr, observed_at)
    WHERE remote_addr IS NOT NULL;

CREATE TABLE IF NOT EXISTS oob_shell_sessions (
    id                UUID PRIMARY KEY,
    node_id           BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE RESTRICT,
    project_id        BIGINT REFERENCES projects(id) ON DELETE CASCADE,
    probe_id          UUID,
    task_id           BIGINT,
    endpoint_id       BIGINT,
    listener_id       BIGINT REFERENCES oob_node_listeners(id) ON DELETE SET NULL,
    listener_port     INTEGER NOT NULL CHECK (listener_port BETWEEN 1 AND 65535),
    transport         TEXT NOT NULL CHECK (transport IN ('tcp','tls')),
    interaction_id    BIGINT UNIQUE REFERENCES oob_interactions(id) ON DELETE CASCADE,
    attribution       TEXT NOT NULL DEFAULT 'unattributed'
                      CHECK (attribution IN ('unattributed','token','sni','dns_ip_time','operator_claim')),
    attribution_note  TEXT NOT NULL DEFAULT '',
    state             TEXT NOT NULL DEFAULT 'live'
                      CHECK (state IN ('live','detached','closed','killed','expired','lost')),
    remote_addr       INET,
    remote_pseudonym  TEXT,
    remote_port       INTEGER,
    client_hint       TEXT NOT NULL DEFAULT '',
    started_at        TIMESTAMPTZ NOT NULL,
    last_activity_at  TIMESTAMPTZ NOT NULL,
    ended_at          TIMESTAMPTZ,
    bytes_in          BIGINT NOT NULL DEFAULT 0,
    bytes_out         BIGINT NOT NULL DEFAULT 0,
    transcript_state  TEXT NOT NULL DEFAULT 'pending'
                      CHECK (transcript_state IN ('pending','available','truncated','expired','purged')),
    transcript_sha256 BYTEA,
    transcript_ref    TEXT,
    transcript_size   BIGINT,
    recorded_input    BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at        TIMESTAMPTZ NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (probe_id, project_id) REFERENCES oob_probes(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (endpoint_id, project_id) REFERENCES oob_endpoints(id, project_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_oob_shell_sessions_project ON oob_shell_sessions(project_id, started_at DESC)
    WHERE project_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_oob_shell_sessions_probe   ON oob_shell_sessions(probe_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_oob_shell_sessions_live    ON oob_shell_sessions(node_id, state)
    WHERE state IN ('live', 'detached');
CREATE INDEX IF NOT EXISTS idx_oob_shell_sessions_expires ON oob_shell_sessions(expires_at);

CREATE TABLE IF NOT EXISTS oob_outbox (
    id             BIGSERIAL PRIMARY KEY,
    interaction_id BIGINT NOT NULL UNIQUE REFERENCES oob_interactions(id) ON DELETE CASCADE,
    project_id     BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    task_id        BIGINT,
    intent_id      BIGINT,
    state          TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','delivering','delivered','dead')),
    attempts       INTEGER NOT NULL DEFAULT 0,
    available_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at   TIMESTAMPTZ,
    last_error     TEXT
);
CREATE INDEX IF NOT EXISTS idx_oob_outbox_pending ON oob_outbox(state, available_at) WHERE state = 'pending';

CREATE TABLE IF NOT EXISTS finding_oob_bindings (
    finding_id     BIGINT NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    interaction_id BIGINT NOT NULL REFERENCES oob_interactions(id) ON DELETE RESTRICT,
    role           TEXT NOT NULL DEFAULT 'proof' CHECK (role IN ('proof','control')),
    note           TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (finding_id, interaction_id, role)
);
