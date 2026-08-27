# Build Artifact Repository and Dependency Resolution Service

A Go HTTP service for internal CI/CD pipelines: an artifact repository with
semantic versioning, sha256 integrity verification, dependency declaration,
idempotent uploads, audit logging, and topological dependency resolution.

All endpoints listen on port **8080** (configurable via `PORT`).

## Features

- `GET /healthz` — health check (depends on PostgreSQL ping)
- `GET /healthz/details` — DB status + runtime metrics JSON
- `GET /metrics` — Prometheus text exposition
- `POST /artifacts` — upload a binary package (multipart: `name`, `version`,
  `sha256`, `file`, optional `dependencies` JSON)
- `POST /artifacts/{name}/{version}/chunks` — start a chunked (resumable) upload
- `PUT /artifacts/{name}/{version}/chunks/{index}` — upload one chunk
- `POST /artifacts/{name}/{version}/complete` — reassemble, verify, persist
- `GET /artifacts/{name}/{version}/download` — download bytes with `X-SHA256`,
  supports HTTP `Range` requests for resumable downloads
- `HEAD /artifacts/{name}/{version}/download` — metadata without body
- `GET /artifacts/{name}/versions` — semver-sorted version list
- `GET /artifacts/{name}` — name-level metadata (latest version + list)
- `GET /artifacts` — storage directory index
- `GET /audit` — paginated audit trail listing
- `POST /resolve` — resolve a set of components into a safe topological order,
  detecting dependency cycles (409) and version conflicts (422); dependency
  versions may be exact semver or version ranges (`^1.2.0`, `~1.2.3`,
  `>=1.0.0 <2.0.0`, `1.x`)

Version-range dependencies select the highest available version satisfying the
constraint. A background retention task (configurable via `RETENTION_INTERVAL`)
prunes old versions while protecting referenced artifacts.

## Requirements

- Go 1.22+
- PostgreSQL 12+

## Configuration

| Env var             | Default                                                              | Description                      |
|---------------------|----------------------------------------------------------------------|----------------------------------|
| `PORT`              | `8080`                                                               | HTTP listen port                 |
| `DATABASE_URL`      | `postgres://artifact:artifact@localhost:5432/artifact?sslmode=disable` | PostgreSQL DSN             |
| `STORAGE_DIR`       | `./data`                                                             | Blob storage directory           |
| `MAX_UPLOAD_MB`     | `64`                                                                 | Max upload body size (MiB)       |
| `RETENTION_INTERVAL`| `24h`                                                                | Retention sweep interval         |

## Run locally

```bash
go build -o server ./cmd/server
DATABASE_URL='postgres://artifact:artifact@localhost:5432/artifact?sslmode=disable' ./server
```

## Run with Docker

```bash
docker compose up --build
```

The image is multi-architecture (linux/amd64 and linux/arm64) and exposes 8080:

```bash
docker build --platform linux/arm64 -t artifactrepo .
docker run -p 18080:8080 -e DATABASE_URL=... artifactrepo
```

## Tests

```bash
go test -count=1 ./...
```

## Smoke test

```bash
# requires docker (for the throwaway PostgreSQL container) and go
scripts/smoke_test.sh
```

## Modules

```
cmd/server          entrypoint, config wiring, graceful shutdown
internal/config     environment configuration
internal/httpapi    routing and HTTP handlers
internal/artifact   upload, chunked upload, download, version-list domain service
internal/resolve    topological sort, cycle & conflict detection, range resolution
internal/semver     SemVer 2.0.0 parsing, comparison, version ranges
internal/digest     sha256 helpers
internal/store      PostgreSQL repository, transactions, migrations
internal/audit      audit log writing
internal/storage    filesystem blob storage + object-store abstraction
internal/retention  artifact retention policy and background cleanup
internal/uploadlock per-name+version concurrent upload lock
internal/metrics    Prometheus metrics registry
internal/httpx      unified error mapping and JSON output
```
