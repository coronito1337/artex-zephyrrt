# Release Binary Prerequisites - Clarified

## ❌ You are correct to question this - Docker IS needed for actual usage

Your intuition is right. While the **binary itself** can run standalone, the **sandbox/agent execution** requires Docker.

## How ZephyrRT Actually Executes Tools

### Architecture Overview

```
┌─────────────────────────────────────────────────────────────┐
│  artex (the release binary)                                 │
│  - Web server on :8787                                      │
│  - Manages database connections                             │
│  - Provides HTTP API and UI                                 │
│  - Receives agent tasks                                     │
└──────────────────────┬──────────────────────────────────────┘
                       │
                       │ Spawns agent workloads
                       │
                       ▼
┌─────────────────────────────────────────────────────────────┐
│  artex-runner (Docker-based sandbox)                        │
│  - Runs in containerized environment                        │
│  - Creates per-task containers                              │
│  - Executes tools with isolation                            │
│  - Runs artex-worker images per task                        │
└─────────────────────────────────────────────────────────────┘
```

### Two Execution Paths

#### 1. **Default Mode (Docker Required)**
When `ARTEX_SANDBOX=required` (default in production):

```bash
# The artex binary starts the runner service
docker compose build artex artex-runner
docker compose up -d

# Agent tasks run inside containerized sandboxes
# Each task gets:
#   - artex-runner container (sandbox orchestrator)
#   - artex-worker container (per-task executor)
#   - artex-egress-proxy (traffic filtering)
```

**Requirements:**
- ✅ Docker Engine 24+ with Compose v2
- ✅ Docker buildx plugin
- ✅ `artex-runner` container for sandbox orchestration
- ✅ `artex-worker` and `artex-egress-proxy` images (built per-task)

#### 2. **Standalone Mode (Limited Functionality)**
When running the release binary without Docker:

```bash
./artex --dev-insecure-no-isolation
```

**Limitations:**
- ⚠️ Agent isolation self-test fails (security risk)
- ⚠️ Cannot run agent workloads that need containers
- ⚠️ Bash/tools execute as unprivileged user but lack full isolation
- ⚠️ Workers (artex-worker) cannot be instantiated
- ⚠️ Egress proxy cannot enforce network policies
- ⚠️ Agent tasks that spawn containers will fail

## Prerequisites Matrix

| Component | Docker Mode | Standalone Mode | Description |
|-----------|-------------|-----------------|-------------|
| **Docker Engine** | ✅ Required | ❌ Not needed | Container runtime |
| **artex-runner** | ✅ Required | ❌ Not available | Sandbox orchestrator |
| **artex-worker** | ✅ Required (per-task) | ❌ Not available | Per-task executor |
| **artex-egress-proxy** | ✅ Required | ❌ Not available | Traffic filtering |
| **PostgreSQL** | ✅ Required | ✅ Required | Database |
| **Go 1.26+** | ⚠️ Build time only | ⚠️ Build time only | Compile binary |
| **Node.js 22** | ⚠️ Build time only | ⚠️ Build time only | Build frontend |

## What the Release Binary Actually Includes

The release zip contains:

✅ **artex** - The main application server  
✅ **start.sh** - Supervisor script  
✅ **skills/** - 29 Arsenal kit skills (pre-installed)  
✅ **config.example.json** - Database configuration template  
✅ **wordlists/** - Common reconnaissance wordlists  
❌ **artex-runner** - NOT included (must be Docker)  
❌ **artex-worker** - NOT included (must be Docker)  
❌ **artex-egress-proxy** - NOT included (must be Docker)  

## The Misleading Documentation

The INSTALL.md section on "Prebuilt binary or source build" says:

> **Prebuilt binary or source build** | Go 1.26, Node 22, an existing PostgreSQL, Linux started as root

This is **only for the standalone/development mode** where you disable isolation. It does **not** mean you can run full production workloads without Docker.

The documentation should clarify:
- **Standalone mode**: Development/testing only, no agent isolation
- **Docker mode**: Full production functionality, required for actual pentest workloads

## Bottom Line

**For production use with full agent functionality, you absolutely need Docker.**

The release binary is useful for:
- Development/testing
- Running the web UI and database management
- Using chat and orchestration tools

The release binary is **NOT sufficient** for:
- Running autonomous agent tasks
- Executing pentest tools in isolation
- Running worker containers
- Proper egress filtering

## Disabling the Bounty Module

The bug bounty workspace is enabled by default. To disable it:

### Docker Compose Mode

Set `ARTEX_BOUNTY=off` in your `.env` file:

```bash
cp .env.example .env
# Edit .env and change:
# ARTEX_BOUNTY=on
ARTEX_BOUNTY=off
```

This removes:
- Bounty panel and API
- Daily sync with HackerOne/Bugcrowd
- Built-in bounty agent

The Bounty tables stay in the database (can be re-enabled later).

### Standalone Mode

Set the environment variable when starting the binary:

```bash
ARTEX_BOUNTY=off ./artex
```

## Recommended Setup

**Easiest option** - Use Docker Compose:

```bash
git clone https://github.com/coronito1337/artex-zephyrrt.git
cd artex-zephyrrt
cp .env.example .env
# Set POSTGRES_PASSWORD and ARTEX_RUNNER_TOKEN
docker compose build artex artex-runner
docker compose --profile build-only build artex-worker artex-egress-proxy
docker compose up -d
```

**Standalone option** - Only for development:

```bash
# Build the release
./build.sh

# Run with reduced isolation
./artex --dev-insecure-no-isolation
```
