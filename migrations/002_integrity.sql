-- Native keys/checks handle row rules. These triggers handle transitions and
-- final cross-row state. All grouped writes must use SERIALIZABLE isolation.
CREATE OR REPLACE FUNCTION require_active(g uuid,u uuid) RETURNS void
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM group_memberships WHERE group_id=g AND user_id=u AND status='active') THEN
  RAISE EXCEPTION 'Participant must be an active group member' USING ERRCODE='23514',CONSTRAINT='active_membership';
 END IF;
END $$;

CREATE OR REPLACE FUNCTION guard_domain_write() RETURNS trigger
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
DECLARE n jsonb; o jsonb; g uuid; k text; immutable text[]; archive timestamptz;
BEGIN
 IF TG_OP='DELETE' AND TG_TABLE_NAME NOT IN ('expense_payers','expense_shares') THEN
  RAISE EXCEPTION 'Domain records must be retained' USING ERRCODE='23514',CONSTRAINT='retain_history';
 END IF;
 IF TG_TABLE_NAME='users' THEN
  IF TG_OP='UPDATE' AND (NEW.id<>OLD.id OR NEW.created_at<>OLD.created_at) THEN
   RAISE EXCEPTION 'Immutable identity' USING ERRCODE='23514',CONSTRAINT='immutable_identity';
  END IF;
  RETURN NEW;
 END IF;
 IF current_setting('transaction_isolation')<>'serializable' THEN
  RAISE EXCEPTION 'Group writes require SERIALIZABLE transactions' USING ERRCODE='25001';
 END IF;
 IF TG_OP<>'DELETE' THEN n=to_jsonb(NEW); END IF;
 IF TG_OP<>'INSERT' THEN o=to_jsonb(OLD); END IF;
 g=CASE WHEN TG_TABLE_NAME='groups' THEN coalesce(n->>'id',o->>'id')::uuid ELSE coalesce(n->>'group_id',o->>'group_id')::uuid END;
 IF TG_OP='UPDATE' THEN
  immutable=CASE TG_TABLE_NAME
   WHEN 'groups' THEN ARRAY['id','currency','created_at']
   WHEN 'group_memberships' THEN ARRAY['group_id','user_id','joined_at']
   WHEN 'expenses' THEN ARRAY['group_id','id','created_by_user_id','created_at']
   WHEN 'settlements' THEN ARRAY['group_id','id','created_by_user_id','created_at']
   ELSE ARRAY['group_id','expense_id','user_id'] END;
  FOREACH k IN ARRAY immutable LOOP
   IF n->k IS DISTINCT FROM o->k THEN RAISE EXCEPTION 'Immutable identity or provenance' USING ERRCODE='23514',CONSTRAINT='immutable_identity'; END IF;
  END LOOP;
  IF o->>'deleted_at' IS NOT NULL THEN
   RAISE EXCEPTION 'Deleted records cannot be edited' USING ERRCODE='23514',CONSTRAINT='deleted_record';
  END IF;
 END IF;
 IF TG_TABLE_NAME='groups' THEN
  IF TG_OP='UPDATE' AND OLD.archived_at IS NOT NULL AND
   (NEW.archived_at IS NOT NULL OR NEW.name<>OLD.name) THEN
   RAISE EXCEPTION 'Unarchive the group first' USING ERRCODE='23514',CONSTRAINT='archived_group';
  END IF;
 ELSE
  SELECT archived_at INTO archive FROM groups WHERE id=g;
  IF archive IS NOT NULL THEN RAISE EXCEPTION 'Group is archived' USING ERRCODE='23514',CONSTRAINT='archived_group'; END IF;
 END IF;
 IF TG_TABLE_NAME IN ('expense_payers','expense_shares') THEN
  IF EXISTS(SELECT 1 FROM expenses WHERE group_id=g AND id=coalesce(n->>'expense_id',o->>'expense_id')::uuid AND deleted_at IS NOT NULL) THEN
   RAISE EXCEPTION 'Deleted expense cannot be edited' USING ERRCODE='23514',CONSTRAINT='deleted_record';
  END IF;
  IF TG_OP<>'DELETE' THEN PERFORM require_active(g,NEW.user_id); END IF;
 ELSIF TG_TABLE_NAME='expenses' THEN
  IF TG_OP='INSERT' THEN PERFORM require_active(g,NEW.created_by_user_id);
  ELSIF TG_OP='UPDATE' AND NEW.amount_minor<>OLD.amount_minor THEN
   IF EXISTS(SELECT 1 FROM (SELECT user_id FROM expense_payers WHERE group_id=g AND expense_id=NEW.id UNION SELECT user_id FROM expense_shares WHERE group_id=g AND expense_id=NEW.id) a JOIN group_memberships m ON m.group_id=g AND m.user_id=a.user_id WHERE m.status<>'active') THEN
    RAISE EXCEPTION 'Reactivate participants before monetary edits' USING ERRCODE='23514',CONSTRAINT='active_membership';
   END IF;
  END IF;
 ELSIF TG_TABLE_NAME='settlements' THEN
  IF TG_OP='INSERT' THEN PERFORM require_active(g,NEW.created_by_user_id); END IF;
  IF TG_OP='INSERT' OR (TG_OP='UPDATE' AND (NEW.from_user_id,NEW.to_user_id,NEW.amount_minor) IS DISTINCT FROM (OLD.from_user_id,OLD.to_user_id,OLD.amount_minor)) THEN
   PERFORM require_active(g,NEW.from_user_id); PERFORM require_active(g,NEW.to_user_id);
  END IF;
 END IF;
 IF TG_OP='UPDATE' AND TG_TABLE_NAME IN ('groups','group_memberships','expenses','settlements') THEN
  NEW.version=OLD.version+1; NEW.updated_at=clock_timestamp();
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION touch_parent_version() RETURNS trigger
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
DECLARE r jsonb;
BEGIN
 IF TG_OP='DELETE' THEN r=to_jsonb(OLD); ELSE r=to_jsonb(NEW); END IF;
 IF TG_TABLE_NAME='group_memberships' THEN
  UPDATE groups SET updated_at=clock_timestamp() WHERE id=(r->>'group_id')::uuid;
 ELSE
  UPDATE expenses SET updated_at=clock_timestamp() WHERE group_id=(r->>'group_id')::uuid AND id=(r->>'expense_id')::uuid;
 END IF;
 RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION validate_group_final_state() RETURNS trigger
LANGUAGE plpgsql SET search_path=public,pg_temp AS $$
DECLARE r jsonb; g uuid;
BEGIN
 IF TG_OP='DELETE' THEN r=to_jsonb(OLD); ELSE r=to_jsonb(NEW); END IF;
 g=CASE WHEN TG_TABLE_NAME='groups' THEN (r->>'id')::uuid ELSE (r->>'group_id')::uuid END;
 IF (SELECT count(*) FROM group_memberships WHERE group_id=g AND status='active' AND role='owner')<>1 THEN
  RAISE EXCEPTION 'Group must have exactly one active owner' USING ERRCODE='23514',CONSTRAINT='exactly_one_owner';
 END IF;
 -- Query the final rows, not the queued OLD/NEW allocation values. Retained
 -- deleted expenses must also remain structurally complete.
 IF EXISTS(SELECT 1 FROM expenses e WHERE e.group_id=g AND (
  NOT EXISTS(SELECT 1 FROM expense_payers p WHERE (p.group_id,p.expense_id)=(e.group_id,e.id)) OR
  NOT EXISTS(SELECT 1 FROM expense_shares s WHERE (s.group_id,s.expense_id)=(e.group_id,e.id)) OR
  (SELECT sum(paid_minor) FROM expense_payers p WHERE (p.group_id,p.expense_id)=(e.group_id,e.id))<>e.amount_minor OR
  (SELECT sum(owed_minor) FROM expense_shares s WHERE (s.group_id,s.expense_id)=(e.group_id,e.id))<>e.amount_minor)) THEN
  RAISE EXCEPTION 'Payers and shares must each sum to the expense total' USING ERRCODE='23514',CONSTRAINT='expense_totals';
 END IF;
 IF EXISTS(SELECT 1 FROM member_balances b JOIN group_memberships m USING(group_id,user_id) WHERE b.group_id=g AND m.status='inactive' AND b.balance_minor<>0) THEN
  RAISE EXCEPTION 'Inactive members must have zero balance' USING ERRCODE='23514',CONSTRAINT='inactive_balance';
 END IF;
 RETURN NULL;
END $$;

DO $$ DECLARE t text; BEGIN
 FOREACH t IN ARRAY ARRAY['users','groups','group_memberships','expenses','expense_payers','expense_shares','settlements'] LOOP
  EXECUTE format('CREATE TRIGGER domain_guard BEFORE INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION guard_domain_write()',t);
  IF t<>'users' THEN
   EXECUTE format('CREATE CONSTRAINT TRIGGER final_state AFTER INSERT OR UPDATE OR DELETE ON %I DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION validate_group_final_state()',t);
  END IF;
 END LOOP;
 FOREACH t IN ARRAY ARRAY['group_memberships','expense_payers','expense_shares'] LOOP
  EXECUTE format('CREATE TRIGGER parent_version AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION touch_parent_version()',t);
 END LOOP;
END $$;
