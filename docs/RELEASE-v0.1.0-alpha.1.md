# Firefly v0.1.0-alpha.1

First local-only implementation of shared expenses with Go, Gin and PostgreSQL.

## Included

- Seven composite-key domain tables, migrations and seeded development users.
- SQL functions, deferred financial constraints and version-aware REST endpoints.
- Group roles, multiple payers, equal/exact splits, repayments and net balances.
- Browser dashboard with explicit refresh and role-aware controls.
- Database/API tests and a Chromium workflow in CI.

## Scope and limitations

This is an alpha for local test data, not a public deployment. No authentication,
invitations, immutable audit history, payment processing or real-time sync exists.
Anyone with local access can select another seeded identity. Do not expose the
server publicly. Financial changes use soft deletion but edits overwrite history.
No POST idempotency keys: inspect state after a lost response before resubmitting.

## Install

Check out tag `v0.1.0-alpha.1` or branch `v1/shared-expense-core`; follow README for
Go 1.25+ and PostgreSQL 17+ setup. The pull request is intentionally left unmerged.

## Rollback

The release introduces the initial schema; there is no destructive down migration.
Back up a database before applying later migrations. To experiment with another
version, use a separate disposable database rather than deleting existing data.
