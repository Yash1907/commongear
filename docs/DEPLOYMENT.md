# Deployment

Local demo is ready for development. Real hosting and identity-provider configuration need a
pilot rehearsal. The container recipe has not been executed on the original machine (no Docker).

## Production identity and database

1. Provision PostgreSQL 18, create a dedicated database, and take a backup.
2. Run `DATABASE_URL=<admin connection> go run ./cmd/migrate` once per release.
3. Create a separate LOGIN role with a unique secret password and membership in
   `commongear_runtime`; never give it SUPERUSER, BYPASSRLS or table ownership.
   Set the runtime DATABASE_URL to that login. Admin credentials are not retained by the API.
4. Register a confidential OIDC application with an HTTPS issuer and verified-email claims.
   Callback: `https://your-domain/auth/callback`.
5. Set `DEMO_MODE=false`, `PUBLIC_URL=https://your-domain`, `OIDC_ISSUER`,
   `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `DATABASE_URL`, `ADDR=0.0.0.0:8080`.
6. Serve built `web/dist` through `STATIC_DIR` or proxy the frontend and `/api` + `/auth`
   to the Go server on the same origin. Terminate HTTPS at a trusted reverse proxy and preserve Host.
7. Verify login, invitation, reservation, logout, tenant boundaries and secure cookies before use.

The API refuses a privileged production database login or incomplete OIDC configuration.
Secrets belong in the deployment secret store or ignored environment files, never repository files.
An organization's invitation token should only be shared privately with the named recipient.

## Backup and restore

Use PostgreSQL `pg_dump --format=custom` to an access-controlled backup destination. Restore
with `pg_restore` into a **new** database and verify item/reservation counts, audit history,
permissions and application health before changing the runtime connection. Rehearse this before
onboarding real users. The JSON export is an archive, not a full database restore mechanism.

## Limits requiring follow-up

Configure request throttling at the reverse proxy before public signup. Run dependency/security
checks and a real-provider authentication test. Add backup retention, availability monitoring,
expired-session cleanup, ownership transfer, and external mail only when their behavior is verified.
No external deployment or recurring paid resource is created by this repository.
