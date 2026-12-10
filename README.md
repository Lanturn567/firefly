# Firefly ✨

**A little light on who owes what.**

Firefly is a shared-expense tracker built with Go, Gin and PostgreSQL. Create groups,
split expenses across multiple payers and participants, track net balances, and
record repayments made outside the app. Firefly does not transfer money.

## Status

V1 is a **local-only alpha** with seeded development users, not authentication.
Anyone with access can choose any test user. Do not expose the server through a
public interface/tunnel or use real personal or financial data.

The implementation is on `v1/shared-expense-core`; `main` remains unchanged pending
review. See [architecture and development](docs/IMPLEMENTATION.md),
[API contract](docs/API.md), and [constraint enforcement](docs/CONSTRAINTS.md).

## Features

- Groups with owner/admin/member permissions and direct addition of seeded users.
- Multiple payers; equal splits with deterministic cent rounding or exact shares.
- Expense and repayment editing, soft deletion, and calculated per-member balances.
- Ownership transfer, member removal only when settled, and group archiving.
- Composite foreign keys, SQL functions and deferred integrity triggers.
- SERIALIZABLE writes and ETags to reject stale edits.
- Browser interface with **explicit Refresh**, no polling or live synchronization.

Positive balance means the member should receive money; negative means they owe.
Overpayments are permitted and can reverse balances. Net balances do not model
specific lender-borrower obligations. Edits have no revision history in V1.

## Requirements

- Go **1.25 or newer** (verify with `go version`).
- PostgreSQL **17 or newer**, or Docker Compose to run the provided database.
- A browser. Node.js **22** is optional and needed only for browser tests.

## Quick start: Docker database

```sh
docker compose up -d --wait
export DATABASE_URL='postgres://firefly:firefly_local@127.0.0.1:5432/firefly?sslmode=disable'
export DEV_MODE=true
go mod download
go run ./cmd/db migrate
go run ./cmd/db seed
go run ./cmd/server
```

Open **http://127.0.0.1:8080**. The server binds to loopback only. `PORT` defaults to
8080. Environment files are examples; the app does not automatically load `.env`.
`make db migrate seed run` provides the equivalent workflow on systems with Make.
Do not use `docker compose down -v` unless you intend to delete your local data.

## Windows PowerShell: native PostgreSQL

In PostgreSQL's SQL Shell (`psql`), connect as your database administrator and run:

```sql
CREATE ROLE firefly LOGIN PASSWORD 'firefly_local';
CREATE DATABASE firefly OWNER firefly;
```

Run these commands once; do not drop an existing database. The credentials below
are for a disposable local development database only. From your cloned repo:

```powershell
$env:DATABASE_URL = 'postgres://firefly:firefly_local@127.0.0.1:5432/firefly?sslmode=disable'
$env:DEV_MODE = 'true'
go mod download
go run ./cmd/db migrate
go run ./cmd/db seed
go run ./cmd/server
```

If PostgreSQL uses a different port, username or password, change `DATABASE_URL`.
Migrations are transactional and checksum-verified. Seeding is repeatable and does
not overwrite existing users or create financial records.

## Try the complete workflow

1. Select Alice, create a group, then click **Refresh data**.
2. Add Bob and Carol, refreshing after each saved change.
3. Record a $120 expense: Alice pays $90, Bob pays $30; split equally among all three.
4. Refresh: Alice is +$50, Bob -$10, Carol -$40.
5. Record Bob paying Alice $10 and Carol paying Alice $40. Refresh: all balances are zero.
6. Switch to Outsider to see that the simulated permission rules hide the group.

Saved changes do not automatically update displayed lists or balances. A banner
prompts Refresh. Another client's edits remain invisible until you refresh; stale
writes return HTTP 412 rather than silently overwriting newer data.

## Development and tests

```sh
go test ./...                 # unit tests; integration test skips without TEST_DATABASE_URL
go vet ./...
```

For integration tests, create a **disposable database whose name ends in `_test`**:

```sql
CREATE DATABASE firefly_test OWNER firefly;
```

```powershell
$env:TEST_DATABASE_URL = 'postgres://firefly:firefly_local@127.0.0.1:5432/firefly_test?sslmode=disable'
go test -count=1 ./...
```

The integration suite truncates all domain tables in that test database. It
explicitly refuses other database names. `go test -race ./...` adds Go's race
checker (Windows requires a supported C compiler for this option).

Browser tests require a running Firefly server pointed at a disposable test database:

```sh
npm ci
npx playwright install chromium
npm run test:e2e
```

CI runs unit/integration tests, `go vet`, and the Chromium workflow against
PostgreSQL 17. It tests database commit failures, role boundaries, stale writes,
archived groups, ownership transfers and inactive-balance corrections.

## Architecture

- `cmd/server`: local configuration, database pool and graceful shutdown.
- `cmd/db`: migrate/seed commands.
- `internal/app`: Gin routing, request validation, permissions and transaction orchestration.
- `migrations`: seven domain tables, SQL functions, triggers and an embedded migration runner.
- `web`: embedded Go HTML template, CSS and browser JavaScript.
- `tests`: Playwright browser smoke test.

The seven tables are `users`, `groups`, `group_memberships`, `expenses`,
`expense_payers`, `expense_shares` and `settlements`. A separate
`schema_migrations` table is migration bookkeeping. Balances are a view, not a
stored eighth domain table. All multi-step financial writes call PostgreSQL
functions inside one transaction. Only successful COMMIT produces an HTTP success.

## Roadmap

- Real accounts, secure password storage, sessions, logout and request protection.
- Expiring invitations and consent-based membership onboarding.
- Durable audit history and richer repayment workflows.
- Caching/background infrastructure only when a measured requirement justifies it.

See the repository issues for scope and acceptance criteria. The alpha release is
not a public deployment, and its pull request remains unmerged for review.
