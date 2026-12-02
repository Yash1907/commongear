# Architecture

```mermaid
flowchart LR
    UI[React browser] --> API[Go HTTP API]
    OIDC[OIDC provider] --> API
    API --> PG[(PostgreSQL)]
    Worker[Go worker] --> PG
    PG --> Updates[In-app notifications]
```

One repository, one database, one API and one worker loop. The loop currently runs in the API
process; worker ticks can be called independently in tests. No broker, Kubernetes or vector DB.

## Organization isolation

Identity comes from a server-side session, or an explicit local demo identity. Membership is
verified before entering a tenant transaction. The transaction executes `SET LOCAL ROLE
commongear_tenant` and transaction-local `app.org_id`. Assets, reservations, events, idempotency,
outbox and notifications all enforce RLS with that setting. Composite foreign keys tie asset
and reservation references to the same organization. The application runtime has no direct
domain-table privileges outside its scoped role. Never use an owner/superuser as production runtime.

Global identities, organization metadata, memberships and invitations are handled through
fixed, authenticated endpoints. They are not governed by tenant RLS. Their authorization belongs
to the application layer and is tested independently.

## Reservation correctness

An exclusion constraint rejects overlapping `[start,end)` allocations per organization and
asset for pending, confirmed, checked-out and offered states. Adjacent intervals are allowed.
Each command locks the asset before locking its reservation. Booking replays first take an
advisory lock scoped to organization + user + idempotency key, then inspect a fingerprinted
replay record. Lock ordering is shared with the worker to reduce deadlocks.

Waitlist rows do not occupy time. The worker offers the oldest eligible matching row once a
slot is free; the offer reserves that interval for at most 30 minutes, bounded by pickup time.
No strict fairness is promised across different requested intervals. Cancelling or expiring
an offer releases its allocation. Late offers cannot be accepted. Delayed cleanup is conservative:
it may delay availability, but cannot permit overlapping bookings.

Overdue physical loans are flagged. New bookings are blocked until return is recorded, and a
manager cannot check out another reservation while the asset remains physically on loan.
Manager checkout is permitted only during the reservation interval. Existing reservations may
require manual intervention if an earlier borrower is late; the app does not pretend to solve
physical return guarantees.

## State transitions

`pending -> confirmed -> checked_out -> returned`

`waitlisted -> offered -> confirmed` (or pending if approval is required)

Pending/confirmed/waitlisted/offered may be cancelled. Past reservations and expired offers
are expired by the worker. Checked-out loans are never automatically marked returned.

Events and outbox rows are written in the same transaction. Notification insertion is unique
by event ID and committed atomically with outbox acknowledgment. The tested rollback/retry
behavior prevents phantom and duplicate in-app notifications. External email is not implemented.

## Authentication

OIDC discovery, signature/issuer/audience checks, verified email, nonce, PKCE and browser-bound
single-use state. Opaque session cookies use Secure/HttpOnly/SameSite=Lax, and only hashes are
stored. Tokens are not stored in browser localStorage. Production requires HTTPS and rejects
superuser/BYPASSRLS connections. Demo headers are ignored outside explicitly enabled demo mode.

## Migrations

Embedded SQL files have ordered versions and SHA-256 checksums, applied transactionally under
an advisory lock. Line endings are normalized for Windows/Linux portability; legacy CRLF-only hashes are adopted. Applied content cannot be edited silently; add a new migration. Production
migrations run via `go run ./cmd/migrate` with admin credentials; runtime uses a separate login.
