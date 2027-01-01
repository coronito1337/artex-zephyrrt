-- ngrok as an OOB/reverse-shell node kind.
--
-- An ngrok node is an artex-oob node whose public reachability comes from an
-- ngrok agent: the panel hosts artex-oob on loopback and the ngrok agent
-- forwards a public hostname/port to it. The panel discovers the public URL
-- from the ngrok agent's local API and stores it in capabilities
-- (public_host, public_url, tcp_host, tcp_port, inspect_url).
--
-- Two credentials, both sealed at rest:
--   auth_sealed               the panel-generated artex-oob admin bearer token
--   ngrok_authtoken_sealed    the operator's ngrok login credential
-- A node with no ngrok authtoken still serves HTTP locally (loopback) but has
-- no public endpoint; reverse shells need the public TCP tunnel, so they stay
-- locked until the operator logs in.
ALTER TABLE oob_nodes DROP CONSTRAINT IF EXISTS oob_nodes_kind_check;
ALTER TABLE oob_nodes ADD CONSTRAINT oob_nodes_kind_check
    CHECK (kind IN ('artex_node', 'interactsh', 'ngrok'));

-- Transport details for panel-managed nodes: the loopback ports the panel
-- binds (oob admin/http/tcp) and the ngrok inspect API port.
ALTER TABLE oob_nodes ADD COLUMN IF NOT EXISTS managed BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE oob_nodes ADD COLUMN IF NOT EXISTS transport JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE oob_nodes ADD COLUMN IF NOT EXISTS ngrok_authtoken_sealed TEXT;
