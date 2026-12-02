
ALTER TABLE users ADD COLUMN IF NOT EXISTS oidc_issuer text;
ALTER TABLE users ADD COLUMN IF NOT EXISTS oidc_subject text;
CREATE UNIQUE INDEX IF NOT EXISTS users_identity ON users(oidc_issuer,oidc_subject);
CREATE TABLE IF NOT EXISTS sessions(token_hash text PRIMARY KEY,user_id uuid NOT NULL REFERENCES users(id),expires_at timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS oauth_flows(state_hash text PRIMARY KEY,nonce text NOT NULL,verifier text NOT NULL,expires_at timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS invitations(token_hash text PRIMARY KEY,org_id uuid NOT NULL REFERENCES organizations(id),email text NOT NULL,role text NOT NULL CHECK(role IN ('manager','borrower')),expires_at timestamptz NOT NULL,used_at timestamptz);
DO $$ BEGIN IF NOT EXISTS(SELECT FROM pg_roles WHERE rolname='commongear_runtime') THEN CREATE ROLE commongear_runtime NOLOGIN; END IF; END $$;
GRANT commongear_tenant TO commongear_runtime;
GRANT USAGE ON SCHEMA public TO commongear_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON sessions,oauth_flows TO commongear_runtime;
GRANT SELECT,INSERT,UPDATE ON users,organizations,memberships,invitations TO commongear_runtime;
GRANT SELECT ON schema_migrations TO commongear_runtime;
