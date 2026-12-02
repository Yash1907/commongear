package app

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

//go:embed seed.sql
var seed string

//go:embed schema2.sql
var schema2 string

//go:embed schema3.sql
var schema3 string

type App struct {
	DB   *pgxpool.Pool
	Demo bool
	Auth *Auth
}
type Failure struct {
	Code    int
	Message string
}

func (f *Failure) Error() string      { return f.Message }
func fail(code int, msg string) error { return &Failure{code, msg} }
func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	tx, e := db.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(761234)"); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations(version int PRIMARY KEY,sha256 text NOT NULL,applied_at timestamptz NOT NULL DEFAULT now())"); e != nil {
		return e
	}
	for i, sql := range []string{schema, schema2, schema3} {
		sql = strings.ReplaceAll(sql, "\r\n", "\n")
		h := sha256.Sum256([]byte(sql))
		sum := hex.EncodeToString(h[:])
		var old string
		e = tx.QueryRow(ctx, "SELECT sha256 FROM schema_migrations WHERE version=$1", i+1).Scan(&old)
		if e == nil {
			if old != sum {
				// Adopt legacy Windows checksums only when the content differs solely by line endings.
				legacy := sha256.Sum256([]byte(strings.ReplaceAll(sql, "\n", "\r\n")))
				if old != hex.EncodeToString(legacy[:]) {
					return fmt.Errorf("migration %d checksum differs; add a new migration", i+1)
				}
				if _, e = tx.Exec(ctx, "UPDATE schema_migrations SET sha256=$2 WHERE version=$1", i+1, sum); e != nil {
					return e
				}
			}
			continue
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if _, e = tx.Exec(ctx, sql); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO schema_migrations(version,sha256) VALUES($1,$2)", i+1, sum); e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}
func Seed(ctx context.Context, db *pgxpool.Pool) error { _, e := db.Exec(ctx, seed); return e }
func scoped(ctx context.Context, db *pgxpool.Pool, org string) (pgx.Tx, error) {
	tx, e := db.Begin(ctx)
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec(ctx, "SET LOCAL ROLE commongear_tenant"); e == nil {
		_, e = tx.Exec(ctx, "SELECT set_config('app.org_id',$1,true)", org)
	}
	if e != nil {
		tx.Rollback(ctx)
		return nil, e
	}
	return tx, nil
}
func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
func problem(w http.ResponseWriter, e error) {
	var f *Failure
	var p *pgconn.PgError
	if errors.As(e, &f) {
		write(w, f.Code, map[string]string{"error": f.Message})
		return
	}
	if errors.As(e, &p) {
		if p.Code == "23P01" {
			write(w, 409, map[string]string{"error": "This item was just reserved for overlapping dates. Try another time or join the waitlist."})
			return
		}
		if p.Code == "22P02" {
			write(w, 400, map[string]string{"error": "Invalid identifier."})
			return
		}
	}
	slog.Error("request failed", "error", e)
	write(w, 500, map[string]string{"error": "The request could not be completed. Please retry."})
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return fail(400, "Invalid request body.")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return fail(400, "Only one request object is allowed.")
	}
	return nil
}
func queryJSON(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, sql string, args ...any) ([]json.RawMessage, error) {
	rows, e := q.Query(ctx, "SELECT row_to_json(x) FROM ("+sql+") x", args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var b []byte
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (a *App) actor(r *http.Request) (string, error) {
	if !a.Demo {
		return a.sessionActor(r)
	}
	id := r.Header.Get("X-Demo-User")
	switch id {
	case "manager":
		return "00000000-0000-0000-0000-000000000002", nil
	case "jordan":
		return "00000000-0000-0000-0000-000000000003", nil
	case "", "borrower":
		return "00000000-0000-0000-0000-000000000001", nil
	}
	return "", fail(401, "Unknown demo identity.")
}
func (a *App) tenant(r *http.Request) (pgx.Tx, string, string, error) {
	user, e := a.actor(r)
	if e != nil {
		return nil, "", "", e
	}
	org := r.PathValue("org")
	var role string
	e = a.DB.QueryRow(r.Context(), "SELECT role FROM memberships WHERE org_id=$1 AND user_id=$2", org, user).Scan(&role)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, "", "", fail(403, "You do not belong to this organization.")
	}
	if e != nil {
		return nil, "", "", e
	}
	tx, e := scoped(r.Context(), a.DB, org)
	return tx, user, role, e
}
func event(ctx context.Context, tx pgx.Tx, org, res, user, action string) error {
	var id int64
	_, e := tx.Exec(ctx, "UPDATE reservations SET updated_at=now() WHERE id=$1", res)
	if e != nil {
		return e
	}
	e = tx.QueryRow(ctx, "INSERT INTO events(org_id,reservation_id,actor_id,action) VALUES($1,$2,NULLIF($3,'')::uuid,$4) RETURNING id", org, res, user, action).Scan(&id)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, "INSERT INTO outbox(org_id,reservation_id,event_id) VALUES($1,$2,$3)", org, res, id)
	return e
}
func (a *App) Handler() http.Handler {
	m := http.NewServeMux()
	a.authRoutes(m)
	a.adminRoutes(m)
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, c := context.WithTimeout(r.Context(), time.Second)
		defer c()
		if e := a.DB.Ping(ctx); e != nil {
			write(w, 503, map[string]string{"status": "unavailable"})
			return
		}
		write(w, 200, map[string]any{"status": "ok", "demo": a.Demo})
	})
	m.HandleFunc("GET /api/organizations", func(w http.ResponseWriter, r *http.Request) {
		user, e := a.actor(r)
		if e != nil {
			problem(w, e)
			return
		}
		v, e := queryJSON(r.Context(), a.DB, "SELECT o.*,m.role FROM organizations o JOIN memberships m ON o.id=m.org_id WHERE m.user_id=$1 ORDER BY o.name", user)
		if e != nil {
			problem(w, e)
			return
		}
		write(w, 200, v)
	})
	m.HandleFunc("GET /api/orgs/{org}/assets", a.assets)
	m.HandleFunc("GET /api/orgs/{org}/reservations", a.reservations)
	m.HandleFunc("POST /api/orgs/{org}/reservations", a.book)
	m.HandleFunc("POST /api/orgs/{org}/reservations/{id}/{action}", a.transition)
	m.HandleFunc("GET /api/orgs/{org}/events", a.events)
	m.HandleFunc("GET /api/orgs/{org}/notifications", a.notifications)
	if dir := os.Getenv("STATIC_DIR"); dir != "" {
		files := http.FileServer(http.Dir(dir))
		m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
				http.NotFound(w, r)
				return
			}
			clean := filepath.Clean("/" + r.URL.Path)
			if _, e := os.Stat(filepath.Join(dir, clean)); e != nil {
				http.ServeFile(w, r, filepath.Join(dir, "index.html"))
				return
			}
			files.ServeHTTP(w, r)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			problem(w, fail(403, "Cross-origin requests are not allowed."))
			return
		}
		ctx, c := context.WithTimeout(r.Context(), 10*time.Second)
		defer c()
		m.ServeHTTP(w, r.WithContext(ctx))
	})
}
func (a *App) assets(w http.ResponseWriter, r *http.Request) {
	tx, _, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	start, end := r.URL.Query().Get("start"), r.URL.Query().Get("end")
	if start == "" {
		start = time.Now().UTC().Format(time.RFC3339)
	}
	if end == "" {
		end = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	}
	s, e1 := time.Parse(time.RFC3339, start)
	f, e2 := time.Parse(time.RFC3339, end)
	if e1 != nil || e2 != nil || !f.After(s) {
		problem(w, fail(400, "Choose a valid start and end time."))
		return
	}
	v, e := queryJSON(r.Context(), tx, `SELECT a.*,NOT EXISTS(SELECT 1 FROM reservations r WHERE r.asset_id=a.id AND r.status IN ('pending','confirmed','checked_out','offered') AND tstzrange(r.starts_at,r.ends_at,'[)') && tstzrange($1,$2,'[)')) AS available,EXISTS(SELECT 1 FROM reservations r WHERE r.asset_id=a.id AND r.status='checked_out' AND r.ends_at<now()) AS overdue FROM assets a WHERE (a.enabled OR $3) ORDER BY a.name`, s, f, role != "borrower" && r.URL.Query().Get("include_disabled") == "true")
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, v)
}
func (a *App) reservations(w http.ResponseWriter, r *http.Request) {
	tx, user, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	all := r.URL.Query().Get("all") == "true"
	if all && role == "borrower" {
		problem(w, fail(403, "Manager access is required."))
		return
	}
	v, e := queryJSON(r.Context(), tx, `SELECT r.*,a.name AS asset_name,a.tag,u.name AS borrower_name FROM reservations r JOIN assets a ON a.id=r.asset_id JOIN users u ON u.id=r.user_id WHERE ($1::boolean OR r.user_id=$2) ORDER BY r.created_at DESC`, all, user)
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, v)
}

type Booking struct {
	AssetID  string    `json:"asset_id"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Waitlist bool      `json:"waitlist"`
}

func ValidateBooking(b Booking, max int, now time.Time) error {
	if b.AssetID == "" || !b.End.After(b.Start) || b.Start.Before(now.Add(-time.Minute)) {
		return fail(400, "Choose an item and a future time interval.")
	}
	if b.End.Sub(b.Start) > time.Duration(max)*time.Hour {
		return fail(400, fmt.Sprintf("Reservations are limited to %d hours.", max))
	}
	return nil
}
func (a *App) book(w http.ResponseWriter, r *http.Request) {
	tx, user, _, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	ctx := r.Context()
	org := r.PathValue("org")
	var b Booking
	if e = decode(w, r, &b); e != nil {
		problem(w, e)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		problem(w, fail(400, "Provide an Idempotency-Key of 8 to 128 characters."))
		return
	}
	raw, _ := json.Marshal(b)
	hash := sha256.Sum256(raw)
	fp := hex.EncodeToString(hash[:])
	var id, old string
	// Serialize duplicate keys, even across different assets, before reading the replay record.
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", org+user+key); e != nil {
		problem(w, e)
		return
	}
	e = tx.QueryRow(ctx, "SELECT reservation_id::text,fingerprint FROM idempotency WHERE user_id=$1 AND key=$2", user, key).Scan(&id, &old)
	if e == nil {
		if old != fp {
			problem(w, fail(409, "This request key was already used for different booking details."))
			return
		}
		write(w, 200, map[string]any{"id": id, "replayed": true})
		return
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		problem(w, e)
		return
	}
	var enabled bool
	if e = tx.QueryRow(ctx, "SELECT enabled FROM assets WHERE id=$1 FOR UPDATE", b.AssetID).Scan(&enabled); errors.Is(e, pgx.ErrNoRows) {
		problem(w, fail(404, "Item not found in this organization."))
		return
	} else if e != nil {
		problem(w, e)
		return
	}
	if !enabled {
		problem(w, fail(409, "This item is unavailable for borrowing."))
		return
	}
	var approval bool
	var max int
	if e = tx.QueryRow(ctx, "SELECT approval_required,max_duration_hours FROM organizations WHERE id=$1", org).Scan(&approval, &max); e != nil {
		problem(w, e)
		return
	}
	if e = ValidateBooking(b, max, time.Now()); e != nil {
		problem(w, e)
		return
	}
	var overdue bool
	if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM reservations WHERE asset_id=$1 AND status='checked_out' AND ends_at<now())", b.AssetID).Scan(&overdue); e != nil {
		problem(w, e)
		return
	}
	if overdue && !b.Waitlist {
		problem(w, fail(409, "This item is overdue. A manager must confirm its return before new bookings."))
		return
	}
	status := "confirmed"
	if approval {
		status = "pending"
	}
	if b.Waitlist {
		status = "waitlisted"
	}
	e = tx.QueryRow(ctx, "INSERT INTO reservations(org_id,asset_id,user_id,starts_at,ends_at,status) VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text", org, b.AssetID, user, b.Start, b.End, status).Scan(&id)
	if e == nil {
		_, e = tx.Exec(ctx, "INSERT INTO idempotency(org_id,user_id,key,fingerprint,reservation_id) VALUES($1,$2,$3,$4,$5)", org, user, key, fp, id)
	}
	if e == nil {
		e = event(ctx, tx, org, id, user, status)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 201, map[string]any{"id": id, "status": status})
}
func NextStatus(current, action, role string, owner bool, offerValid bool) (string, error) {
	manager := role == "owner" || role == "manager"
	switch action {
	case "cancel":
		if (owner || manager) && (current == "pending" || current == "confirmed" || current == "waitlisted" || current == "offered") {
			return "cancelled", nil
		}
	case "approve":
		if manager && current == "pending" {
			return "confirmed", nil
		}
	case "checkout":
		if manager && current == "confirmed" {
			return "checked_out", nil
		}
	case "return":
		if manager && current == "checked_out" {
			return "returned", nil
		}
	case "accept":
		if owner && current == "offered" && offerValid {
			return "confirmed", nil
		}
	}
	return "", fail(409, "This action is not permitted for the current reservation state and your role.")
}
func (a *App) transition(w http.ResponseWriter, r *http.Request) {
	tx, user, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	ctx := r.Context()
	id := r.PathValue("id")
	var asset, owner, status string
	var expiry *time.Time
	if e = tx.QueryRow(ctx, "SELECT asset_id::text FROM reservations WHERE id=$1", id).Scan(&asset); errors.Is(e, pgx.ErrNoRows) {
		problem(w, fail(404, "Reservation not found."))
		return
	} else if e != nil {
		problem(w, e)
		return
	}
	var enabled bool
	if e = tx.QueryRow(ctx, "SELECT enabled FROM assets WHERE id=$1 FOR UPDATE", asset).Scan(&enabled); e != nil {
		problem(w, e)
		return
	}
	if e = tx.QueryRow(ctx, "SELECT user_id::text,status,offer_expires_at FROM reservations WHERE id=$1 FOR UPDATE", id).Scan(&owner, &status, &expiry); e != nil {
		problem(w, e)
		return
	}
	next, e := NextStatus(status, r.PathValue("action"), role, user == owner, expiry != nil && expiry.After(time.Now()))
	if e != nil {
		problem(w, e)
		return
	}
	if !enabled && (next == "checked_out" || status == "offered" && next == "confirmed") {
		problem(w, fail(409, "This item is paused. Ask a manager to restore borrowing availability."))
		return
	}
	if next == "confirmed" && status == "offered" {
		var approval bool
		if e = tx.QueryRow(ctx, "SELECT approval_required FROM organizations WHERE id=$1", r.PathValue("org")).Scan(&approval); e != nil {
			problem(w, e)
			return
		}
		if approval {
			next = "pending"
		}
	}
	if next == "checked_out" {
		var inUse bool
		if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM reservations WHERE asset_id=$1 AND status='checked_out' AND id<>$2)", asset, id).Scan(&inUse); e != nil {
			problem(w, e)
			return
		}
		if inUse {
			problem(w, fail(409, "This item is still checked out. Record its return before another checkout."))
			return
		}

		var starts, ends time.Time
		if e = tx.QueryRow(ctx, "SELECT starts_at,ends_at FROM reservations WHERE id=$1", id).Scan(&starts, &ends); e != nil {
			problem(w, e)
			return
		}
		if time.Now().Before(starts) || !time.Now().Before(ends) {
			problem(w, fail(409, "Checkout is available only during the reservation window."))
			return
		}
	}
	_, e = tx.Exec(ctx, "UPDATE reservations SET status=$2 WHERE id=$1", id, next)
	if e == nil {
		e = event(ctx, tx, r.PathValue("org"), id, user, next)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, map[string]string{"id": id, "status": next})
}
func (a *App) events(w http.ResponseWriter, r *http.Request) {
	tx, user, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	v, e := queryJSON(r.Context(), tx, `SELECT e.*,a.name AS asset_name FROM events e JOIN reservations r ON r.id=e.reservation_id JOIN assets a ON a.id=r.asset_id WHERE ($1 OR r.user_id=$2) ORDER BY e.id DESC LIMIT 100`, role != "borrower", user)
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, v)
}
func (a *App) notifications(w http.ResponseWriter, r *http.Request) {
	tx, user, _, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	v, e := queryJSON(r.Context(), tx, "SELECT * FROM notifications WHERE user_id=$1 ORDER BY id DESC LIMIT 50", user)
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, v)
}
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, e := pgxpool.ParseConfig(url)
	if e != nil {
		return nil, e
	}
	cfg.MaxConns = 12
	return pgxpool.NewWithConfig(ctx, cfg)
}
func Serve(ctx context.Context) error {
	demo := os.Getenv("DEMO_MODE") == "true"
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, _, e := net.SplitHostPort(addr)
	if e != nil {
		return e
	}
	if demo && host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return errors.New("demo mode must bind to loopback")
	}

	url := os.Getenv("DATABASE_URL")
	if strings.TrimSpace(url) == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, e := Open(ctx, url)
	if e != nil {
		return e
	}
	defer db.Close()
	if demo {
		if e = Migrate(ctx, db); e != nil {
			return e
		}
	} else {
		var n int
		if e = db.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&n); e != nil || n != 3 {
			return errors.New("run the migration command with an admin database connection first")
		}
		var privileged bool
		if e = db.QueryRow(ctx, "SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user").Scan(&privileged); e != nil || privileged {
			return errors.New("production requires a restricted database login, not an owner/superuser")
		}
	}
	if demo {
		if e = Seed(ctx, db); e != nil {
			return e
		}
	}
	a := &App{DB: db, Demo: demo}
	if !demo {
		a.Auth, e = NewAuth(ctx)
		if e != nil {
			return e
		}
	}
	go a.Work(ctx)
	srv := &http.Server{Addr: addr, Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		stop, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		srv.Shutdown(stop)
	}()
	slog.Info("CommonGear listening", "address", addr, "demo", demo)
	e = srv.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
