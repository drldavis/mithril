# Mithril

Mithril connects completed Square payments to Meta and reports attributed revenue. This repository contains one React/Vite frontend and one Go service that serves both the frontend and the JSON API.

## Local development

Requirements: Go 1.25.11+, Node.js 24+, npm, and Docker.

1. Run `npm ci --prefix web` to install frontend dependencies.
2. Run `npm run build --prefix web` to create the initial frontend assets required by the Go server.
3. Copy `.env.example` to `.env.local`.
4. Run `make docker-up` to start PostgreSQL.
5. Run `make migrate` to create the database schema.
6. Run `make dev` to start the Go and Vite development servers together under a Worktrunk tether. You can alternatively run `make dev-api` and `make dev-web` in separate terminals without a tether.

The Vite server runs at `http://localhost:5173` and proxies `/api` and `/health` to Go on port 8080.
The Go executables and Vite load `.env.local` directly for local development. Existing process environment variables take precedence over values in that file. Docker Compose receives the same file explicitly through its Make targets.

## Worktrunk

The tracked Worktrunk configuration copies ignored local dependencies and environment files into each new worktree, assigns deterministic per-branch ports to Go, Vite, and PostgreSQL, starts PostgreSQL, and applies migrations. Removing a worktree stops its PostgreSQL container and deletes its worktree-specific database volume.

Run `wt switch --create <branch>` to create and initialize a worktree. Check the generated `.env.local` in that worktree for its server URLs and ports.

`make dev` runs both development servers under Worktrunk's tether. Worktrunk terminates their complete process trees automatically when the worktree is removed, even when removal does not run the repository's cleanup hook.

## Verification

Run `make verify` for formatting checks, static analysis, tests, production builds, and the Docker build.

## Railway

Create one web service from this repository and one PostgreSQL service. Reference the database's private `DATABASE_URL` from the web service. `railway.json` configures the Docker build, migration pre-deploy command, start command, and `/health` readiness check.

In the Railway service settings:

- link deployments to the `main` branch;
- enable **Wait for CI** so a failing GitHub Actions workflow blocks deployment;
- provide all variables documented in `.env.example` rather than committing secrets;
- keep `STATIC_DIR=/app/web/dist` and `MIGRATIONS_DIR=/app/db/migrations` from the image unless the image layout changes.

The dedicated `./migrate` binary runs in Railway's pre-deploy phase. The serving process runs only `./mithril`; ordinary restarts do not execute migrations.
