CREATE OR REPLACE FUNCTION create_group(actor uuid,title text) RETURNS uuid
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
DECLARE g uuid;
BEGIN
 INSERT INTO groups(name) VALUES(title) RETURNING id INTO g;
 INSERT INTO group_memberships(group_id,user_id,role) VALUES(g,actor,'owner');
 RETURN g;
END $$;

CREATE OR REPLACE FUNCTION add_member(g uuid,u uuid) RETURNS void
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM group_memberships WHERE group_id=g AND user_id=u AND status='active') THEN
  RAISE EXCEPTION 'Member already active' USING ERRCODE='23505',CONSTRAINT='existing_member';
 END IF;
 INSERT INTO group_memberships(group_id,user_id) VALUES(g,u)
 ON CONFLICT(group_id,user_id) DO UPDATE SET status='active',role='member';
END $$;

CREATE OR REPLACE FUNCTION transfer_ownership(g uuid,u uuid) RETURNS void
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
BEGIN
 PERFORM require_active(g,u);
 IF EXISTS(SELECT 1 FROM group_memberships WHERE group_id=g AND user_id=u AND role='owner') THEN RETURN; END IF;
 UPDATE group_memberships SET role='admin' WHERE group_id=g AND role='owner';
 UPDATE group_memberships SET role='owner' WHERE group_id=g AND user_id=u;
END $$;

CREATE OR REPLACE FUNCTION create_expense(g uuid,actor uuid,data jsonb) RETURNS uuid
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
DECLARE e uuid;
BEGIN
 INSERT INTO expenses(group_id,created_by_user_id,description,amount_minor,occurred_at)
 VALUES(g,actor,data->>'description',(data->>'amount_minor')::bigint,(data->>'occurred_at')::timestamptz) RETURNING id INTO e;
 INSERT INTO expense_payers(group_id,expense_id,user_id,paid_minor)
 SELECT g,e,(x->>'user_id')::uuid,(x->>'amount_minor')::bigint FROM jsonb_array_elements(data->'payers') x;
 INSERT INTO expense_shares(group_id,expense_id,user_id,owed_minor)
 SELECT g,e,(x->>'user_id')::uuid,(x->>'amount_minor')::bigint FROM jsonb_array_elements(data->'shares') x;
 RETURN e;
END $$;

CREATE OR REPLACE FUNCTION edit_expense(g uuid,e uuid,data jsonb) RETURNS void
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
BEGIN
 UPDATE expenses SET
 description=CASE WHEN data?'description' THEN data->>'description' ELSE description END,
 amount_minor=CASE WHEN data?'amount_minor' THEN (data->>'amount_minor')::bigint ELSE amount_minor END,
 occurred_at=CASE WHEN data?'occurred_at' THEN (data->>'occurred_at')::timestamptz ELSE occurred_at END
 WHERE group_id=g AND id=e AND deleted_at IS NULL;
 IF NOT FOUND THEN RAISE EXCEPTION 'Expense missing' USING ERRCODE='P0002'; END IF;
 IF data?'payers' THEN
  DELETE FROM expense_payers WHERE group_id=g AND expense_id=e;
  INSERT INTO expense_payers(group_id,expense_id,user_id,paid_minor)
  SELECT g,e,(x->>'user_id')::uuid,(x->>'amount_minor')::bigint FROM jsonb_array_elements(data->'payers') x;
 END IF;
 IF data?'shares' THEN
  DELETE FROM expense_shares WHERE group_id=g AND expense_id=e;
  INSERT INTO expense_shares(group_id,expense_id,user_id,owed_minor)
  SELECT g,e,(x->>'user_id')::uuid,(x->>'amount_minor')::bigint FROM jsonb_array_elements(data->'shares') x;
 END IF;
END $$;

CREATE OR REPLACE FUNCTION create_settlement(g uuid,actor uuid,data jsonb) RETURNS uuid
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
DECLARE s uuid;
BEGIN
 INSERT INTO settlements(group_id,created_by_user_id,from_user_id,to_user_id,amount_minor,occurred_at)
 VALUES(g,actor,(data->>'from_user_id')::uuid,(data->>'to_user_id')::uuid,(data->>'amount_minor')::bigint,(data->>'occurred_at')::timestamptz) RETURNING id INTO s;
 RETURN s;
END $$;

CREATE OR REPLACE FUNCTION edit_settlement(g uuid,s uuid,data jsonb) RETURNS void
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
BEGIN
 UPDATE settlements SET
 from_user_id=CASE WHEN data?'from_user_id' THEN (data->>'from_user_id')::uuid ELSE from_user_id END,
 to_user_id=CASE WHEN data?'to_user_id' THEN (data->>'to_user_id')::uuid ELSE to_user_id END,
 amount_minor=CASE WHEN data?'amount_minor' THEN (data->>'amount_minor')::bigint ELSE amount_minor END,
 occurred_at=CASE WHEN data?'occurred_at' THEN (data->>'occurred_at')::timestamptz ELSE occurred_at END
 WHERE group_id=g AND id=s AND deleted_at IS NULL;
 IF NOT FOUND THEN RAISE EXCEPTION 'Settlement missing' USING ERRCODE='P0002'; END IF;
END $$;

CREATE OR REPLACE FUNCTION expense_document(g uuid,e uuid) RETURNS jsonb
LANGUAGE sql STABLE SET search_path=public,pg_temp AS $$
 SELECT to_jsonb(t)||jsonb_build_object(
 'payers',coalesce((SELECT jsonb_agg(jsonb_build_object('user_id',user_id,'amount_minor',paid_minor) ORDER BY user_id) FROM expense_payers WHERE group_id=g AND expense_id=e),'[]'::jsonb),
 'shares',coalesce((SELECT jsonb_agg(jsonb_build_object('user_id',user_id,'amount_minor',owed_minor) ORDER BY user_id) FROM expense_shares WHERE group_id=g AND expense_id=e),'[]'::jsonb))
 FROM expenses t WHERE group_id=g AND id=e AND deleted_at IS NULL;
$$;
