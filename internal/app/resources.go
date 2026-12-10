package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func document(ctx context.Context, tx pgx.Tx, kind, g, id string) ([]byte, error) {
	var query string
	switch kind {
	case "group":
		query = "SELECT to_jsonb(g) FROM groups g WHERE id=$1"
	case "member":
		query = "SELECT to_jsonb(m) FROM group_memberships m WHERE group_id=$1 AND user_id=$2"
	case "expense":
		query = "SELECT expense_document($1,$2)"
	case "settlement":
		query = "SELECT to_jsonb(s) FROM settlements s WHERE group_id=$1 AND id=$2 AND deleted_at IS NULL"
	default:
		return nil, fmt.Errorf("unknown document kind")
	}
	args := []any{g}
	if kind != "group" {
		args = append(args, id)
	}
	var data []byte
	err := tx.QueryRow(ctx, query, args...).Scan(&data)
	if err == nil && data == nil {
		err = pgx.ErrNoRows
	}
	return data, err
}

func version(data []byte) int64 {
	var row struct {
		Version int64 `json:"version"`
	}
	_ = json.Unmarshal(data, &row)
	return row.Version
}

func stringField(data []byte, key string) string {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(data, &m)
	var value string
	_ = json.Unmarshal(m[key], &value)
	return value
}

func rawString(m map[string]json.RawMessage, key string) string {
	var s string
	_ = json.Unmarshal(m[key], &s)
	return s
}

func (s *Server) read(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := params(c); err != nil {
			respondError(c, err)
			return
		}
		limit, offset, err := pageArgs(c)
		if err != nil {
			respondError(c, err)
			return
		}
		ctx := c.Request.Context()
		tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			respondError(c, err)
			return
		}
		defer tx.Rollback(ctx)
		g, actor := c.Param("g"), c.GetString("actor")
		if g != "" {
			if _, err = role(ctx, tx, g, actor); err != nil {
				respondError(c, err)
				return
			}
		}
		var data []byte
		single := false
		switch kind {
		case "group", "expense", "settlement":
			single = true
			data, err = document(ctx, tx, kind, g, c.Param("id"))
		case "me":
			single = true
			err = tx.QueryRow(ctx, "SELECT to_jsonb(u) FROM users u WHERE id=$1", actor).Scan(&data)
		case "users":
			err = tx.QueryRow(ctx, "SELECT coalesce(jsonb_agg(t),'[]') FROM (SELECT id,display_name FROM users ORDER BY id LIMIT $1 OFFSET $2)t", limit, offset).Scan(&data)
		case "groups":
			err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(t),'[]') FROM (SELECT g.*,m.role AS my_role FROM groups g JOIN group_memberships m ON m.group_id=g.id WHERE m.user_id=$1 AND m.status='active' ORDER BY g.created_at DESC,g.id LIMIT $2 OFFSET $3)t`, actor, limit, offset).Scan(&data)
		case "members":
			err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(t),'[]') FROM (SELECT m.*,u.display_name FROM group_memberships m JOIN users u ON u.id=m.user_id WHERE m.group_id=$1 ORDER BY m.user_id LIMIT $2 OFFSET $3)t`, g, limit, offset).Scan(&data)
		case "expenses":
			err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(expense_document(group_id,id)),'[]') FROM (SELECT group_id,id FROM expenses WHERE group_id=$1 AND deleted_at IS NULL ORDER BY occurred_at DESC,id LIMIT $2 OFFSET $3)t`, g, limit, offset).Scan(&data)
		case "settlements":
			err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(t),'[]') FROM (SELECT * FROM settlements WHERE group_id=$1 AND deleted_at IS NULL ORDER BY occurred_at DESC,id LIMIT $2 OFFSET $3)t`, g, limit, offset).Scan(&data)
		case "balances":
			err = tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(t),'[]') FROM (SELECT b.user_id,u.display_name,b.balance_minor::text AS balance_minor FROM member_balances b JOIN users u ON u.id=b.user_id WHERE b.group_id=$1 ORDER BY b.user_id LIMIT $2 OFFSET $3)t`, g, limit, offset).Scan(&data)
		}
		if err != nil {
			respondError(c, err)
			return
		}
		if err = tx.Commit(ctx); err != nil {
			respondError(c, err)
			return
		}
		if single {
			if v := version(data); v > 0 {
				c.Header("ETag", etag(v))
			}
			c.Data(200, "application/json", data)
		} else {
			c.JSON(200, gin.H{"data": json.RawMessage(data), "limit": limit, "offset": offset})
		}
	}
}

type result struct {
	Data     []byte
	Status   int
	Location string
}

func (s *Server) write(op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := params(c); err != nil {
			respondError(c, err)
			return
		}
		payload, err := body(c, op)
		if err != nil {
			respondError(c, err)
			return
		}
		ctx := c.Request.Context()
		var out result
		for attempt := 0; attempt < 3; attempt++ {
			tx, e := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
			if e != nil {
				err = e
				break
			}
			out, err = s.mutate(c, tx, op, payload)
			if err == nil {
				err = tx.Commit(ctx)
			} else {
				_ = tx.Rollback(ctx)
			}
			if err == nil {
				break
			}
			_ = tx.Rollback(ctx)
			var db *pgconn.PgError
			if !errors.As(err, &db) || (db.Code != "40001" && db.Code != "40P01") {
				break
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
			}
		}
		if err != nil {
			respondError(c, err)
			return
		}
		if out.Location != "" {
			c.Header("Location", out.Location)
		}
		if v := version(out.Data); v > 0 {
			c.Header("ETag", etag(v))
		}
		if out.Status == 204 {
			c.Status(204)
			return
		}
		c.Data(out.Status, "application/json", out.Data)
	}
}

func (s *Server) mutate(c *gin.Context, tx pgx.Tx, op string, m map[string]json.RawMessage) (result, error) {
	out := result{Status: 200}
	ctx := c.Request.Context()
	actor, g, id := c.GetString("actor"), c.Param("g"), c.Param("id")
	data, _ := json.Marshal(m)
	var err error
	var r string
	admin := false
	if g != "" {
		r, err = role(ctx, tx, g, actor)
		if err != nil {
			return out, err
		}
		admin = r == "owner" || r == "admin"
	}
	// Precondition, authorization and write all use the same serializable snapshot.
	var current []byte
	kind := ""
	switch op {
	case "edit_group", "owner":
		kind = "group"
	case "role", "leave":
		kind = "member"
		id = c.Param("u")
	case "edit_expense", "delete_expense":
		kind = "expense"
	case "edit_settlement", "delete_settlement":
		kind = "settlement"
	}
	if kind != "" {
		current, err = document(ctx, tx, kind, g, id)
		if err != nil {
			return out, err
		}
		if err = precondition(c, version(current)); err != nil {
			return out, err
		}
	}
	switch op {
	case "create_group":
		err = tx.QueryRow(ctx, "SELECT create_group($1,$2)", actor, rawString(m, "name")).Scan(&g)
		kind = "group"
		out.Status = 201
		out.Location = "/api/v1/groups/" + g
	case "edit_group":
		if !admin || (m["archived"] != nil && r != "owner") {
			return out, fail(403, "Insufficient group permissions")
		}
		_, err = tx.Exec(ctx, `UPDATE groups SET name=CASE WHEN $2::jsonb?'name' THEN $2::jsonb->>'name' ELSE name END, archived_at=CASE WHEN $2::jsonb?'archived' THEN CASE WHEN ($2::jsonb->>'archived')::boolean THEN coalesce(archived_at,now()) ELSE NULL END ELSE archived_at END WHERE id=$1`, g, string(data))
	case "add_member":
		if !admin {
			return out, fail(403, "Only admins or owners can add members")
		}
		id = rawString(m, "user_id")
		_, err = tx.Exec(ctx, "SELECT add_member($1,$2)", g, id)
		kind = "member"
		out.Status = 201
		out.Location = "/api/v1/groups/" + g + "/members/" + id
	case "role":
		if r != "owner" || stringField(current, "role") == "owner" {
			return out, fail(403, "Only the owner can change nonowner roles")
		}
		if stringField(current, "status") != "active" {
			return out, fail(409, "Reactivate member first")
		}
		_, err = tx.Exec(ctx, "UPDATE group_memberships SET role=$3 WHERE group_id=$1 AND user_id=$2", g, id, rawString(m, "role"))
	case "leave":
		target := stringField(current, "role")
		if target == "owner" {
			return out, fail(409, "Transfer ownership before leaving")
		}
		if actor != id && r != "owner" && !(r == "admin" && target == "member") {
			return out, fail(403, "Cannot remove this member")
		}
		if stringField(current, "status") == "inactive" {
			out.Status = 204
			return out, nil
		}
		_, err = tx.Exec(ctx, "UPDATE group_memberships SET status='inactive' WHERE group_id=$1 AND user_id=$2", g, id)
		out.Status = 204
	case "owner":
		if r != "owner" {
			return out, fail(403, "Only the owner can transfer ownership")
		}
		_, err = tx.Exec(ctx, "SELECT transfer_ownership($1,$2)", g, rawString(m, "user_id"))
		kind = "group"
	case "create_expense":
		err = tx.QueryRow(ctx, "SELECT create_expense($1,$2,$3::jsonb)", g, actor, string(data)).Scan(&id)
		kind = "expense"
		out.Status = 201
		out.Location = "/api/v1/groups/" + g + "/expenses/" + id
	case "edit_expense", "delete_expense", "edit_settlement", "delete_settlement":
		if !admin && stringField(current, "created_by_user_id") != actor {
			return out, fail(403, "Only the creator or an administrator may modify this record")
		}
		switch op {
		case "edit_expense":
			_, err = tx.Exec(ctx, "SELECT edit_expense($1,$2,$3::jsonb)", g, id, string(data))
		case "edit_settlement":
			_, err = tx.Exec(ctx, "SELECT edit_settlement($1,$2,$3::jsonb)", g, id, string(data))
		case "delete_expense":
			_, err = tx.Exec(ctx, "UPDATE expenses SET deleted_at=now() WHERE group_id=$1 AND id=$2", g, id)
			out.Status = 204
		case "delete_settlement":
			_, err = tx.Exec(ctx, "UPDATE settlements SET deleted_at=now() WHERE group_id=$1 AND id=$2", g, id)
			out.Status = 204
		}
	case "create_settlement":
		if !admin && actor != rawString(m, "from_user_id") && actor != rawString(m, "to_user_id") {
			return out, fail(403, "Only a repayment party or administrator may record it")
		}
		err = tx.QueryRow(ctx, "SELECT create_settlement($1,$2,$3::jsonb)", g, actor, string(data)).Scan(&id)
		kind = "settlement"
		out.Status = 201
		out.Location = "/api/v1/groups/" + g + "/settlements/" + id
	default:
		return out, fmt.Errorf("unhandled operation %s", op)
	}
	if err != nil {
		return out, err
	}
	if out.Status == 204 {
		return out, nil
	}
	out.Data, err = document(ctx, tx, kind, g, id)
	return out, err
}
