# ZephyrRT engagement console — fresh deployment

This is the ZephyrRT fork of ARTEX used for engagement work: company-filtered projects,
project-scoped engagement data, OOB callbacks, task-owned reverse shells,
loot inventory and USD costs.

## Requirements

- Docker + Docker Compose
- Go (only if you want the self-hosted OOB node / reverse-shell listener)
- Python 3.9+ (only for the optional Arsenal kit sync)

## 1. Clone and configure

```bash
git clone https://github.com/coronito1337/artex-zephyrrt.git
cd artex-zephyrrt
cp .env.example .env
```

Set at least:

```dotenv
POSTGRES_PASSWORD=<strong random value>
ARTEX_RUNNER_TOKEN=<strong random value>
```

`ARTEX_RUNNER_TOKEN` must be non-empty; the panel and the sandbox runner share it.
Optionally set an LLM key now, or configure it later in the UI.

## 2. Build and start

```bash
docker compose build artex artex-runner
docker compose --profile build-only build artex-worker artex-egress-proxy
docker compose up -d
```

Get the first-run setup token:

```bash
docker compose logs artex | grep "Setup token"
```

Open `http://127.0.0.1:8787` and complete the admin setup.

## 3. OOB testing (default: Interactsh)

**System → OOB → Default OOB & reverse shell**:

- Default OOB provider: **Interactsh**
- Set the Interactsh server URL, callback domain and token
- Enable it, save, and test

Interactsh handles HTTP/DNS OOB callbacks. It does not accept raw TCP reverse
shells.

### Optional self-hosted OOB node / reverse-shell listener

Build and run the node on a host the target can reach:

```bash
export ARTEX_OOB_TOKEN="$(openssl rand -hex 24)"
./deploy/artex-oob-local.sh
```

The script uses:

- admin API: `172.17.0.1:8797` (reachable from the panel over the host gateway)
- data: `./oob-node-data`
- base domain: `oob.local`
- public host: `127.0.0.1` (change this to the target-reachable address)

Register it in **System → OOB** with the admin API URL and token, then add an
interactive TCP listener (for example port `4444`, mode `raw_tcp`).
A task’s **Reverse shells** tab then provisions a task-owned probe; the stager
sends `OOB1:<token>` and the session auto-binds to the task.

For a custom external listener, set **Reverse-shell endpoint → Custom host:port**
in **System → OOB**. ZephyrRT will show the callback address to the task but cannot
auto-attribute or attach a console to a listener it does not host.

## 4. Projects, companies and scope

- A **Company** groups pentests for filtering. The sidebar **Switch company**
  filters the Projects page and other views.
- A **Project** is one pentest and the isolation boundary.
- **Scope is per project**: URLs/IPs/domains/credentials/OOB/findings are not
  shared between projects, even under the same company.
- A project can be created with a company, or left unassigned.

## 5. Arsenal kit

The 29 Arsenal kit skills are already in `skills/`. Attribution is in
`THIRD_PARTY_NOTICES.arsenal-kit.md`.

To sync the kit’s custom tools, MCP presets and intercept rules into a fresh
database:

```bash
git clone https://github.com/JoasASantos/artex-arsenal-kit.git /tmp/artex-arsenal-kit
cd /tmp/artex-arsenal-kit
export ARTEX_URL=http://127.0.0.1:8787
export ARTEX_TOKEN='<operator JWT>'
python3 scripts/artex_kit.py sync-tools
python3 scripts/artex_kit.py sync-mcp
python3 scripts/artex_kit.py sync-rules
python3 scripts/artex_kit.py sync-visibility --agents worker,pentest,mainagent,retester
```

## 6. Fresh reset

To wipe engagement data while keeping the admin, settings, LLM profiles,
tools/MCP, skills and OOB node registration, use the application/API or a
database reset. A complete wipe is:

```bash
docker compose down
docker compose down -v          # removes the PostgreSQL volume
rm -rf data/tasks data/spill data/traffic data/evidence data/transcripts
docker compose up -d
```

`down -v` removes all database configuration too; re-run the setup token flow.

## Security

- Never commit `.env`, `keys/`, `bin/`, `data/`, `backups/`, `web/out/` or
  `server/webui/dist/`; they are git-ignored.
- Keep the OOB admin token, Interactsh token and LLM keys out of Git.
- The project scope is not company-wide; do not expect a rule added to one
  pentest to appear in another.
