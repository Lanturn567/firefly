# V1 architecture and development

1. Bootstrap Go/Gin, local PostgreSQL and CI.
2. Seven-table composite-key schema, migration runner and seeded identities.
3. Declarative constraints and deferred integrity triggers.
4. PostgreSQL functions for group, expense and settlement operations.
5. REST API: simulated identity, authorization, serializable transactions and ETags.
6. Browser workflow with explicit refresh (no polling/live updates).
7. Database/API/browser verification and local setup documentation.

V1 is local-only: no credentials, invitations or audit history. An owner/admin adds
seeded members. Use `(group_id,user_id)` membership keys and `(group_id,id)` financial
keys. Payer/share rows use `(group_id,expense_id,user_id)` with composite foreign keys.
Money is positive integer SGD cents. PostgreSQL owns atomicity; Go starts/commits the
transaction and retries serialization failures. SQL functions group multi-statement
operations; triggers enforce final stored-data invariants at commit.

## Review and release tracking

Firefly issue #1 tracks database/functions/integrity, #2 tracks REST/permissions,
and #3 tracks browser verification and the alpha release. Issues #4 and #5 retain
the deliberately deferred authentication, invitations and audit work.

Final-state SQL checks share one group-scanning function; membership/allocation triggers
advance parent versions automatically. The browser accepts dollar input but sends
integer cents. No background refresh is introduced.

## Code style

Use two-space indentation for JavaScript, HTML, CSS and JSON, and `gofmt` for Go.
Keep statements on separate lines and use blank lines between functions. Comments
should explain domain rules or non-obvious decisions.

Applied SQL migrations are immutable: the migration runner verifies their checksums.
Do not reformat or edit an existing migration; put database changes in a new migration.
