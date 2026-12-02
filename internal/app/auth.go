package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type Auth struct {
	Verifier  *oidc.IDTokenVerifier
	OAuth     oauth2.Config
	Issuer    string
	PublicURL string
}

func token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func tokenHash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func NewAuth(ctx context.Context) (*Auth, error) {
	public := strings.TrimRight(os.Getenv("PUBLIC_URL"), "/")
	issuer := os.Getenv("OIDC_ISSUER")
	id := os.Getenv("OIDC_CLIENT_ID")
	secret := os.Getenv("OIDC_CLIENT_SECRET")
	u, e := url.Parse(public)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("PUBLIC_URL must be an HTTPS origin")
	}
	v, e := url.Parse(issuer)
	if e != nil || v.Scheme != "https" || v.Host == "" || id == "" || secret == "" {
		return nil, errors.New("configure HTTPS OIDC_ISSUER, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET")
	}
	p, e := oidc.NewProvider(ctx, issuer)
	if e != nil {
		return nil, fmt.Errorf("OIDC discovery: %w", e)
	}
	return &Auth{Verifier: p.Verifier(&oidc.Config{ClientID: id}), Issuer: issuer, PublicURL: public, OAuth: oauth2.Config{ClientID: id, ClientSecret: secret, Endpoint: p.Endpoint(), RedirectURL: public + "/auth/callback", Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}}, nil
}
func (a *App) sessionActor(r *http.Request) (string, error) {
	cookie, e := r.Cookie("__Host-commongear")
	if e != nil {
		return "", fail(401, "Sign in to continue.")
	}
	var user string
	e = a.DB.QueryRow(r.Context(), "SELECT user_id::text FROM sessions WHERE token_hash=$1 AND expires_at>now()", tokenHash(cookie.Value)).Scan(&user)
	if e != nil {
		return "", fail(401, "Your session expired. Please sign in again.")
	}
	return user, nil
}
func cookie(w http.ResponseWriter, name, value string, max int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: max})
}
func (a *App) authRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		write(w, 200, map[string]any{"demo": a.Demo, "login_url": "/auth/login"})
	})
	m.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		user, e := a.actor(r)
		if e != nil {
			problem(w, e)
			return
		}
		var name, email string
		e = a.DB.QueryRow(r.Context(), "SELECT name,email FROM users WHERE id=$1", user).Scan(&name, &email)
		if e != nil {
			problem(w, e)
			return
		}
		write(w, 200, map[string]string{"id": user, "name": name, "email": email})
	})
	m.HandleFunc("GET /auth/login", func(w http.ResponseWriter, r *http.Request) {
		if a.Auth == nil {
			problem(w, fail(404, "Use the demo identity selector for this local demo."))
			return
		}
		state, nonce, verifier := token(), token(), oauth2.GenerateVerifier()
		_, e := a.DB.Exec(r.Context(), "INSERT INTO oauth_flows(state_hash,nonce,verifier,expires_at) VALUES($1,$2,$3,now()+interval '10 minutes')", tokenHash(state), nonce, verifier)
		if e != nil {
			problem(w, e)
			return
		}
		cookie(w, "__Host-commongear-flow", state, 600)
		http.Redirect(w, r, a.Auth.OAuth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
	})
	m.HandleFunc("GET /auth/callback", a.callback)
	m.HandleFunc("POST /auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, e := r.Cookie("__Host-commongear"); e == nil {
			a.DB.Exec(r.Context(), "DELETE FROM sessions WHERE token_hash=$1", tokenHash(c.Value))
		}
		cookie(w, "__Host-commongear", "", -1)
		write(w, 200, map[string]string{"status": "signed_out"})
	})
}
func (a *App) callback(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		problem(w, fail(404, "Authentication is disabled in demo mode."))
		return
	}
	state := r.URL.Query().Get("state")
	c, e := r.Cookie("__Host-commongear-flow")
	if e != nil || len(state) != 64 || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		problem(w, fail(400, "Login could not be verified. Start again."))
		return
	}
	cookie(w, "__Host-commongear-flow", "", -1)
	var nonce, verifier string
	e = a.DB.QueryRow(r.Context(), "DELETE FROM oauth_flows WHERE state_hash=$1 AND expires_at>now() RETURNING nonce,verifier", tokenHash(state)).Scan(&nonce, &verifier)
	if e != nil {
		problem(w, fail(400, "Login expired or was already used. Start again."))
		return
	}
	authToken, e := a.Auth.OAuth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(verifier))
	if e != nil {
		problem(w, fail(401, "Sign-in failed. Start again."))
		return
	}
	raw, ok := authToken.Extra("id_token").(string)
	if !ok {
		problem(w, fail(401, "The identity provider did not return a verified identity."))
		return
	}
	id, e := a.Auth.Verifier.Verify(r.Context(), raw)
	if e != nil || id.Nonce != nonce {
		problem(w, fail(401, "Identity verification failed."))
		return
	}
	var claims struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	if e = id.Claims(&claims); e != nil || !claims.Verified || claims.Email == "" {
		problem(w, fail(401, "A verified email address is required."))
		return
	}
	if claims.Name == "" {
		claims.Name = claims.Email
	}
	var user string
	e = a.DB.QueryRow(r.Context(), `INSERT INTO users(name,email,oidc_issuer,oidc_subject) VALUES($1,$2,$3,$4) ON CONFLICT(oidc_issuer,oidc_subject) DO UPDATE SET name=EXCLUDED.name RETURNING id::text`, claims.Name, strings.ToLower(claims.Email), a.Auth.Issuer, id.Subject).Scan(&user)
	if e != nil {
		problem(w, fail(409, "This email is already linked to a different identity. Contact the administrator."))
		return
	}
	value := token()
	_, e = a.DB.Exec(r.Context(), "INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,$2,now()+interval '12 hours')", tokenHash(value), user)
	if e != nil {
		problem(w, e)
		return
	}
	cookie(w, "__Host-commongear", value, 43200)
	http.Redirect(w, r, "/", http.StatusFound)
}
