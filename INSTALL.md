# Installing the Airavata Go API

Build, configuration and first-run instructions for the Go implementation of the
Airavata API (`cmd/airavata-server`).

---

## Prerequisites

| Requirement | Version | Check using |
|---|---|---|
| **Go** | 1.25+ | `go version` |
| **PostgreSQL** | 14+ | `psql --version` |
| **Docker Engine** | 20.10+ *(optional — only to run PostgreSQL locally)* | `docker -v` |
| **Docker Compose** | 2.0+ *(optional)* | `docker compose version` |
| **Node.js** | 20.9+ *(optional — only to build the [dashboard](#dashboard))* | `node -v` |

No other tooling is needed. All Go dependencies are declared in `go.mod` and fetched
by the build.

---

## Quick start

From a clean checkout, this brings up a database and a running API:

```bash
# 1. Start PostgreSQL (listens on host port 15432)
docker compose -f dev-tools/compose/compose.yml up -d postgres

# 2. Build
gofmt -w .
go build -o bin/airavata-server ./cmd/airavata-server

# 3. Build the dashboard (optional; needs Node.js)
npm --prefix dashboard ci && npm --prefix dashboard run build

# 4. Run
./bin/airavata-server
```

The defaults in `internal/config/config.go` already match the compose file, so no
configuration is required for local development.

On startup the server creates the schema, then prints the root account token:

```
========================================
ROOT ACCOUNT TOKEN (Super Admin):
7f3c1e2a-...-9b4d
========================================
```

Copy that token — it is how you make the first authenticated call. It is regenerated
on every restart unless you pin it with `AIRAVATA_ROOT_ACCOUNT_TOKEN`.

Confirm the server is up:

```bash
curl -s localhost:9095/health
# {"status":"UP"}
```

Then open <http://localhost:9095/dashboard/> and sign in with that token.

---

## Building

```bash
go build -o bin/airavata-server ./cmd/airavata-server   # binary
go test ./...                                           # tests
go vet ./...                                            # static checks
gofmt -l .                                              # formatting (no output = clean)
```

The result is a single static binary with no runtime dependencies beyond the database.

To cross-compile for a Linux deployment host:

```bash
GOOS=linux GOARCH=amd64 go build -o bin/airavata-server-linux ./cmd/airavata-server
```

---

## Configuration

Every setting is read from the environment at startup. All of them have defaults
suitable for local development, so an unconfigured server will start against the
compose database.

### Server

| Variable | Default | Description |
|---|---|---|
| `SERVER_PORT` | `9095` | Port the HTTP API listens on. |
| `AIRAVATA_DASHBOARD_ENABLED` | `true` | Serve the [dashboard](#dashboard) under `/dashboard/`. |
| `AIRAVATA_DASHBOARD_DIR` | `dashboard/out` | The dashboard's built static export, relative to the working directory. |
| `AIRAVATA_LANDING_DIR` | *(unset)* | A directory holding your own [landing page](#landing-page), served in place of the standard one. |
| `AIRAVATA_CORS_ALLOWED_ORIGINS` | `*` | Comma-separated allowed origins. The server echoes the caller's origin rather than sending `*`, because every authenticated call carries an `Authorization` header and browsers reject the wildcard for credentialed requests. |
| `AIRAVATA_PUBLIC_URL` | `http://localhost:<SERVER_PORT>` | Where compute nodes reach this server. A job running [Linkspan](https://github.com/cyber-shuttle/linkspan) links back to its `ws(s)` form so the dashboard can open the job's Jupyter Server ([docs/notebooks.md](docs/notebooks.md)). Set it to the public `https://` URL in production. |
| `AIRAVATA_DATA_STORAGE_PATH` | `/tmp/airavata/data-storage` | The directory on this host under which each user's [Airavata data storage](docs/data-product.md#airavata-data-storage) is created, one subdirectory per user. Set it to persistent storage in production. |
| `AIRAVATA_SSH_IDLE_TIMEOUT` | `30m` | How long an authenticated SSH connection to a cluster stays open after its last use. It is reused for the same host, login and credential, so an [interactive login](docs/interactive-auth.md) is not asked again within this window. A Go duration, such as `45m` or `2h`. |

### Database

| Variable | Default | Description |
|---|---|---|
| `AIRAVATA_DB_HOST` | `localhost` | PostgreSQL host. |
| `AIRAVATA_DB_PORT` | `15432` | PostgreSQL port (the compose file maps container `5432` to host `15432`). |
| `AIRAVATA_DB_NAME` | `airavata` | Database name. |
| `AIRAVATA_DB_USER` | `airavata` | Database user. |
| `AIRAVATA_DB_PASSWORD` | `123456` | Database password. **Change this outside development.** |
| `AIRAVATA_DB_SSLMODE` | `disable` | libpq TLS mode: `disable`, `require`, `verify-ca`, `verify-full`. **Set at least `require` for anything but a loopback database.** |
| `AIRAVATA_DB_DSN` | *(built from the above)* | Full PostgreSQL connection URL. Set this to override the six variables above entirely — useful for extra TLS options or a managed database. |
| `AIRAVATA_DB_AUTO_MIGRATE` | `true` | Create/update tables from the entity model at startup. |

The assembled default DSN is:

```
postgres://airavata:123456@localhost:15432/airavata?sslmode=disable
```

Connection pooling follows the settings the Java service used for HikariCP: a maximum
of 20 open connections, 2 kept idle, and a 30-minute connection lifetime
(`internal/db/open.go`).

### Authentication — CILogon

| Variable | Default | Description |
|---|---|---|
| `CILOGON_CLIENT_ID` | *(empty)* | OAuth client id used to authenticate introspection calls and the dashboard's CILogon sign-in. |
| `CILOGON_CLIENT_SECRET` | *(empty)* | OAuth client secret. With the client id, it turns on **Sign in with CILogon** in the dashboard. |
| `CILOGON_ISSUER` | `https://cilogon.org` | OIDC issuer the dashboard's sign-in discovers its authorization and token endpoints from. |
| `CILOGON_INTROSPECTION_URI` | `https://cilogon.org/oauth2/introspect` | RFC 7662 introspection endpoint. |
| `CILOGON_USERINFO_URI` | `https://cilogon.org/oauth2/userinfo` | Profile claims endpoint. |

CILogon access tokens for standard OAuth clients are opaque strings, not JWTs, so they
cannot be verified locally against a key set. Each bearer token is validated by calling
the introspection endpoint; profile claims come from a second call to userinfo, since
introspection alone returns only a small fixed claim set.

Authorities are never read from the token. They are looked up in the `user_roles` table
by username, so a token cannot assert its own privileges.

For local development without a CILogon client, an optional Dex instance with test users
can stand in for CILogon: see [dev-tools/compose/dex](dev-tools/compose/dex/README.md).

### Authentication — root account

| Variable | Default | Description |
|---|---|---|
| `AIRAVATA_ROOT_ACCOUNT_ENABLED` | `true` | Enables the bootstrap Super Admin token. |
| `AIRAVATA_ROOT_ACCOUNT_TOKEN` | *(random UUID per start)* | Pin the token to a fixed value instead of regenerating it. |

The root account exists so a fresh deployment has a way in before an identity provider
is configured. It is intended for initial setup and testing.

> **Startup guard:** if the root account is disabled and `CILOGON_CLIENT_ID` is empty,
> there is no way to authenticate at all and every guarded endpoint would be
> permanently unreachable. The server refuses to start rather than failing later:
> `no authentication configured: enable the root account or set CILOGON_CLIENT_ID`.

### Job monitoring — email

Airavata learns that a Slurm job has started, finished or failed from the
notification emails Slurm sends. Every batch script it submits sets
`--mail-user` to `AIRAVATA_EMAIL_MONITOR_ADDRESS`, and the server reads that
mailbox over IMAP every 20 seconds. When a job's "Ended" or "Failed" mail
arrives, the completion workflow runs: outputs are staged and the process is
completed.

Without these two variables the monitor does not start (the server logs
`Failed to start email monitor`), so jobs are submitted but their completion
step never runs.

| Variable | Default | Description |
|---|---|---|
| `AIRAVATA_EMAIL_MONITOR_ADDRESS` | *(empty)* | Gmail address that Slurm notifications are sent to and the monitor reads. |
| `AIRAVATA_EMAIL_MONITOR_APP_PASSWORD` | *(empty)* | A Google [app password](https://support.google.com/accounts/answer/185833) for that account, which requires 2-Step Verification. Spaces are ignored. |

Use a mailbox dedicated to Airavata: the monitor reads every unread message in
its inbox and marks it read, whether or not it is a Slurm notification. The
mail server is fixed to Gmail (`imap.gmail.com:993`). The cluster must also be
able to send mail, which means Slurm's `MailProg` has to deliver to outside
addresses.

---

## Database setup

### With Docker

```bash
docker compose -f dev-tools/compose/compose.yml up -d postgres
```

This starts PostgreSQL 17 on host port `15432` with the database, user and password
matching the defaults above. Adminer is also available (`up -d adminer`,
`http://localhost:18080`) for browsing the schema. For a local Slurm cluster to launch
jobs against, see [dev-tools/compose/mock-slurm](dev-tools/compose/mock-slurm/README.md).

### Without Docker

Create the database and user, then point the server at it:

```sql
CREATE USER airavata WITH PASSWORD 'a-strong-password';
CREATE DATABASE airavata OWNER airavata ENCODING 'UTF8';
```

The server needs to create tables in the `public` schema of that database, which the
database owner already may:

```bash
export AIRAVATA_DB_HOST=db.internal
export AIRAVATA_DB_PORT=5432
export AIRAVATA_DB_PASSWORD='a-strong-password'
export AIRAVATA_DB_SSLMODE=require
```

### Schema management

With `AIRAVATA_DB_AUTO_MIGRATE=true` (the default) the server creates and updates
tables from the entity model on startup. Like Hibernate's `ddl-auto=update`, it only
adds tables, columns and indexes — it never drops or narrows anything, so it cannot
remove a column that is no longer mapped. This is a development convenience; the
schema is defined by the entities listed in `internal/db/migrate.go`.

For production, set `AIRAVATA_DB_AUTO_MIGRATE=false` and apply schema changes as
versioned migrations instead:

```bash
airavata-server migrate status   # what has and has not been applied
airavata-server migrate up       # apply every pending migration, in order
```

Both read the same `AIRAVATA_DB_DSN` (and related `AIRAVATA_DB_*`) variables as the
server, connect, and exit — they never start the HTTP server. Applied versions are
tracked in a `schema_migrations` table the migrator creates on first use.

Migrations live as plain `.sql` files in `internal/db/migrations/`, named
`NNNN_description.sql`. `0001_baseline.sql` is the full schema recorded from a real
`AutoMigrate` run against PostgreSQL, so a fresh production database ends up identical
to a fresh development one — a claim `internal/db/postgres_test.go` checks against a
live server rather than asserting. Add a new file with the next number for any later
schema change — there are no down migrations: like `ddl-auto`, this framework never
rewrites or drops history, so a mistake is corrected with a further migration rather
than a rollback script.

Each migration runs inside a transaction, and PostgreSQL rolls back DDL, so a file that
fails partway through leaves the schema untouched and can simply be fixed and re-run.

To exercise the two schema paths against a real server:

```bash
docker compose -f dev-tools/compose/compose.yml up -d postgres
AIRAVATA_TEST_POSTGRES_DSN='postgres://airavata:123456@localhost:15432/airavata?sslmode=disable' \
  go test ./internal/db/
```

Those tests skip without that variable, so `go test ./...` stays green on a machine
with no database.

---

## First run

The root token authenticates as the principal `root` with the `SUPER_ADMIN` authority.
That is enough to administer clusters, SSH credentials, templates and deployments right away:

```bash
TOKEN='<the token printed at startup>'

# A cluster describes the machine: the head node jobs are submitted through, and
# optionally a separate host for data movement. Who logs in, as whom, is a
# slurm-cluster-config, which any authenticated user registers for themselves.
curl -s -X POST localhost:9095/api/v1/slurm-clusters \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"clusterName":"hpc","headnodeHost":"login.hpc.example.edu","headnodePort":22}'
```

### Owning resources requires a matching `users` row

Endpoints that create *owned* resources — SSH credentials, cluster configs, data storages,
processes — resolve the caller to a user record and refuse if none exists:

```
404  No user record found for authenticated principal: <user>
```

When the root account is enabled, the server creates the `root` row on startup if it
is missing, so `root` can own resources with no manual step. A CILogon user's row is
created on their first authenticated request, filled from their CILogon profile and
**suspended**. An administrator activates it on the dashboard's Users page (or with
`POST /api/v1/users/{userId}/status`); until then the server answers the account with
`403` on everything but `GET /api/v1/users/me`.

### Granting a role requires a manual insert

Authorities are read from `user_roles`, but no endpoint writes to that table — user
registration sets a status and timestamp, and updates deliberately cannot change roles.
Promote a user directly:

```sql
INSERT INTO user_roles (user_id, role) VALUES ('cilogon:12345', 'ADMIN');
```

Valid roles are `SUPER_ADMIN`, `ADMIN` and `USER`. A user with no rows is treated as
`USER`.

CILogon subjects are normalised to `cilogon:<id>` before lookup, so that is the form
the `user_id` column must hold.

### Registering users ahead of sign-in

CILogon users are registered when they first sign in. A Super Admin can also create a
record beforehand, for example to add someone to a group before their first sign-in:

```bash
curl -s -X POST localhost:9095/api/v1/users \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"userId":"cilogon:12345","firstName":"Ada","lastName":"Lovelace","email":"ada@example.edu","authMethod":"CILOGON"}'
```

---

## Verifying the installation

```bash
go test ./...            # 99 tests covering the schema, routing, authorisation and orchestration
curl -s localhost:9095/health
curl -s -H "Authorization: Bearer $TOKEN" localhost:9095/api/v1/slurm-clusters # any signed-in caller
```

Catalogue reads — clusters, partitions, templates and deployments — need a token,
but any role will do; anonymous callers get `401`. SSH credentials and generic
credentials (`/credentials`) are stricter: a credential is private to whoever registered it.
Beyond those:

- **Writes** require `ADMIN` or `SUPER_ADMIN`, except creating SSH credentials, credentials, cluster
  configs, data storages, data products and processes, which any authenticated caller
  may do for themselves.
- **Owner-scoped reads** (`/slurm-cluster-configs/{id}`, `/users/{id}`) require
  authentication and are refused unless the caller owns the record, holds a share, or is
  an admin. `/ssh-credentials/{id}` and `/credentials/{id}` are stricter still: the owner and nobody else, admins
  included, because a credential *is* the secret material rather than something reached
  with it.
- **Unfiltered listings** of cluster configs, data storages, processes and users require
  `ADMIN`, because they expose who holds access to what.

A request with no token to a guarded endpoint returns `401`, while an authenticated
caller lacking the required role returns `403`.

> **Known gap:** reading a process by id (`GET /api/v1/processes/{id}`) or by
> deployment carries no authorisation at all, so any caller can read any process,
> including the batch section nested inside it. This is carried over from the Java service rather than introduced here, but
> it is worth knowing before exposing the API publicly.

---

## Dashboard

`dashboard/` is a Next.js web UI over this API: register SSH credentials, clusters,
cluster configs and storages; manage application templates and deployments; create,
launch and monitor processes; register, upload and download data products; and answer
interactive SSH logins (password, OTP, Duo) as they happen. Its **Notebooks** page is a
Python notebook ([jupyter-ui](https://github.com/datalayer/jupyter-ui)) whose kernel runs
in the browser on Pyodide, with an `airavata(path)` helper that calls this API as the
signed-in user, and a file browser to create, rename, upload and download notebooks and
files. Notebooks and files are kept in each browser's storage, not on the server, and the
kernel downloads Pyodide from the jsDelivr CDN when it first starts, so browsers using it
need internet access. The page can instead run notebooks on a cluster, in the Jupyter
Server of a running process whose job runs Linkspan, reached through this server over
Linkspan's link ([docs/notebooks.md](docs/notebooks.md)).

It is built as a static export and served by the API server itself under
`/dashboard/`, so it starts and stops with the server, on the same origin — there is no
Node process to run in production, and `/` redirects to it.

```bash
npm --prefix dashboard ci
npm --prefix dashboard run build     # writes dashboard/out
./bin/airavata-server                # serves it at http://localhost:9095/dashboard/
```

If the export is missing the server still starts, and `/dashboard/` answers `503` with
the command above. Run the server from the repository root, or point
`AIRAVATA_DASHBOARD_DIR` at the `out` directory.

Sign in with a bearer token — the root token printed at startup, or a CILogon access
token. To work on the dashboard with hot reload, run the API as usual and:

```bash
cd dashboard
NEXT_PUBLIC_AIRAVATA_API_URL=http://localhost:9095 npm run dev   # http://localhost:3000/dashboard/
```

### Branding

The sidebar's logo and name are configurable. At build time, set
`NEXT_PUBLIC_AIRAVATA_BRAND_NAME` and `NEXT_PUBLIC_AIRAVATA_BRAND_LOGO_URL` (a file in
`dashboard/public/`, or an `https://` URL). After a build, edit `dashboard/out/branding.json`
(or the `branding.json` in the directory `AIRAVATA_DASHBOARD_DIR` points at) and copy the logo
file beside it; the browser reads it on load, so no rebuild is needed:

```json
{ "name": "My Portal", "logoUrl": "logo.svg" }
```

Either field may be left out, and the file overrides the build-time values. With no logo
the Airavata mark is shown.

### Landing page

A signed-out visitor to `/dashboard/` is sent to the landing page at `/dashboard/landing/`,
whose sign-in link leads to `/dashboard/login/`. The dashboard ships a standard Airavata
page (`dashboard/public/landing/index.html`).

To use your own, set `AIRAVATA_LANDING_DIR` to a directory that holds it and restart the
server; the dashboard is not rebuilt. The directory can be a clone of a separate
repository:

```bash
git clone https://git.example.edu/portal/landing.git /srv/airavata/landing
AIRAVATA_LANDING_DIR=/srv/airavata/landing ./bin/airavata-server
```

The directory is served as static files and must contain:

- `index.html`, the page. Without it the server logs a warning and keeps the standard page.
- Everything the page uses (stylesheets, scripts, images), linked by relative path, such
  as `images/logo.png`.
- A sign-in link to `../login/`.

[dev-tools/cybershuttle-landing](dev-tools/cybershuttle-landing) is an example of such a
directory: `AIRAVATA_LANDING_DIR=dev-tools/cybershuttle-landing`.

---

## Production notes

- **Disable the root account** (`AIRAVATA_ROOT_ACCOUNT_ENABLED=false`) once CILogon is
  configured, and authenticate through the identity provider instead.
- **Set a real database password.** The `123456` default exists only to match the
  development compose file.
- **Narrow CORS** from `*` to the portal origins that actually need it.
- **Turn off auto-migration** (`AIRAVATA_DB_AUTO_MIGRATE=false`) and run
  `airavata-server migrate up` as a reviewed deploy step instead — see "Schema
  management" above.
- **Terminate TLS in front of the server.** It speaks plain HTTP; bearer tokens must
  not cross an untrusted network unencrypted.

---

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `connect to database: dial tcp ...: connection refused` | PostgreSQL is not running or the host/port is wrong. Check `docker compose -f dev-tools/compose/compose.yml ps`. |
| `no authentication configured` at startup | Root account disabled with no `CILOGON_CLIENT_ID`. Set one or re-enable the root account. |
| `401` with `WWW-Authenticate: Bearer error="invalid_token"` | The token was rejected by introspection, or it is a stale root token from a previous start. Restart and use the newly printed token, or pin it with `AIRAVATA_ROOT_ACCOUNT_TOKEN`. |
| `502 Unable to validate bearer token` | CILogon is unreachable. This is reported separately from `401` because it is not the caller's fault. |
| `403 Access denied` on a write | The caller authenticated but lacks `ADMIN`/`SUPER_ADMIN`. Grant the role in `user_roles`. |
| `404 No user record found for authenticated principal` | The caller has no `users` row. CILogon users get one on their first request. The `root` row is created automatically on startup. |
| `403 Your account is suspended` | The caller's account hasn't been activated. Activate it on the dashboard's Users page. |
| `409 SSH credential <id> is still presented by N record(s)` | A credential cannot be deleted while a cluster config or a data storage still presents it. Repoint or delete those first. |
| `409 Template has deployments` | A template cannot be deleted while deployments reference it. Delete the deployments first. |

---

## Layout

```
api/<domain>/          controller.go, service.go, repository.go
api/<domain>/model/    persistent entities
api/<domain>/dto/      request/response payloads and mappers
cmd/airavata-server/   entrypoint
dashboard/             Next.js web UI, served under /dashboard/
internal/auth/         bearer token introspection and authority guards
internal/config/       environment configuration
internal/db/           connection and schema migration
internal/httpx/        error, JSON and validation plumbing
internal/server/       dependency wiring and routing
```

Domains are `iam`, `credentials`, `compute`, `application`, `data` and `process`.
