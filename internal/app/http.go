package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct{ Pool *pgxpool.Pool }
type problem struct {
	Status int
	Detail string
}

func (p *problem) Error() string           { return p.Detail }
func fail(status int, detail string) error { return &problem{status, detail} }
func respondError(c *gin.Context, err error) {
	status, detail := 500, "Unexpected server error"
	var p *problem
	var db *pgconn.PgError
	switch {
	case errors.As(err, &p):
		status, detail = p.Status, p.Detail
	case errors.Is(err, pgx.ErrNoRows):
		status, detail = 404, "Resource not found"
	case errors.As(err, &db):
		switch db.Code {
		case "23505":
			status, detail = 409, "Resource already exists or owner conflicts"
		case "23503":
			status, detail = 422, "Referenced user or group member does not exist"
		case "23514":
			status, detail = 422, "Data violates a constraint"
			switch db.ConstraintName {
			case "inactive_balance":
				status, detail = 409, "A departing or inactive member must have zero balance"
			case "archived_group":
				status, detail = 409, "Group is archived; unarchive it first"
			case "exactly_one_owner":
				status, detail = 409, "Group must retain exactly one owner"
			case "expense_totals":
				detail = "Payers and shares must each sum to the total"
			case "active_membership":
				detail = "All posting participants must be active group members"
			}
		case "23502", "22P02", "22003", "22007", "22008", "22023":
			status, detail = 422, "Invalid or missing field value"
		case "P0002":
			status, detail = 404, "Resource not found"
		case "40001", "40P01":
			status, detail = 409, "Concurrent change; refresh and retry"
		}
	}
	if status == 500 {
		log.Printf("request failed: %v", err)
	}
	c.Header("Content-Type", "application/problem+json")
	c.AbortWithStatusJSON(status, gin.H{"type": "about:blank", "title": http.StatusText(status), "status": status, "detail": detail})
}

func (s *Server) Router() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.HandleMethodNotAllowed = true
	r.Use(func(c *gin.Context) {
		host := c.Request.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			respondError(c, fail(400, "Only loopback hosts are allowed"))
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		if origin := c.GetHeader("Origin"); origin != "" && origin != "http://"+c.Request.Host {
			respondError(c, fail(403, "Unexpected browser origin"))
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.GET("/healthz", func(c *gin.Context) {
		if err := s.Pool.Ping(c.Request.Context()); err != nil {
			c.JSON(503, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(200, gin.H{"status": "ok"})
	})
	r.NoMethod(func(c *gin.Context) {
		allowed := []string{}
		for _, route := range r.Routes() {
			if route.Path == c.FullPath() {
				allowed = append(allowed, route.Method)
			}
		}
		// Gin doesn't populate FullPath for NoMethod; match path segments explicitly.
		if len(allowed) == 0 {
			for _, route := range r.Routes() {
				if matches(route.Path, c.Request.URL.Path) {
					allowed = append(allowed, route.Method)
				}
			}
		}
		c.Header("Allow", strings.Join(allowed, ", "))
		respondError(c, fail(405, "Method not allowed"))
	})
	r.NoRoute(func(c *gin.Context) { respondError(c, fail(404, "Resource not found")) })
	s.mountPages(r)
	api := r.Group("/api/v1")
	api.GET("/dev/users", s.read("users"))
	api.Use(s.identity)
	api.GET("/users/me", s.read("me"))
	api.GET("/groups", s.read("groups"))
	api.POST("/groups", s.write("create_group"))
	api.GET("/groups/:g", s.read("group"))
	api.PATCH("/groups/:g", s.write("edit_group"))
	api.GET("/groups/:g/members", s.read("members"))
	api.POST("/groups/:g/members", s.write("add_member"))
	api.PATCH("/groups/:g/members/:u", s.write("role"))
	api.DELETE("/groups/:g/members/:u", s.write("leave"))
	api.PUT("/groups/:g/ownership", s.write("owner"))
	api.GET("/groups/:g/expenses", s.read("expenses"))
	api.POST("/groups/:g/expenses", s.write("create_expense"))
	api.GET("/groups/:g/expenses/:id", s.read("expense"))
	api.PATCH("/groups/:g/expenses/:id", s.write("edit_expense"))
	api.DELETE("/groups/:g/expenses/:id", s.write("delete_expense"))
	api.GET("/groups/:g/settlements", s.read("settlements"))
	api.POST("/groups/:g/settlements", s.write("create_settlement"))
	api.GET("/groups/:g/settlements/:id", s.read("settlement"))
	api.PATCH("/groups/:g/settlements/:id", s.write("edit_settlement"))
	api.DELETE("/groups/:g/settlements/:id", s.write("delete_settlement"))
	api.GET("/groups/:g/balances", s.read("balances"))
	return r
}

func matches(pattern, path string) bool {
	a, b := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.HasPrefix(a[i], ":") && a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *Server) identity(c *gin.Context) {
	actor := c.GetHeader("X-Dev-User-ID")
	if !validID(actor) {
		respondError(c, fail(400, "Select a valid development user"))
		return
	}
	var exists bool
	if err := s.Pool.QueryRow(c.Request.Context(), "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)", actor).Scan(&exists); err != nil {
		respondError(c, err)
		return
	}
	if !exists {
		respondError(c, fail(400, "Unknown development user"))
		return
	}
	c.Set("actor", actor)
	c.Next()
}

func params(c *gin.Context) error {
	for _, k := range []string{"g", "u", "id"} {
		if v := c.Param(k); v != "" && !validID(v) {
			return fail(400, "Invalid resource identifier")
		}
	}
	return nil
}

func role(ctx context.Context, tx pgx.Tx, g, actor string) (string, error) {
	var r string
	err := tx.QueryRow(ctx, "SELECT role FROM group_memberships WHERE group_id=$1 AND user_id=$2 AND status='active'", g, actor).Scan(&r)
	return r, err
}

func etag(v int64) string { return fmt.Sprintf(`"%d"`, v) }
func precondition(c *gin.Context, v int64) error {
	h := c.GetHeader("If-Match")
	if h == "" {
		return fail(428, "If-Match is required")
	}
	if h != etag(v) {
		return fail(412, "Resource changed; refresh before editing")
	}
	return nil
}

func pageArgs(c *gin.Context) (int, int, error) {
	limit, offset := 50, 0
	var err error
	if v := c.Query("limit"); v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil {
			return 0, 0, fail(400, "Invalid limit")
		}
	}
	if v := c.Query("offset"); v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil {
			return 0, 0, fail(400, "Invalid offset")
		}
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 1000000 {
		return 0, 0, fail(400, "Pagination out of range")
	}
	return limit, offset, nil
}

func body(c *gin.Context, op string) (map[string]json.RawMessage, error) {
	if strings.HasPrefix(op, "delete_") || op == "leave" {
		return map[string]json.RawMessage{}, nil
	}
	if strings.Split(c.GetHeader("Content-Type"), ";")[0] != "application/json" {
		return nil, fail(415, "Use application/json")
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	decoder := json.NewDecoder(c.Request.Body)
	var m map[string]json.RawMessage
	if err := decoder.Decode(&m); err != nil || m == nil {
		return nil, fail(400, "Expected one JSON object")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fail(400, "Expected one JSON object")
	}
	fields := map[string]string{"create_group": "name", "edit_group": "name archived", "add_member": "user_id", "role": "role", "owner": "user_id", "create_expense": "description amount_minor occurred_at payers shares split_mode participants", "edit_expense": "description amount_minor occurred_at payers shares split_mode participants", "create_settlement": "from_user_id to_user_id amount_minor occurred_at", "edit_settlement": "from_user_id to_user_id amount_minor occurred_at"}
	allowed := " " + fields[op] + " "
	for k, v := range m {
		if !strings.Contains(allowed, " "+k+" ") || string(v) == "null" {
			return nil, fail(422, "Unknown or null field: "+k)
		}
		switch k {
		case "name", "description", "role", "user_id", "from_user_id", "to_user_id", "occurred_at", "split_mode":
			var value string
			if json.Unmarshal(v, &value) != nil {
				return nil, fail(422, "Expected text: "+k)
			}
			if (strings.HasSuffix(k, "user_id") || k == "user_id") && !validID(value) {
				return nil, fail(422, "Invalid user ID")
			}
			if k == "role" && value != "member" && value != "admin" {
				return nil, fail(422, "Role must be member or admin")
			}
			if k == "occurred_at" {
				if _, err := time.Parse(time.RFC3339, value); err != nil {
					return nil, fail(422, "Use RFC3339 occurred_at")
				}
			}
		case "amount_minor":
			var n int64
			if json.Unmarshal(v, &n) != nil || n <= 0 || n > MaxAmount {
				return nil, fail(422, "Amount must be positive integer cents within limit")
			}
		case "archived":
			var b bool
			if json.Unmarshal(v, &b) != nil {
				return nil, fail(422, "archived must be boolean")
			}
		case "payers", "shares":
			var a []Allocation
			d := json.NewDecoder(strings.NewReader(string(v)))
			d.DisallowUnknownFields()
			if d.Decode(&a) != nil || len(a) < 1 || len(a) > 100 {
				return nil, fail(422, "Provide 1 to 100 allocations")
			}
			seen := map[string]bool{}
			for _, x := range a {
				if !validID(x.UserID) || seen[x.UserID] || x.Amount <= 0 || x.Amount > MaxAmount {
					return nil, fail(422, "Invalid or duplicate allocation")
				}
				seen[x.UserID] = true
			}
		}
	}
	if _, ok := m["participants"]; ok {
		var ids []string
		if json.Unmarshal(m["participants"], &ids) != nil {
			return nil, fail(422, "Invalid participants")
		}
	}
	if raw, ok := m["split_mode"]; ok {
		var mode string
		_ = json.Unmarshal(raw, &mode)
		if mode == "equal" {
			if _, exists := m["shares"]; exists {
				return nil, fail(422, "Use participants, not shares, for equal splits")
			}
			var n int64
			var ids []string
			_ = json.Unmarshal(m["amount_minor"], &n)
			_ = json.Unmarshal(m["participants"], &ids)
			a, err := EqualSplit(n, ids)
			if err != nil {
				return nil, fail(422, err.Error())
			}
			m["shares"], _ = json.Marshal(a)
		} else if mode != "exact" {
			return nil, fail(422, "split_mode must be equal or exact")
		}
		if mode != "equal" && m["participants"] != nil {
			return nil, fail(422, "participants requires equal mode")
		}
		delete(m, "split_mode")
		delete(m, "participants")
	} else if m["participants"] != nil {
		return nil, fail(422, "participants requires equal mode")
	}
	required := map[string][]string{"create_group": {"name"}, "add_member": {"user_id"}, "role": {"role"}, "owner": {"user_id"}, "create_expense": {"description", "amount_minor", "occurred_at", "payers", "shares"}, "create_settlement": {"from_user_id", "to_user_id", "amount_minor", "occurred_at"}}
	for _, k := range required[op] {
		if _, ok := m[k]; !ok {
			return nil, fail(422, "Missing field: "+k)
		}
	}
	if len(m) == 0 {
		return nil, fail(422, "No fields supplied")
	}
	return m, nil
}
