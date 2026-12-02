# Status - December 2, 2026

## Implemented
- Go/PostgreSQL API with versioned, checksum-checked migrations.
- Three synthetic organizations, configurable approval/duration and per-organization assets.
- Booking, cancellation, approval, checkout, return, waitlist/offer acceptance and expiration.
- Database exclusion constraint, idempotency fingerprints, transaction-local tenant RLS.
- Durable outbox and deduplicated in-app updates.
- OIDC production path and hashed opaque sessions, with loopback-only demo mode.
- Organization creation, email-bound invitation, inventory editing/pausing, atomic CSV import and JSON export.
- Responsive React interface and manager screens.

## Verified locally
- Real PostgreSQL integration tests: competing and duplicate bookings, adjacent intervals,
  tenant reads/writes, borrower authorization, waitlist expiry, rollback/outbox replay and migrations.
- Go 1.27.4 and updated dependencies: govulncheck reports no reachable vulnerabilities.
- Signed-token local OIDC fixture: issuer/audience/signature/nonce, PKCE, state binding/replay,
  secure cookie attributes, session hashing and logout.
- Desktop/mobile Chrome: booking/cancellation, organization-specific policies, inventory editing,
  maintenance pausing and settings; automated accessibility scans on catalog, drawer and settings.

## Not yet verified / remaining
- Real identity-provider configuration, real HTTPS deployment and live club pilot.
- Manual screen-reader/user study; automated scans are not a WCAG conformance certificate.
- Database backup/restore rehearsal and operational monitoring at a hosted deployment.
- Scheduled maintenance ranges, training requirements, pickup windows, multi-item kits and photos.
- External email delivery, timed reminders, membership removal/owner handover and full audit of admin actions.
- Representative sustained load and systematic worker/process-kill tests beyond transaction rollback.
- Small opt-in loopback benchmark is recorded in docs/benchmarks/local.json; it is not a capacity claim.

No real organization adoption, interview outcomes or production performance claims are made.
