CREATE TABLE users (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 display_name text NOT NULL CHECK (length(btrim(display_name)) BETWEEN 1 AND 120),
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE groups (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
 currency text NOT NULL DEFAULT 'SGD' CHECK (currency = 'SGD'),
 archived_at timestamptz,
 version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE group_memberships (
 group_id uuid NOT NULL REFERENCES groups(id) ON DELETE RESTRICT,
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 role text NOT NULL DEFAULT 'member' CHECK (role IN ('owner','admin','member')),
 status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
 version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
 joined_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(group_id,user_id), CHECK (role <> 'owner' OR status = 'active')
);
CREATE UNIQUE INDEX one_active_owner ON group_memberships(group_id) WHERE role = 'owner' AND status = 'active';
CREATE INDEX memberships_by_user ON group_memberships(user_id,group_id);
CREATE TABLE expenses (
 group_id uuid NOT NULL REFERENCES groups(id) ON DELETE RESTRICT,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 created_by_user_id uuid NOT NULL,
 description text NOT NULL CHECK (length(btrim(description)) BETWEEN 1 AND 500),
 amount_minor bigint NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 9000000000000),
 occurred_at timestamptz NOT NULL, deleted_at timestamptz,
 version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(group_id,id),
 FOREIGN KEY(group_id,created_by_user_id) REFERENCES group_memberships(group_id,user_id) ON DELETE RESTRICT
);
CREATE TABLE expense_payers (
 group_id uuid NOT NULL, expense_id uuid NOT NULL, user_id uuid NOT NULL,
 paid_minor bigint NOT NULL CHECK (paid_minor > 0 AND paid_minor <= 9000000000000),
 PRIMARY KEY(group_id,expense_id,user_id),
 FOREIGN KEY(group_id,expense_id) REFERENCES expenses(group_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(group_id,user_id) REFERENCES group_memberships(group_id,user_id) ON DELETE RESTRICT
);
CREATE TABLE expense_shares (
 group_id uuid NOT NULL, expense_id uuid NOT NULL, user_id uuid NOT NULL,
 owed_minor bigint NOT NULL CHECK (owed_minor > 0 AND owed_minor <= 9000000000000),
 PRIMARY KEY(group_id,expense_id,user_id),
 FOREIGN KEY(group_id,expense_id) REFERENCES expenses(group_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(group_id,user_id) REFERENCES group_memberships(group_id,user_id) ON DELETE RESTRICT
);
CREATE TABLE settlements (
 group_id uuid NOT NULL REFERENCES groups(id) ON DELETE RESTRICT,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 from_user_id uuid NOT NULL, to_user_id uuid NOT NULL, created_by_user_id uuid NOT NULL,
 amount_minor bigint NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 9000000000000),
 occurred_at timestamptz NOT NULL, deleted_at timestamptz,
 version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(group_id,id), CHECK (from_user_id <> to_user_id),
 FOREIGN KEY(group_id,from_user_id) REFERENCES group_memberships(group_id,user_id) ON DELETE RESTRICT,
 FOREIGN KEY(group_id,to_user_id) REFERENCES group_memberships(group_id,user_id) ON DELETE RESTRICT,
 FOREIGN KEY(group_id,created_by_user_id) REFERENCES group_memberships(group_id,user_id) ON DELETE RESTRICT
);
CREATE INDEX expenses_feed ON expenses(group_id,occurred_at DESC,id) WHERE deleted_at IS NULL;
CREATE INDEX settlements_feed ON settlements(group_id,occurred_at DESC,id) WHERE deleted_at IS NULL;
CREATE INDEX payer_member ON expense_payers(group_id,user_id);
CREATE INDEX share_member ON expense_shares(group_id,user_id);
CREATE INDEX settlement_sender ON settlements(group_id,from_user_id);
CREATE INDEX settlement_receiver ON settlements(group_id,to_user_id);
-- UNION ALL avoids multiplication caused by joining independent allocation sets.
CREATE VIEW member_balances AS
SELECT m.group_id,m.user_id,coalesce(sum(moves.amount),0)::numeric AS balance_minor
FROM group_memberships m LEFT JOIN (
 SELECT p.group_id,p.user_id,p.paid_minor::numeric amount FROM expense_payers p JOIN expenses e ON (e.group_id,e.id)=(p.group_id,p.expense_id) WHERE e.deleted_at IS NULL
 UNION ALL
 SELECT s.group_id,s.user_id,-s.owed_minor::numeric FROM expense_shares s JOIN expenses e ON (e.group_id,e.id)=(s.group_id,s.expense_id) WHERE e.deleted_at IS NULL
 UNION ALL
 SELECT group_id,from_user_id,amount_minor::numeric FROM settlements WHERE deleted_at IS NULL
 UNION ALL
 SELECT group_id,to_user_id,-amount_minor::numeric FROM settlements WHERE deleted_at IS NULL
) moves ON (moves.group_id,moves.user_id)=(m.group_id,m.user_id)
GROUP BY m.group_id,m.user_id;
