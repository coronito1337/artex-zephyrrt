# Compose overlays

The deployment entrypoints stay at the repository root, because a Compose file's
location defines the project directory — and therefore which `.env` is read, where
`./data`, `./keys` and `./skills` resolve, and which volumes and containers exist
(`zephyrrt_pgdata`). Moving them would point Compose at a new, empty database.

| Root file | Role |
|---|---|
| `docker-compose.yml` | the default stack, images built locally |
| `docker-compose.ghcr.yml` | the same stack from published images (standalone base) |
| `docker-compose.bench.yml` | the benchmark stack (standalone) |

Everything in this folder is an **overlay**: pass it as an extra `-f` after one of the
bases above. Because the base at the root sets the project directory, nothing else
changes — same `.env`, same bind mounts, same volumes.

| Overlay | Adds |
|---|---|
| `docker-compose.desktop.yml` | Docker Desktop on Windows/macOS (volumes instead of bind mounts) |
| `docker-compose.orbstack.yml` | OrbStack on macOS (volume subpaths), layered after the desktop overlay |
| `docker-compose.sandbox.yml` | the pre-0.7.1 sandbox layout, kept as a compatibility overlay |
| `docker-compose.egress.yml` | the `egress-guard` allowlist proxy (Linux, needs `NET_ADMIN`) |
| `docker-compose.ghidra.yml` | the Ghidra static-analysis sidecar |
| `docker-compose.jepa.yml` | the world-model sidecar (`artex-jepa`) |
| `docker-compose.selinux.yml` | `:z`/`:Z` labels for the shared bind mounts on enforcing hosts |

```bash
# default stack + one overlay
docker compose -f docker-compose.yml -f deploy/compose/docker-compose.sandbox.yml up -d

# published images + an overlay
docker compose -f docker-compose.ghcr.yml -f deploy/compose/docker-compose.jepa.yml up -d
```

`install.sh` and `update.sh` write the overlay they use into `.env`
(`COMPOSE_FILE=…`), so keep that setting in step if you upgrade from a release that
listed the overlays at the repository root: the optional overlays now live under
`deploy/compose/`.
