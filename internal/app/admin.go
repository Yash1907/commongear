package app

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$`)

func (a *App) adminRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/organizations", a.createOrg)
	m.HandleFunc("PUT /api/orgs/{org}/settings", a.settings)
	m.HandleFunc("POST /api/orgs/{org}/assets", a.saveAsset)
	m.HandleFunc("PUT /api/orgs/{org}/assets/{asset}", a.saveAsset)
	m.HandleFunc("POST /api/orgs/{org}/inventory/import", a.importCSV)
	m.HandleFunc("GET /api/orgs/{org}/export", a.exportOrg)
	m.HandleFunc("POST /api/orgs/{org}/invitations", a.invite)
	m.HandleFunc("POST /api/invitations/accept", a.acceptInvite)
}
func (a *App) createOrg(w http.ResponseWriter, r *http.Request) {
	user, e := a.actor(r)
	if e != nil {
		problem(w, e)
		return
	}
	var b struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if e = decode(w, r, &b); e != nil {
		problem(w, e)
		return
	}
	if len(strings.TrimSpace(b.Name)) < 3 || len(b.Name) > 100 || !slugPattern.MatchString(b.Slug) {
		problem(w, fail(400, "Choose a name and a 3–50 character lowercase URL slug."))
		return
	}
	tx, e := a.DB.Begin(r.Context())
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	var id string
	e = tx.QueryRow(r.Context(), "INSERT INTO organizations(name,slug) VALUES($1,$2) RETURNING id::text", strings.TrimSpace(b.Name), b.Slug).Scan(&id)
	if e == nil {
		_, e = tx.Exec(r.Context(), "INSERT INTO memberships(org_id,user_id,role) VALUES($1,$2,'owner')", id, user)
	}
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		problem(w, fail(409, "That organization could not be created. Its URL slug may already be in use."))
		return
	}
	write(w, 201, map[string]string{"id": id})
}
func (a *App) settings(w http.ResponseWriter, r *http.Request) {
	tx, _, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	if role == "borrower" {
		problem(w, fail(403, "Manager access is required."))
		return
	}
	var b struct {
		Name     string `json:"name"`
		Timezone string `json:"timezone"`
		Approval bool   `json:"approval_required"`
		Max      int    `json:"max_duration_hours"`
	}
	if e = decode(w, r, &b); e != nil {
		problem(w, e)
		return
	}
	_, zoneErr := time.LoadLocation(b.Timezone)
	if len(b.Name) < 3 || len(b.Name) > 100 || b.Max < 1 || b.Max > 24*30 || zoneErr != nil {
		problem(w, fail(400, "Use a name, valid IANA timezone, and duration from 1 to 720 hours."))
		return
	}
	// Organization metadata is not a tenant table; UPDATE is scoped explicitly after membership verification.
	tx.Rollback(r.Context())
	_, e = a.DB.Exec(r.Context(), "UPDATE organizations SET name=$2,timezone=$3,approval_required=$4,max_duration_hours=$5 WHERE id=$1", r.PathValue("org"), b.Name, b.Timezone, b.Approval, b.Max)
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, map[string]string{"status": "updated"})
}

type AssetInput struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Tag         string `json:"tag"`
	Location    string `json:"location"`
	Icon        string `json:"icon"`
	Enabled     bool   `json:"enabled"`
}

func validAsset(b AssetInput) bool {
	return len(strings.TrimSpace(b.Name)) >= 2 && len(b.Name) <= 100 && len(b.Category) > 0 && len(b.Category) <= 60 && len(b.Description) <= 1500 && len(b.Tag) > 0 && len(b.Tag) <= 50 && len(b.Location) > 0 && len(b.Location) <= 150 && strings.Contains("|camera|audio|light|tripod|tent|drill|package|", "|"+b.Icon+"|")
}
func (a *App) saveAsset(w http.ResponseWriter, r *http.Request) {
	tx, _, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	if role == "borrower" {
		problem(w, fail(403, "Manager access is required."))
		return
	}
	var b AssetInput
	if e = decode(w, r, &b); e != nil {
		problem(w, e)
		return
	}
	if !validAsset(b) {
		problem(w, fail(400, "Provide a name, category, unique tag, location, and supported icon."))
		return
	}
	id := r.PathValue("asset")
	if id == "" {
		e = tx.QueryRow(r.Context(), "INSERT INTO assets(org_id,name,category,description,tag,location,icon,enabled) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text", r.PathValue("org"), b.Name, b.Category, b.Description, b.Tag, b.Location, b.Icon, b.Enabled).Scan(&id)
	} else {
		tag, err := tx.Exec(r.Context(), "UPDATE assets SET name=$2,category=$3,description=$4,tag=$5,location=$6,icon=$7,enabled=$8 WHERE id=$1", id, b.Name, b.Category, b.Description, b.Tag, b.Location, b.Icon, b.Enabled)
		e = err
		if e == nil && tag.RowsAffected() == 0 {
			e = fail(404, "Item not found.")
		}
	}
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, map[string]string{"id": id})
}
func (a *App) importCSV(w http.ResponseWriter, r *http.Request) {
	tx, _, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	if role == "borrower" {
		problem(w, fail(403, "Manager access is required."))
		return
	}
	var b struct {
		CSV string `json:"csv"`
	}
	if e = decode(w, r, &b); e != nil {
		problem(w, e)
		return
	}
	reader := csv.NewReader(strings.NewReader(b.CSV))
	headers, e := reader.Read()
	if e != nil || strings.Join(headers, ",") != "name,category,description,tag,location,icon" {
		problem(w, fail(400, "CSV header must be name,category,description,tag,location,icon"))
		return
	}
	count := 0
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(row) != 6 || count >= 100 {
			problem(w, fail(400, "Use valid CSV with at most 100 items and six columns."))
			return
		}
		v := AssetInput{row[0], row[1], row[2], row[3], row[4], row[5], true}
		if !validAsset(v) {
			problem(w, fail(400, "An inventory row has missing or invalid values. No rows were imported."))
			return
		}
		_, e = tx.Exec(r.Context(), "INSERT INTO assets(org_id,name,category,description,tag,location,icon) VALUES($1,$2,$3,$4,$5,$6,$7)", r.PathValue("org"), v.Name, v.Category, v.Description, v.Tag, v.Location, v.Icon)
		if e != nil {
			problem(w, fail(409, "Inventory tags must be unique. No rows were imported."))
			return
		}
		count++
	}
	if e = tx.Commit(r.Context()); e != nil {
		problem(w, e)
		return
	}
	write(w, 200, map[string]int{"imported": count})
}
func (a *App) exportOrg(w http.ResponseWriter, r *http.Request) {
	tx, _, role, e := a.tenant(r)
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	if role == "borrower" {
		problem(w, fail(403, "Manager access is required."))
		return
	}
	data := map[string]any{"schema_version": 3, "exported_at": time.Now().UTC()}
	for _, table := range []string{"assets", "reservations", "events", "notifications"} {
		var rows []json.RawMessage
		rows, e = queryJSON(r.Context(), tx, "SELECT * FROM "+table)
		if e != nil {
			problem(w, e)
			return
		}
		data[table] = rows
	}
	w.Header().Set("Content-Disposition", `attachment; filename="commongear-export.json"`)
	write(w, 200, data)
}
func (a *App) invite(w http.ResponseWriter, r *http.Request) {
	user, e := a.actor(r)
	if e != nil {
		problem(w, e)
		return
	}
	var role string
	e = a.DB.QueryRow(r.Context(), "SELECT role FROM memberships WHERE org_id=$1 AND user_id=$2", r.PathValue("org"), user).Scan(&role)
	if e != nil || role != "owner" && role != "manager" {
		problem(w, fail(403, "Manager access is required."))
		return
	}
	var b struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if e = decode(w, r, &b); e != nil {
		problem(w, e)
		return
	}
	b.Email = strings.ToLower(strings.TrimSpace(b.Email))
	if !strings.Contains(b.Email, "@") || len(b.Email) > 254 || (b.Role != "borrower" && b.Role != "manager") {
		problem(w, fail(400, "Provide an email address and borrower or manager role."))
		return
	}
	value := token()
	_, e = a.DB.Exec(r.Context(), "INSERT INTO invitations(token_hash,org_id,email,role,expires_at) VALUES($1,$2,$3,$4,now()+interval '7 days')", tokenHash(value), r.PathValue("org"), b.Email, b.Role)
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 201, map[string]string{"token": value, "expires_in": "7 days", "instructions": "Share privately with the named recipient. They must sign in with this verified email."})
}
func (a *App) acceptInvite(w http.ResponseWriter, r *http.Request) {
	user, e := a.actor(r)
	if e != nil {
		problem(w, e)
		return
	}
	var b struct {
		Token string `json:"token"`
	}
	if e = decode(w, r, &b); e != nil {
		problem(w, e)
		return
	}
	if len(b.Token) != 64 {
		problem(w, fail(400, "Invalid invitation."))
		return
	}
	tx, e := a.DB.Begin(r.Context())
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback(r.Context())
	var org, role string
	e = tx.QueryRow(r.Context(), `UPDATE invitations SET used_at=now() WHERE token_hash=$1 AND used_at IS NULL AND expires_at>now() AND email=(SELECT email FROM users WHERE id=$2) RETURNING org_id::text,role`, tokenHash(b.Token), user).Scan(&org, &role)
	if e != nil {
		problem(w, fail(403, "Invitation expired, already used, or belongs to another email address."))
		return
	}
	_, e = tx.Exec(r.Context(), "INSERT INTO memberships(org_id,user_id,role) VALUES($1,$2,$3) ON CONFLICT(org_id,user_id) DO NOTHING", org, user, role)
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		problem(w, e)
		return
	}
	write(w, 200, map[string]string{"org_id": org})
}

var _ = pgx.ErrNoRows
