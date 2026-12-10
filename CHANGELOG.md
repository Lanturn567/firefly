# Changelog

## v0.1.0-alpha.1 - 2026-12-10

First local-only Firefly alpha.

### Added

- Go/Gin server with embedded browser UI, explicit refresh and seeded identities.
- PostgreSQL composite-key schema, repeatable migrations and derived balances.
- SQL functions and deferred triggers for multi-step financial operations.
- Group roles, membership lifecycle, ownership transfer and archive/unarchive.
- Multiple payers, deterministic equal splits, exact shares and external repayments.
- ETag preconditions, serializable retries and group-scoped permission checks.
- Database/API integration tests, race checks and a Chromium smoke workflow.
- Windows and Docker setup instructions, API contract and constraint documentation.

### Limitations

No authentication, invitations, audit history, payment processing, real-time sync,
or POST idempotency keys. Use only local test data; this is not a public deployment.
