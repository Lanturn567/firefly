package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Lanturn567/firefly/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const alice = "00000000-0000-0000-0000-000000000001"
const bob = "00000000-0000-0000-0000-000000000002"
const carol = "00000000-0000-0000-0000-000000000003"
const outsider = "00000000-0000-0000-0000-000000000004"

type harness struct {
	t       *testing.T
	pool    *pgxpool.Pool
	handler http.Handler
}

func (h harness) req(method, path, actor, tag string, body any) *httptest.ResponseRecorder {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			h.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "http://localhost"+path, &buf)
	if actor != "" {
		req.Header.Set("X-Dev-User-ID", actor)
	}
	req.Header.Set("Content-Type", "application/json")
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	w := httptest.NewRecorder()
	h.handler.ServeHTTP(w, req)
	return w
}

func (h harness) want(w *httptest.ResponseRecorder, status int) {
	h.t.Helper()
	if w.Code != status {
		h.t.Fatalf("want %d, got %d: %s", status, w.Code, w.Body.String())
	}
}

func (h harness) group() string {
	h.t.Helper()
	w := h.req("POST", "/api/v1/groups", alice, "", map[string]any{"name": "Dinner"})
	h.want(w, 201)
	g := stringField(w.Body.Bytes(), "id")
	for _, u := range []string{bob, carol} {
		h.want(h.req("POST", "/api/v1/groups/"+g+"/members", alice, "", map[string]any{"user_id": u}), 201)
	}
	return g
}

func dinner() map[string]any {
	return map[string]any{"description": "Dinner", "amount_minor": 12000, "occurred_at": "2026-12-10T12:00:00Z", "payers": []Allocation{{alice, 9000}, {bob, 3000}}, "shares": []Allocation{{alice, 4000}, {bob, 4000}, {carol, 4000}}}
}

func (h harness) balances(g string, want ...string) {
	h.t.Helper()
	w := h.req("GET", "/api/v1/groups/"+g+"/balances", alice, "", nil)
	h.want(w, 200)
	var result struct {
		Data []struct {
			UserID  string `json:"user_id"`
			Balance string `json:"balance_minor"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		h.t.Fatal(err)
	}
	if len(result.Data) != len(want) {
		h.t.Fatal(w.Body.String())
	}
	for i, v := range want {
		if result.Data[i].Balance != v {
			h.t.Fatalf("balances: %s", w.Body.String())
		}
	}
}

func TestIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; use a disposable PostgreSQL database ending in _test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var db string
	if err = pool.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(db, "_test") {
		t.Fatal("refusing destructive tests on a database without _test suffix")
	}
	if err = migrations.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err = migrations.Apply(ctx, pool); err != nil {
		t.Fatal("migration repeat", err)
	}
	reset := func(t *testing.T) harness {
		t.Helper()
		if _, err := pool.Exec(ctx, "TRUNCATE settlements,expense_payers,expense_shares,expenses,group_memberships,groups,users CASCADE"); err != nil {
			t.Fatal(err)
		}
		if err := migrations.Seed(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if err := migrations.Seed(ctx, pool); err != nil {
			t.Fatal(err)
		}
		return harness{t, pool, (&Server{pool}).Router()}
	}
	t.Run("expense repayments and refresh snapshots", func(t *testing.T) {
		h := reset(t)
		g := h.group()
		base := "/api/v1/groups/" + g
		w := h.req("POST", base+"/expenses", alice, "", dinner())
		h.want(w, 201)
		path := w.Header().Get("Location")
		originalTag := w.Header().Get("ETag")
		h.balances(g, "5000", "-1000", "-4000")
		h.want(h.req("PATCH", path, alice, "", map[string]any{"description": "Changed"}), 428)
		h.want(h.req("PATCH", path, bob, originalTag, map[string]any{"description": "Not mine"}), 403)
		h.want(h.req("PATCH", path, alice, originalTag, map[string]any{"description": "Updated dinner"}), 200)
		h.want(h.req("PATCH", path, alice, originalTag, map[string]any{"description": "Stale"}), 412)
		w = h.req("GET", path, alice, "", nil)
		h.want(w, 200)
		tag := w.Header().Get("ETag")
		h.want(h.req("PATCH", path, alice, tag, map[string]any{"shares": []Allocation{{alice, 11999}}}), 422)
		w = h.req("GET", path, alice, "", nil)
		if w.Header().Get("ETag") != tag {
			t.Fatal("failed edit persisted version")
		}
		h.balances(g, "5000", "-1000", "-4000")
		var settlementPath, settlementTag string
		for _, x := range []struct {
			user   string
			amount int
		}{{bob, 1000}, {carol, 4000}} {
			w = h.req("POST", base+"/settlements", x.user, "", map[string]any{"from_user_id": x.user, "to_user_id": alice, "amount_minor": x.amount, "occurred_at": "2026-12-10T13:00:00Z"})
			h.want(w, 201)
			settlementPath = w.Header().Get("Location")
			settlementTag = w.Header().Get("ETag")
		}
		h.balances(g, "0", "0", "0")
		h.want(h.req("DELETE", settlementPath, carol, settlementTag, nil), 204)
		h.balances(g, "4000", "0", "-4000")
		w = h.req("GET", base+"/members", alice, "", nil)
		var list struct {
			Data []struct {
				UserID  string `json:"user_id"`
				Version int64  `json:"version"`
			} `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &list)
		for _, m := range list.Data {
			if m.UserID == carol {
				h.want(h.req("DELETE", base+"/members/"+carol, carol, etag(m.Version), nil), 409)
			}
		}
	})
	t.Run("authorization and input boundaries", func(t *testing.T) {
		h := reset(t)
		g := h.group()
		base := "/api/v1/groups/" + g
		h.want(h.req("GET", base, outsider, "", nil), 404)
		h.want(h.req("GET", base, "", "", nil), 400)
		h.want(h.req("POST", base+"/members", bob, "", map[string]any{"user_id": outsider}), 403)
		h.want(h.req("POST", base+"/expenses", alice, "", map[string]any{"created_by_user_id": outsider}), 422)
		bad := dinner()
		bad["shares"] = []Allocation{{outsider, 12000}}
		h.want(h.req("POST", base+"/expenses", alice, "", bad), 422)
		w := h.req("POST", base+"/expenses", alice, "", dinner())
		h.want(w, 201)
		e := stringField(w.Body.Bytes(), "id")
		other := h.group()
		h.want(h.req("GET", "/api/v1/groups/"+other+"/expenses/"+e, alice, "", nil), 404)
		h.want(h.req("GET", base+"/expenses?limit=1000", alice, "", nil), 400)
		h.want(h.req("POST", base+"/settlements", bob, "", map[string]any{"from_user_id": carol, "to_user_id": alice, "amount_minor": 10, "occurred_at": "2026-12-10T13:00:00Z"}), 403)
		r := httptest.NewRequest("POST", "http://localhost/api/v1/groups", strings.NewReader(`{"name":"evil"}`))
		r.Header.Set("Origin", "https://evil.example")
		w = httptest.NewRecorder()
		h.handler.ServeHTTP(w, r)
		h.want(w, 403)
		r = httptest.NewRequest("GET", "http://evil.example/api/v1/dev/users", nil)
		w = httptest.NewRecorder()
		h.handler.ServeHTTP(w, r)
		h.want(w, 400)
		w = h.req("PUT", base, alice, "", nil)
		h.want(w, 405)
		if w.Header().Get("Allow") == "" {
			t.Fatal("missing Allow")
		}
	})
	t.Run("ownership archive and equal split", func(t *testing.T) {
		h := reset(t)
		g := h.group()
		base := "/api/v1/groups/" + g
		w := h.req("GET", base, alice, "", nil)
		tag := w.Header().Get("ETag")
		h.want(h.req("PUT", base+"/ownership", bob, tag, map[string]any{"user_id": bob}), 403)
		h.want(h.req("PUT", base+"/ownership", alice, tag, map[string]any{"user_id": bob}), 200)
		w = h.req("GET", base, bob, "", nil)
		h.want(h.req("PATCH", base, bob, w.Header().Get("ETag"), map[string]any{"archived": true}), 200)
		h.want(h.req("POST", base+"/expenses", bob, "", dinner()), 409)
		w = h.req("GET", base, bob, "", nil)
		h.want(h.req("PATCH", base, bob, w.Header().Get("ETag"), map[string]any{"archived": false}), 200)
		d := dinner()
		delete(d, "shares")
		d["amount_minor"] = 100
		d["payers"] = []Allocation{{alice, 100}}
		d["split_mode"] = "equal"
		d["participants"] = []string{carol, bob, alice}
		h.want(h.req("POST", base+"/expenses", alice, "", d), 201)
		h.balances(g, "66", "-33", "-33")
	})
	t.Run("SQL rejects invalid final state and autocommit", func(t *testing.T) {
		h := reset(t)
		g := h.group()
		if _, err := pool.Exec(ctx, "INSERT INTO groups(name) VALUES('Unsafe')"); err == nil {
			t.Fatal("nonserializable write allowed")
		}
		tx, _ := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
		_, err := tx.Exec(ctx, "INSERT INTO groups(name) VALUES('Ownerless')")
		if err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err == nil {
			t.Fatal("ownerless commit allowed")
		}
		tx, _ = pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
		_, err = tx.Exec(ctx, "INSERT INTO expenses(group_id,created_by_user_id,description,amount_minor,occurred_at) VALUES($1,$2,'Incomplete',100,now())", g, alice)
		if err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err == nil {
			t.Fatal("incomplete expense allowed")
		}
		var count int
		if err = pool.QueryRow(ctx, "SELECT count(*) FROM expenses").Scan(&count); err != nil || count != 0 {
			t.Fatal("partial rows persisted", count, err)
		}
		tx, _ = pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
		_, err = tx.Exec(ctx, "UPDATE group_memberships SET role='member' WHERE group_id=$1 AND user_id=$2", g, alice)
		if err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err == nil {
			t.Fatal("last owner demotion committed")
		}
		tx, _ = pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
		_, err = tx.Exec(ctx, "DELETE FROM group_memberships WHERE group_id=$1 AND user_id=$2", g, bob)
		if err == nil {
			t.Fatal("hard deletion allowed")
		}
		_ = tx.Rollback(ctx)
	})
	t.Run("historical correction cannot reopen inactive balance", func(t *testing.T) {
		h := reset(t)
		g := h.group()
		base := "/api/v1/groups/" + g
		w := h.req("POST", base+"/expenses", alice, "", dinner())
		h.want(w, 201)
		expense := w.Header().Get("Location")
		for _, x := range []struct {
			u string
			n int
		}{{bob, 1000}, {carol, 4000}} {
			h.want(h.req("POST", base+"/settlements", alice, "", map[string]any{"from_user_id": x.u, "to_user_id": alice, "amount_minor": x.n, "occurred_at": "2026-12-10T13:00:00Z"}), 201)
		}
		var v int64
		if err := pool.QueryRow(ctx, "SELECT version FROM group_memberships WHERE group_id=$1 AND user_id=$2", g, carol).Scan(&v); err != nil {
			t.Fatal(err)
		}
		h.want(h.req("DELETE", base+"/members/"+carol, carol, etag(v), nil), 204)
		w = h.req("GET", expense, alice, "", nil)
		h.want(h.req("DELETE", expense, alice, w.Header().Get("ETag"), nil), 409)
		h.balances(g, "0", "0", "0")
		h.want(h.req("POST", base+"/members", alice, "", map[string]any{"user_id": carol}), 201)
	})
	t.Run("concurrent versions cannot both win", func(t *testing.T) {
		h := reset(t)
		g := h.group()
		ctx := context.Background()
		tx1, _ := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
		tx2, _ := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
		defer tx1.Rollback(ctx)
		defer tx2.Rollback(ctx)
		for _, tx := range []pgx.Tx{tx1, tx2} {
			var n string
			if err := tx.QueryRow(ctx, "SELECT name FROM groups WHERE id=$1", g).Scan(&n); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := tx1.Exec(ctx, "UPDATE groups SET name='First' WHERE id=$1", g); err != nil {
			t.Fatal(err)
		}
		if err := tx1.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		_, err := tx2.Exec(ctx, "UPDATE groups SET name='Second' WHERE id=$1", g)
		if err == nil {
			err = tx2.Commit(ctx)
		}
		if err == nil {
			t.Fatal("concurrent stale transaction won")
		}
	})
}
