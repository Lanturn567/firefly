# Firefly V1 REST contract

Prefix: `/api/v1`. Use `X-Dev-User-ID` to select one seeded user. This is a local test
facility, **not authentication**. IDs are lowercase UUIDs. Alice ends in `000001`,
Bob `000002`, Carol `000003`, Outsider `000004` (see `/dev/users` for full values).

| Path | Methods | Purpose |
|---|---|---|
| /dev/users | GET | Seeded user selector; no actor required |
| /users/me | GET | Current development actor |
| /groups | GET, POST | Actor's groups; create group and owner |
| /groups/{g} | GET, PATCH | Read, rename, archive/unarchive |
| /groups/{g}/members | GET, POST | List memberships; add/reactivate seeded user |
| /groups/{g}/members/{u} | PATCH, DELETE | Change role; deactivate membership |
| /groups/{g}/ownership | PUT | Transfer ownership to active member |
| /groups/{g}/expenses | GET, POST | List/create expenses and embedded allocations |
| /groups/{g}/expenses/{e} | GET, PATCH, DELETE | Read/edit/soft-delete expense |
| /groups/{g}/settlements | GET, POST | List/create recorded repayments |
| /groups/{g}/settlements/{s} | GET, PATCH, DELETE | Read/edit/soft-delete repayment |
| /groups/{g}/balances | GET | Calculated balances including inactive members |

JSON requests only, maximum 1 MiB. Unknown/null fields are rejected. Collections
return `{data, limit, offset}`; limit defaults to 50 and is capped at 100. Financial
lists use occurred_at descending plus id; member/balance lists use user_id. Payer
and share arrays are embedded subresources, updated together through the expense.

### Create an expense

```json
{
  "description": "Dinner",
  "amount_minor": 12000,
  "occurred_at": "2026-12-10T12:00:00Z",
  "payers": [
    {"user_id": "00000000-0000-0000-0000-000000000001", "amount_minor": 9000},
    {"user_id": "00000000-0000-0000-0000-000000000002", "amount_minor": 3000}
  ],
  "split_mode": "equal",
  "participants": [
    "00000000-0000-0000-0000-000000000001",
    "00000000-0000-0000-0000-000000000002",
    "00000000-0000-0000-0000-000000000003"
  ]
}
```

For exact splits, replace split_mode/participants with `shares`, using the same
allocation shape as payers. Equal splits allocate leftover cents by sorted user ID.
Every allocation is positive; total cents must be at least the participant count.
Amounts are integer SGD cents, capped at 9,000,000,000,000 per record; arrays have
1–100 distinct members. Balances are returned as decimal **strings** of cents to
avoid JavaScript precision loss on aggregated totals.

PATCH changes supplied fields; a supplied allocation array replaces that entire
array. Equal-split PATCH requires both amount_minor and participants. Currency,
creator and identifiers cannot be edited. Required timestamps are RFC3339.

Other bodies:

- Create group: `{"name":"Trip"}`.
- Rename/archive: `{"name":"Weekend"}` or `{"archived":true}`; unarchive separately.
- Add member / transfer ownership: `{"user_id":"..."}`.
- Change role: `{"role":"admin"}` or `{"role":"member"}`; never set owner here.
- Repayment: `{"from_user_id":"...","to_user_id":"...","amount_minor":1000,"occurred_at":"..."}`.

### Preconditions and responses

GET single resources returns `ETag: "<version>"`. PATCH/DELETE and ownership PUT
require the same value in `If-Match`. Membership versions appear in the members
list; ownership uses the group's ETag. Parent versions advance when allocations or
memberships change. A version can increase more than once per request.

- 200: retrieved/updated; 201 + Location: created; 204: deleted/deactivated.
- 400: malformed JSON/IDs/development actor; 403: forbidden action or browser origin.
- 404: missing resource or concealed group access; 405 + Allow: unsupported method.
- 409: state conflict; 412: stale version; 415: unsupported content type.
- 422: invalid domain data; 428: missing If-Match; 500: unexpected internal failure.

Errors use `application/problem+json`. No raw SQL errors are returned. Repeated
DELETE does not affect balances twice (a previously deleted financial record is
404). POST is not retry-deduplicated: after an uncertain network outcome, refresh
and inspect existing records before submitting again.

### Permission rules

All active members can read the group and create expenses. Creator or admin/owner
can edit/delete a financial record. Repayment creation requires being its sender,
receiver or an admin/owner. Admins/owners can add members and rename a group. Only
owners change roles, transfer ownership or archive/unarchive. Members can leave;
admins remove ordinary members; owners remove nonowners. Departing members must
have zero balance and the owner must transfer ownership first.

Authorization and If-Match are checked inside a SERIALIZABLE write transaction.
Up to three attempts retry serialization/deadlock failures with the same original
precondition. Database integrity triggers remain authoritative at COMMIT. Go does
not report success merely because a SQL function returned successfully.
