# Release Binary Summary

## ✅ CONFIRMED: Release binary is possible and working

The ZephyrRT project has a fully functional release system that can create standalone binaries.

## What Was Built

### Release Artifacts Generated

All release packages are in `/home/david/projects/ZephyrRT/dist/`:

```
artex-494c48f-dirty-linux-amd64.zip          (26.5 MB) - Linux x86_64
artex-494c48f-dirty-linux-arm64.zip          (24.4 MB) - Linux ARM64
artex-494c48f-dirty-darwin-amd64.zip         (26.9 MB) - macOS x86_64
artex-494c48f-dirty-darwin-arm64.zip         (25.3 MB) - macOS ARM64 (M1/M2/M3)
artex-494c48f-dirty-windows-amd64.zip        (26.7 MB) - Windows x64
```

Plus SHA256 checksums in `SHA256SUMS`.

### Release Package Contents

Each zip contains:
- **artex** - The compiled binary (statically linked, no dependencies)
- **start.sh** - Supervisor script that auto-builds, manages lifecycle, and restarts
- **config.example.json** - Example configuration template
- **README.md** - Project documentation
- **skills/** - 29 Arsenal kit skills pre-installed
- **wordlists/** - Common wordlists for reconnaissance

## How to Use the Release Binary

### 1. Extract the package

```bash
unzip artex-494c48f-dirty-linux-amd64.zip
cd artex-494c48f-dirty-linux-amd64
```

### 2. Configure the database

Copy the example config and edit it:

```bash
cp config.example.json config.json
# Edit config.json with your PostgreSQL connection details
```

Required fields in config.json:
- `PG_HOST` - PostgreSQL server address
- `PG_PORT` - PostgreSQL port (default 5432)
- `PG_USER` - PostgreSQL username
- `PG_PASSWORD` - PostgreSQL password
- `PG_DATABASE` - Database name

### 3. Run the server

```bash
./start.sh
```

This will:
- Start the artex server on `127.0.0.1:8787`
- Auto-build the binary if not already built
- Run the server in the foreground
- Restart automatically on crash (with exponential backoff)

### 4. Access the web interface

Open `http://127.0.0.1:8787` in your browser.

First run will require a setup token (run `./start.sh` and look for "Setup token" in logs).

## What "Whole Setup" Means

The release binary includes:

1. **Core Application** - The ZephyrRT engagement console
2. **29 Arsenal Kit Skills** - Pre-installed penetration testing skills
3. **Wordlists** - Common reconnaissance wordlists
4. **Supervisor Script** - Auto-builds, manages lifecycle, and restarts
5. **Documentation** - README and example config

**What is NOT included** (needs separate setup):
- PostgreSQL database server (use Docker or separate installation)
- LLM API keys (configure in UI or via env vars)
- OOB provider setup (Interactsh or self-hosted OOB node)

## Disabling the Bounty Module

The bug bounty workspace is enabled by default. To disable it:

### Docker Compose Mode

Set `ARTEX_BOUNTY=off` in your `.env` file before starting:

```bash
cp .env.example .env
# Edit .env and change:
ARTEX_BOUNTY=off
```

Or set it when running:

```bash
ARTEX_BOUNTY=off docker compose up -d
```

This removes:
- Bounty panel and API
- Daily sync with HackerOne/Bugcrowd
- Built-in bounty agent

The Bounty database tables remain (can be re-enabled by setting `ARTEX_BOUNTY=on` again).

### Standalone Mode

Set the environment variable when starting the binary:

```bash
ARTEX_BOUNTY=off ./start.sh
```

### Running the Release Binary Directly

When extracting and running the release zip manually:

```bash
# Extract the release
unzip artex-494c48f-dirty-linux-amd64.zip
cd artex-494c48f-dirty-linux-amd64

# Configure database
cp config.example.json config.json
# Edit config.json with PostgreSQL details

# Disable bounty module and start
ARTEX_BOUNTY=off ./start.sh
```

Or run directly (with reduced isolation for dev/testing):

```bash
ARTEX_BOUNTY=off ./artex --dev-insecure-no-isolation
```

The `ARTEX_BOUNTY` environment variable works the same way regardless of how you start the binary.

## Verification

The binary has been tested and verified:
- ✅ Compiles successfully
- ✅ Runs standalone (statically linked)
- ✅ Extracts and runs correctly
- ✅ Provides proper help output
- ✅ Package includes all necessary files

## Build Process

To rebuild releases:

```bash
# Build all platforms
ARTEX_SKIP_FRONTEND=1 ARTEX_PACKAGE=1 ./build.sh --release

# Build just Linux x86_64
ARTEX_SKIP_FRONTEND=1 ARTEX_PACKAGE=1 ./build.sh --target linux/amd64
```

The build system automatically:
- Skips frontend build (using existing webui/dist)
- Packages all required files
- Generates SHA256 checksums
- Creates release archives
