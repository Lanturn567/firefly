# V1 implementation checkpoints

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

The cloud workspace cannot access the user's Desktop. Direct Git transport and
package-download hosts are blocked, so GitHub's connector publishes the branch.
Local Go/PostgreSQL execution is unavailable; CI is the executable verification route.
Do not interpret static inspection as a passing build or integration test.
