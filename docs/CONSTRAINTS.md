# Database integrity map

| Rule | Enforcement |
|---|---|
| Required columns | NOT NULL except archived_at/deleted_at |
| Unique identity | Composite primary keys (no redundant UNIQUE(id)) |
| Parent existence / same group | Composite foreign keys with RESTRICT |
| Valid roles/status/currency/amounts/text | CHECK constraints; amount cap 9e12 cents |
| At most one active owner | Partial unique index |
| Exactly one owner at commit | Deferred final_state trigger on group/membership writes |
| At least one payer/share; both totals equal expense | Deferred final_state on header and allocation writes |
| Active posting participants | domain_guard before financial writes |
| Inactive members remain settled | Deferred final_state on all group-domain mutations |
| Archived group read-only | domain_guard; unarchive is separate from other edits |
| Immutable IDs/provenance | domain_guard |
| Historical records retained | domain_guard rejects physical deletion; use soft delete |
| Versions advance | domain_guard plus parent_version on allocation/membership changes |
| Cross-request consistency | SERIALIZABLE required by domain_guard; bounded Go retries |
| Who can act | Go authorization; triggers are not authentication |
| Stale client writes | If-Match checked within the write transaction |

Final-state checks intentionally scan the affected group for clarity in V1. They are
not an optimized ledger implementation. Trigger functions are SECURITY INVOKER;
application credentials must not be distributed to users. Superusers can disable
triggers; administrative access is outside the application's protection boundary.

Ownership transfer demotes the old owner before promoting the new one, within one
transaction: the unique index is immediate, the exactly-one check is deferred.

Soft deletion retains allocations. Editing a repayment after a member leaves is
rejected if it would reopen that inactive member's balance. Reactivate the member
before making such a correction. SQL functions must not catch-and-ignore integrity
exceptions or commit internally.
