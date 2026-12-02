# CommonGear

Shared equipment, in good hands.

An open-source equipment reservation and lending application for small organizations.
React + TypeScript, Go, PostgreSQL. No AI inference is required to use the application.

![CommonGear catalog](docs/screenshots/desktop.png)

## Current state

Working local application, with a production OIDC path tested against a signed-token fixture.
Real organizations, real identity providers, and public hosting have **not** been piloted.
All people and organizations in the demo are synthetic.

- Browse equipment, choose dates, reserve, cancel, join waitlists and accept offers.
- Manager approval, checkout and return, inventory editing and maintenance pausing.
- Organization creation, email-bound invitations, borrowing policies, CSV inventory import and JSON export.
- PostgreSQL exclusion constraints prevent overlapping active allocations.
- Idempotency keys recover duplicate booking requests. Durable outbox delivers deduplicated in-app updates.
- Tenant-scoped transactions use a restricted role and PostgreSQL row-level security.
- Responsive UI with keyboard-operable booking dialog, focus restoration and automated accessibility checks.

## Run locally

Install Go 1.27.4+, Node 22.12+ and PostgreSQL 18 (or Docker for the database).

```sh
docker compose up -d db
# Windows PowerShell:
$env:DATABASE_URL='postgres://commongear:commongear@127.0.0.1:5432/commongear?sslmode=disable'
$env:DEMO_MODE='true'
go run ./cmd/commongear
# In another terminal:
cd web
npm ci
npm run dev
```

Open http://127.0.0.1:5173. Choose a demo identity to try borrower and manager flows.
The demo API binds only to loopback. Do not expose its Vite development server publicly.
On the original Windows development machine, `scripts/dev.ps1` uses the ignored portable
PostgreSQL runtime at `.local/postgres/` and starts the app with hidden background processes.
Use `scripts/stop.ps1` to stop only those recorded project processes.

For macOS/Linux, use `export DATABASE_URL=...` and `export DEMO_MODE=true` before `go run`.
The local demo automatically applies migrations and inserts synthetic data idempotently.
Production uses separate migration credentials and verified OIDC sessions; see [deployment](docs/DEPLOYMENT.md).

## Verify

```sh
go test ./...
# Point only at a disposable DB. These integration tests TRUNCATE their fixture tables.
TEST_DATABASE_URL='postgres://.../commongear_test?sslmode=disable' go test ./... -v
cd web
npm ci
npm run build
# API on :8080 and frontend on :5173 must be running.
npx playwright install chromium
BROWSER_CHANNEL=chromium npm run test:e2e
```

PowerShell: set `$env:TEST_DATABASE_URL='...'` before `go test`; set
`$env:BROWSER_CHANNEL='chromium'` before browser tests. Chrome is the default local channel.
CI runs the real database tests and desktop/mobile browser tests.

The concurrent-request test sends 100 competing bookings: exactly one succeeds.
A separate 30-request replay test checks that only one reservation is persisted.
The OIDC fixture verifies a signed identity flow; the restricted-runtime test exercises
an actual non-owner database login.
These are correctness tests, not a production-scale throughput claim.

## Architecture and scope

- [Architecture and invariants](docs/ARCHITECTURE.md)
- [Implemented, tested, and remaining work](docs/STATUS.md)
- [Development and pilot plan](docs/PLAN.md)
- [Pilot discovery guide](docs/PILOT.md)
- [API contract](docs/openapi.yaml)

Inventory is tracked per physical asset. Quantity pools, equipment kits, payments, training
certifications, scheduled maintenance windows, and external email delivery remain future work.
CSV import is atomic, limited to 100 rows / a 16 KB request, and accepts the header
`name,category,description,tag,location,icon`. Existing tags are rejected rather than overwritten.
Data exports are organization archives; PostgreSQL backups provide disaster recovery.

## Local measurements

`python scripts/benchmark.py --run --requests 100 --workers 20` exercises competing bookings
and idempotent replays against the loopback demo, then cancels its reservations and pauses its
synthetic asset. [Recorded results](docs/benchmarks/local.json) include latency, client overhead,
environment and limitations. A small local test does not establish production capacity.
