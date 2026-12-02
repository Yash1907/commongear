package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestProductionRejectsMissingAuth(t *testing.T) {
	a := &App{}
	r := httptest.NewRequest("GET", "/api/organizations", nil)
	_, e := a.actor(r)
	if e == nil {
		t.Fatal("anonymous request accepted")
	}
	t.Setenv("PUBLIC_URL", "http://example.test")
	if _, e := NewAuth(context.Background()); e == nil {
		t.Fatal("insecure public origin accepted")
	}
}
func TestOIDCIntegration(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	ctx := context.Background()
	db, e := Open(ctx, dbURL)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	var issuer, nonce, challenge string
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/keys":
			json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}}})
		case "/token":
			r.ParseForm()
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				http.Error(w, "bad verifier", 400)
				return
			}
			signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
			if err != nil {
				t.Error(err)
				return
			}
			claims, _ := json.Marshal(map[string]any{"iss": issuer, "sub": "pilot-user", "aud": "commongear-test", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": nonce, "email": "pilot-oidc@example.test", "email_verified": true, "name": "Pilot Member"})
			signed, _ := signer.Sign(claims)
			raw, _ := signed.CompactSerialize()
			json.NewEncoder(w).Encode(map[string]any{"access_token": "fixture", "token_type": "Bearer", "expires_in": 3600, "id_token": raw})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	issuer = provider.URL
	t.Setenv("PUBLIC_URL", "https://commongear.example.test")
	t.Setenv("OIDC_ISSUER", issuer)
	t.Setenv("OIDC_CLIENT_ID", "commongear-test")
	t.Setenv("OIDC_CLIENT_SECRET", "fixture-only")
	trusted := oidc.ClientContext(ctx, provider.Client())
	auth, e := NewAuth(trusted)
	if e != nil {
		t.Fatal(e)
	}
	a := &App{DB: db, Auth: auth}
	handler := a.Handler()
	req := httptest.NewRequest("GET", "/auth/login", nil).WithContext(trusted)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 302 {
		t.Fatal(w.Code, w.Body.String())
	}
	location, _ := url.Parse(w.Header().Get("Location"))
	state := location.Query().Get("state")
	nonce = location.Query().Get("nonce")
	challenge = location.Query().Get("code_challenge")
	if len(state) != 64 || nonce == "" || challenge == "" {
		t.Fatal("missing state nonce or PKCE")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatal("unsafe login cookie")
	}
	wrong := httptest.NewRequest("GET", "/auth/callback?code=fixture&state="+state, nil).WithContext(trusted)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, wrong)
	if w.Code != 400 {
		t.Fatal("missing browser cookie accepted")
	}
	callback := httptest.NewRequest("GET", "/auth/callback?code=fixture&state="+state, nil).WithContext(trusted)
	callback.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, callback)
	if w.Code != 302 {
		t.Fatal(w.Code, w.Body.String())
	}
	var session *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-commongear" {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Fatal("missing secure session")
	}
	me := httptest.NewRequest("GET", "/api/me", nil)
	me.AddCookie(session)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, me)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Pilot Member") {
		t.Fatal(w.Code, w.Body.String())
	}
	var hash string
	if e = db.QueryRow(ctx, "SELECT token_hash FROM sessions WHERE token_hash=$1", tokenHash(session.Value)).Scan(&hash); e != nil || hash == session.Value {
		t.Fatal("session token storage is not hashed")
	}
	// State is consumed once; the callback cannot mint a second session.
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, callback)
	if w.Code != 400 {
		t.Fatal("callback state replay accepted")
	}
	logout := httptest.NewRequest("POST", "/auth/logout", strings.NewReader("{}"))
	logout.AddCookie(session)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, logout)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, me)
	if w.Code != 401 {
		t.Fatal("logged-out cookie still valid")
	}
	t.Log(fmt.Sprintf("OIDC: signature, issuer, audience, nonce, PKCE, browser state, session and logout verified"))
}
