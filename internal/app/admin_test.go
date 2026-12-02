package app

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAdministration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	ctx := context.Background()
	db, e := Open(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e = Seed(ctx, db); e != nil {
		t.Fatal(e)
	}
	a := &App{DB: db, Demo: true}
	call := func(method, path, identity string, b any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(b)
		r := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		r.Header.Set("X-Demo-User", identity)
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w
	}
	slug := fmt.Sprintf("test-%d", time.Now().UnixNano())
	w := call("POST", "/api/organizations", "borrower", map[string]any{"name": "Test Organization", "slug": slug})
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	var result map[string]string
	json.Unmarshal(w.Body.Bytes(), &result)
	org := result["id"]
	prefix := "/api/orgs/" + org
	w = call("GET", prefix+"/assets", "jordan", nil)
	if w.Code != 403 {
		t.Fatal("nonmember saw org", w.Code)
	}
	w = call("POST", prefix+"/invitations", "borrower", map[string]string{"email": "jordan@example.test", "role": "borrower"})
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	invite := result["token"]
	w = call("POST", "/api/invitations/accept", "manager", map[string]string{"token": invite})
	if w.Code != 403 {
		t.Fatal("wrong email accepted invitation")
	}
	w = call("POST", "/api/invitations/accept", "jordan", map[string]string{"token": invite})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	w = call("POST", "/api/invitations/accept", "jordan", map[string]string{"token": invite})
	if w.Code != 403 {
		t.Fatal("invitation replay accepted")
	}
	w = call("PUT", prefix+"/settings", "jordan", map[string]any{"name": "Unauthorized", "timezone": "UTC", "max_duration_hours": 24})
	if w.Code != 403 {
		t.Fatal("borrower changed policy")
	}
	csv := "name,category,description,tag,location,icon\nTest item,Tools,Description,T-1,Desk,package\nSecond item,Tools,Description,T-1,Desk,package\n"
	w = call("POST", prefix+"/inventory/import", "borrower", map[string]string{"csv": csv})
	if w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	var n int
	db.QueryRow(ctx, "SELECT count(*) FROM assets WHERE org_id=$1", org).Scan(&n)
	if n != 0 {
		t.Fatal("partial CSV import committed")
	}
	csv = "name,category,description,tag,location,icon\nTest item,Tools,Description,T-1,Desk,package\n"
	w = call("POST", prefix+"/inventory/import", "borrower", map[string]string{"csv": csv})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call("GET", prefix+"/export", "borrower", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Test item") || strings.Contains(w.Body.String(), "Mirrorless camera") {
		t.Fatal("export scope incorrect", w.Body.String())
	}
	t.Log("organization creation, membership isolation, email-bound single-use invitation, atomic CSV rollback and scoped export verified")
}
func TestRestrictedRuntimeRole(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	ctx := context.Background()
	db, e := Open(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e = Seed(ctx, db); e != nil {
		t.Fatal(e)
	}
	role := "cg_runtime_test"
	password := token()
	db.Exec(ctx, "DROP ROLE IF EXISTS "+role)
	if _, e = db.Exec(ctx, "CREATE ROLE "+role+" LOGIN INHERIT PASSWORD '"+password+"'"); e != nil {
		t.Fatal(e)
	}
	defer db.Exec(ctx, "DROP ROLE "+role)
	if _, e = db.Exec(ctx, "GRANT commongear_runtime TO "+role); e != nil {
		t.Fatal(e)
	}
	config, e := pgxpool.ParseConfig(url)
	if e != nil {
		t.Fatal(e)
	}
	config.ConnConfig.User = role
	config.ConnConfig.Password = password
	pool, e := pgxpool.NewWithConfig(ctx, config)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	if _, e = pool.Exec(ctx, "SELECT * FROM assets"); e == nil {
		t.Fatal("runtime read domain table without tenant scope")
	}
	tx, e := scoped(ctx, pool, org1)
	if e != nil {
		t.Fatal(e)
	}
	var n int
	if e = tx.QueryRow(ctx, "SELECT count(*) FROM assets").Scan(&n); e != nil {
		t.Fatal(e)
	}
	tx.Rollback(ctx)
	if n < 1 {
		t.Fatal("scoped runtime cannot see its assets")
	}
	if _, e = pool.Exec(ctx, "SELECT * FROM assets"); e == nil {
		t.Fatal("tenant role escaped transaction")
	}
	a := &App{DB: pool, Demo: true}
	r := httptest.NewRequest("GET", "/api/orgs/"+org1+"/assets", nil)
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	// The restricted connection cannot change schema.
	_, e = pool.Exec(ctx, "ALTER TABLE assets ADD COLUMN forbidden int")
	if e == nil {
		t.Fatal("runtime changed schema")
	}
	t.Log("production runtime role: domain access denied outside scope, RLS scoped reads pass, schema mutation denied")

}
