package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const org1 = "10000000-0000-0000-0000-000000000001"
const asset1 = "20000000-0000-0000-0000-000000000001"
const asset2 = "20000000-0000-0000-0000-000000000002"

func TestBookingValidation(t *testing.T) {
	now := time.Now()
	for _, test := range []struct {
		name       string
		start, end time.Time
		valid      bool
	}{{"valid", now.Add(time.Hour), now.Add(2 * time.Hour), true}, {"reversed", now.Add(2 * time.Hour), now.Add(time.Hour), false}, {"past", now.Add(-time.Hour), now, false}, {"too long", now.Add(time.Hour), now.Add(200 * time.Hour), false}} {
		t.Run(test.name, func(t *testing.T) {
			e := ValidateBooking(Booking{AssetID: asset1, Start: test.start, End: test.end}, 168, now)
			if (e == nil) != test.valid {
				t.Fatal(e)
			}
		})
	}
}
func TestTransitions(t *testing.T) {
	for _, test := range []struct {
		state, action, role   string
		owner, offer, allowed bool
	}{{"pending", "approve", "manager", false, false, true}, {"pending", "approve", "borrower", true, false, false}, {"confirmed", "checkout", "borrower", true, false, false}, {"checked_out", "return", "manager", false, false, true}, {"returned", "checkout", "manager", false, false, false}, {"offered", "accept", "borrower", true, true, true}, {"offered", "accept", "borrower", true, false, false}, {"confirmed", "cancel", "borrower", false, false, false}, {"confirmed", "cancel", "borrower", true, false, true}} {
		_, e := NextStatus(test.state, test.action, test.role, test.owner, test.offer)
		if (e == nil) != test.allowed {
			t.Fatalf("%+v: %v", test, e)
		}
	}
}
func TestIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable database")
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
	reset := func(t *testing.T) *App {
		t.Helper()
		_, e := db.Exec(ctx, "TRUNCATE sessions,oauth_flows,invitations,notifications,outbox,events,idempotency,reservations,assets,memberships,organizations,users RESTART IDENTITY CASCADE")
		if e != nil {
			t.Fatal(e)
		}
		if e = Seed(ctx, db); e != nil {
			t.Fatal(e)
		}
		return &App{DB: db, Demo: true}
	}
	body := func(asset string, start, end time.Time) string {
		return fmt.Sprintf(`{"asset_id":%q,"start":%q,"end":%q}`, asset, start.Format(time.RFC3339), end.Format(time.RFC3339))
	}
	request := func(a *App, method, path, body, key, identity string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("X-Demo-User", identity)
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w
	}
	start := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	end := start.Add(time.Hour)
	route := "/api/orgs/" + org1 + "/reservations"
	t.Run("concurrent bookings never overlap", func(t *testing.T) {
		a := reset(t)
		var wg sync.WaitGroup
		codes := make(chan int, 100)
		for i := range 100 {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				w := request(a, "POST", route, body(asset1, start, end), fmt.Sprintf("parallel-%03d", i), "borrower")
				codes <- w.Code
			}(i)
		}
		wg.Wait()
		close(codes)
		success, conflict := 0, 0
		for code := range codes {
			if code == 201 {
				success++
			} else if code == 409 {
				conflict++
			} else {
				t.Errorf("unexpected code %d", code)
			}
		}
		if success != 1 || conflict != 99 {
			t.Fatalf("success=%d conflicts=%d", success, conflict)
		}
		t.Log("100 concurrent requests: 1 created, 99 conflicts")
	})
	t.Run("duplicate requests replay exactly one reservation", func(t *testing.T) {
		a := reset(t)
		var wg sync.WaitGroup
		codes := make(chan int, 30)
		for range 30 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes <- request(a, "POST", route, body(asset1, start, end), "same-request-key", "borrower").Code
			}()
		}
		wg.Wait()
		close(codes)
		created := 0
		for code := range codes {
			if code == 201 {
				created++
			} else if code != 200 {
				t.Errorf("unexpected %d", code)
			}
		}
		var n int
		db.QueryRow(ctx, "SELECT count(*) FROM reservations").Scan(&n)
		if n != 1 || created != 1 {
			t.Fatalf("rows=%d created=%d", n, created)
		}
		w := request(a, "POST", route, body(asset2, start, end), "same-request-key", "borrower")
		if w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
	})
	t.Run("adjacent intervals do not conflict", func(t *testing.T) {
		a := reset(t)
		for i, b := range []string{body(asset1, start, end), body(asset1, end, end.Add(time.Hour))} {
			w := request(a, "POST", route, b, fmt.Sprintf("adjacent-%d", i), "borrower")
			if w.Code != 201 {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	})
	t.Run("tenant isolation including direct database writes", func(t *testing.T) {
		a := reset(t)
		w := request(a, "POST", route, body("20000000-0000-0000-0000-000000000005", start, end), "cross-org-key", "borrower")
		if w.Code != 404 {
			t.Fatal(w.Code, w.Body.String())
		}
		tx, e := scoped(ctx, db, org1)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback(ctx)
		var n int
		tx.QueryRow(ctx, "SELECT count(*) FROM assets WHERE org_id<>$1", org1).Scan(&n)
		if n != 0 {
			t.Fatal("RLS leaked another tenant")
		}
		_, e = tx.Exec(ctx, "INSERT INTO assets(org_id,name,category,tag,location) VALUES('10000000-0000-0000-0000-000000000002','Forbidden','Test','TEST','Desk')")
		if e == nil {
			t.Fatal("cross-tenant insert permitted")
		}
	})
	t.Run("borrower cannot approve or cancel another borrower", func(t *testing.T) {
		a := reset(t)
		w := request(a, "POST", route, body(asset1, start, end), "authorization-key", "borrower")
		var result map[string]any
		json.Unmarshal(w.Body.Bytes(), &result)
		id := result["id"].(string)
		w = request(a, "POST", route+"/"+id+"/cancel", "{}", "", "jordan")
		if w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
		w = request(a, "GET", route+"?all=true", "", "", "borrower")
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	})
	t.Run("waitlist offer and outbox recovery are deduplicated", func(t *testing.T) {
		a := reset(t)
		w := request(a, "POST", route, body(asset1, start, end), "original-request", "borrower")
		var original map[string]any
		json.Unmarshal(w.Body.Bytes(), &original)
		wait := strings.TrimSuffix(body(asset1, start, end), "}") + `,"waitlist":true}`
		w = request(a, "POST", route, wait, "waitlist-request", "jordan")
		if w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
		var waiting map[string]any
		json.Unmarshal(w.Body.Bytes(), &waiting)
		w = request(a, "POST", route+"/"+original["id"].(string)+"/cancel", "{}", "", "borrower")
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		for range 2 {
			if e = a.Tick(ctx); e != nil {
				t.Fatal(e)
			}
		}
		var status string
		db.QueryRow(ctx, "SELECT status FROM reservations WHERE id=$1", waiting["id"]).Scan(&status)
		if status != "offered" {
			t.Fatal(status)
		}
		var events, notifications int
		db.QueryRow(ctx, "SELECT count(*) FROM events").Scan(&events)
		db.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&notifications)
		if events != notifications {
			t.Fatalf("events=%d notifications=%d", events, notifications)
		}
		db.Exec(ctx, "UPDATE reservations SET offer_expires_at=now()-interval '1 minute' WHERE id=$1", waiting["id"])
		w = request(a, "POST", route+"/"+waiting["id"].(string)+"/accept", "{}", "", "jordan")
		if w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
		if e = a.Tick(ctx); e != nil {
			t.Fatal(e)
		}
		db.QueryRow(ctx, "SELECT status FROM reservations WHERE id=$1", waiting["id"]).Scan(&status)
		if status != "expired" {
			t.Fatal(status)
		}
	})
	t.Run("transaction rollback cannot publish a phantom notification", func(t *testing.T) {
		a := reset(t)
		w := request(a, "POST", route, body(asset1, start, end), "rollback-request", "borrower")
		var result map[string]any
		json.Unmarshal(w.Body.Bytes(), &result)
		tx, e := scoped(ctx, db, org1)
		if e != nil {
			t.Fatal(e)
		}
		if e = event(ctx, tx, org1, result["id"].(string), "", "cancelled"); e != nil {
			t.Fatal(e)
		}
		tx.Rollback(ctx)
		if e = a.Tick(ctx); e != nil {
			t.Fatal(e)
		}
		var n int
		db.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&n)
		if n != 1 {
			t.Fatal(n)
		}
	})

	t.Run("overdue equipment cannot be checked out again", func(t *testing.T) {
		a := reset(t)
		now := time.Now().UTC()
		var late, current string
		e := db.QueryRow(ctx, "INSERT INTO reservations(org_id,asset_id,user_id,starts_at,ends_at,status) VALUES($1,$2,'00000000-0000-0000-0000-000000000001',$3,$4,'checked_out') RETURNING id::text", org1, asset1, now.Add(-2*time.Hour), now.Add(-time.Hour)).Scan(&late)
		if e != nil {
			t.Fatal(e)
		}
		e = db.QueryRow(ctx, "INSERT INTO reservations(org_id,asset_id,user_id,starts_at,ends_at,status) VALUES($1,$2,'00000000-0000-0000-0000-000000000003',$3,$4,'confirmed') RETURNING id::text", org1, asset1, now.Add(-30*time.Second), now.Add(time.Hour)).Scan(&current)
		if e != nil {
			t.Fatal(e)
		}
		w := request(a, "POST", route+"/"+current+"/checkout", "{}", "", "manager")
		if w.Code != 409 {
			t.Fatal("overdue item checked out again", w.Code)
		}
		w = request(a, "POST", route+"/"+late+"/return", "{}", "", "manager")
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		w = request(a, "POST", route+"/"+current+"/checkout", "{}", "", "manager")
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	})
	t.Run("paused equipment is not offered from a waitlist", func(t *testing.T) {
		a := reset(t)
		wait := strings.TrimSuffix(body(asset1, start, end), "}") + `,"waitlist":true}`
		w := request(a, "POST", route, wait, "paused-waitlist-key", "borrower")
		if w.Code != 201 {
			t.Fatal(w.Body.String())
		}
		var result map[string]any
		json.Unmarshal(w.Body.Bytes(), &result)
		db.Exec(ctx, "UPDATE assets SET enabled=false WHERE id=$1", asset1)
		if e = a.Tick(ctx); e != nil {
			t.Fatal(e)
		}
		var status string
		db.QueryRow(ctx, "SELECT status FROM reservations WHERE id=$1", result["id"]).Scan(&status)
		if status != "waitlisted" {
			t.Fatal("paused item offered", status)
		}
	})
	t.Run("migrations preserve data", func(t *testing.T) {
		reset(t)
		if e = Migrate(ctx, db); e != nil {
			t.Fatal(e)
		}
		var n int
		db.QueryRow(ctx, "SELECT count(*) FROM assets").Scan(&n)
		if n != 6 {
			t.Fatal(n)
		}
	})
	t.Run("cross-origin writes are denied", func(t *testing.T) {
		a := reset(t)
		r := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body(asset1, start, end)))
		r.Header.Set("Origin", "https://untrusted.example")
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	})

}
