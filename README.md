# Kuncika Car-Rental API (`go-rent`)

Backend API for the **Kuncika** car-rental platform written in **Go** (**Gin** + **pgx** + **PostgreSQL**). One API serves three clients: customers, operations admins, and management/superadmin.

> **Related repositories**
> - **Customer Storefront:** [`go-rent-web`](https://github.com/Razzaq44/go-rent-web) (Next.js + TypeScript)
> - **Back Office & Reports:** [`go-rent-admin`](https://github.com/Razzaq44/go-rent-admin) (Vite + React + TypeScript)

The full HTTP contract lives in [`api/docs/openapi.yaml`](api/docs/openapi.yaml). A running server exposes:
- **Interactive API Reference (Scalar):** `GET /docs` *(loads viewer script from jsDelivr)*
- **Raw OpenAPI Spec:** `GET /openapi.yaml`

---

## What It Does

- **Catalog & Pricing:** Browse cars, filter by category, seats, transmission, price, and date availability. Supports Traveloka-style separate daily pricing per car: **Self-drive** (`daily_rate`, `24h`) and **With a driver** (`with_driver_daily_rate`, `until 23:59`).
- **Bookings & Handovers:** 15-minute holds (`held`), Midtrans Snap payments, automatic expiration sweeper, pickup handover (odometer, fuel, signed pickup note photo, non-member deposit), return handover (late fee + `driver_overtime_fee`), completion, cancellation with tiered refund rules, driver reassignment, and manual refunds.
- **Fleet & Drivers:** Car management with Supabase Storage photos and maintenance blocks; driver management with private KTP/SIM document uploads, completeness validation, and leave blocks.
- **Membership:** Customer membership applications (`submitted` → `survey` → `verification` → `active` / `rejected` / `revoked`) with document uploads and email notifications; active members waive the non-member security deposit.
- **Promotions, Vouchers & Banners:** Automatic percentage/fixed promotions, flash sales with quota/end-time, voucher codes, car/category scoping, stackable `combinable` rules, and `16:5` storefront promo banners.
- **Commission & Settlement:** Append-only `commission_entries` ledger (`accrual` & `reversal`) per payment method (`mdr_bps` + `commission_bps` + `flat_fee`), partner settlement statements (`issued`, `paid`, `void`, `overdue`), and entry-level payout tracking (`statement_id`, `statement_status`, `paid_at`, `payment_reference`).
- **Reports & Settings:** Sales, daily/weekly/monthly revenue, fleet utilization, top cars, self-drive vs with-driver, and settlement reports; typed runtime settings registry and role-based permission management (`role_permissions`) with audit logs.
- **Accounts & Security:** Registration, JWT + refresh tokens, email verification, password reset via SMTP, brute-force lockouts, idempotent booking retries (`Idempotency-Key`), random UUID `public_id`s on all external resources, and superadmin staff account management (`GET`/`POST /api/v1/admin/staff`).

---

## Architecture & Key Invariants

### Booking Lifecycle & Double-Booking Prevention

```text
held ──pay──▶ confirmed ──pickup──▶ picked_up ──return──▶ returned ──▶ completed
  │               │
  ├─ expire       └─ cancel ──▶ cancelled
  └─ cancel ──▶ cancelled
```

- **Database-enforced exclusivity:** `bookings` uses PostgreSQL exclusion constraints (`btree_gist`) on `(car_id, period)` and `(driver_id, period)` for active statuses (`held`, `confirmed`, `picked_up`), where `period` is a half-open `daterange` in WIB.
- **Deadlock-free locking:** Services lock rows in a fixed order (`user` → `car`/`booking` → `payment`) for rules constraints cannot express (hold limits, maintenance, driver leave, promotion quotas).
- **15-minute holds:** Expired holds are cleared both lazily inside booking transactions and every minute by a background sweeper.

### Payments (Midtrans Snap)

- `POST /bookings/{id}/pay` creates a Snap transaction matching the remaining hold window.
- `POST /webhooks/midtrans` verifies the SHA-512 signature, confirms *paid* status against the Midtrans API, ignores duplicates, and handles late payments: if the schedule is still free, the booking re-confirms; otherwise it enters the admin manual-refund review queue (`GET /admin/bookings?review=true`).

### Permissions, Settings & Security

- **Permission-gated routes:** Every endpoint checks a specific permission (`booking.cancel`, `report.revenue.read`, `commission.bill`, etc.). Staff permissions for `admin` and `management` are configurable at runtime via `PUT /admin/permissions/{role}` and audited in `access_audit`.
- **Typed runtime settings:** Business rules (`booking.code_prefix`, `booking.member_deposit`, `commission.rate_bps`, `commission.due_days`, `general.*`, `email.footer`) live in `internal/settings`, are validated atomically with advisory locks, and are audited in `settings_audit`.
- **Public UUIDs & Hardening:** Sequential integer IDs stay internal; APIs expose only random UUID `public_id`s. JSON bodies are capped at 1 MiB (5 MiB for uploads), responses carry security headers + `X-Request-ID`, and access logs omit query strings and bodies.

---

## Repository Layout

```text
api/
  cmd/
    api/               HTTP server (graceful shutdown, hold sweeper)
    migrate/           SQL migration runner (up / down)
    createuser/        CLI to create admin, management, or superadmin users
    bootstrap/         First-run partner setup (superadmin + initial settings)
  docs/                openapi.yaml (embedded and served at /openapi.yaml)
  internal/
    app/               Router, server lifecycle, and integration tests
    auth/ car/ booking/ payment/ fleet/ report/   handler → service → repository
    commission/        Append-only ledger, MDR rates, and settlement statements
    mailer/ notify/    SMTP sender and booking lifecycle emails
    platform/          Config, errors, JWT, permissions, CORS, rate limiting
    settings/          Typed superadmin-managed business settings
  migrations/          Numbered plain SQL migrations (000001+)
scripts/
  provision.sh         Provision a standalone partner deployment on Linux
  upgrade.sh           Upgrade a partner deployment with backup & rollback
  backup.sh            Dump partner database and prune old backups
  restore.sh           Restore a partner database from backup
```

---

## Running Locally

### Prerequisites
- **Go 1.24+**
- **PostgreSQL 14+** with the `btree_gist` extension

### Setup & Start

```bash
cd api
cp .env.example .env            # fill DATABASE_URL and JWT_SECRET
go run ./cmd/migrate up
go run ./cmd/createuser -email admin@example.com -name "Admin" -role admin
go run ./cmd/api                # serves on :8080
```

### Key Environment Variables (`api/.env.example`)

| Variable | Purpose |
|---|---|
| `DATABASE_URL` | PostgreSQL connection string |
| `JWT_SECRET` | Minimum 32 characters (placeholder rejected) |
| `MIDTRANS_SERVER_KEY`, `MIDTRANS_SIGNATURE_KEY` | Snap API calls and webhook SHA-512 verification |
| `MIDTRANS_BASE_URL`, `MIDTRANS_API_URL` | Defaults to Midtrans Sandbox; switch to production hosts when live |
| `SUPABASE_URL`, `SUPABASE_SERVICE_KEY`, `SUPABASE_BUCKET` | Public bucket for car & promo banner photos |
| `SUPABASE_PRIVATE_BUCKET`, `PRIVATE_STORAGE_DIR` | Private storage for driver KTP/SIM & signed pickup notes (`PRIVATE_STORAGE_DIR` is dev-only) |
| `CORS_ALLOWED_ORIGINS`, `TRUSTED_PROXIES` | Allowed frontend origins (e.g. `http://localhost:3000,http://localhost:5174`) and reverse proxy IPs |
| `APP_URL` | Frontend base URL used in password-reset and email-verification links |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Outgoing mail via STARTTLS or local Mailpit; empty `SMTP_HOST` disables sending |
| `RATE_LIMIT_AUTH_PER_MINUTE`, `RATE_LIMIT_WRITE_PER_MINUTE`, `LOGIN_FAILURES_ALLOWED` | Rate limits and brute-force lockout threshold (default 5 failures → 15m lock) |

### Docker Compose

```bash
JWT_SECRET=$(openssl rand -hex 32) docker compose up --build
docker compose run --rm api createuser -email admin@example.com -name Admin -role admin
```

---

## Operations & Deployment

### Vercel Serverless

- Serverless entrypoint in `api/api/index.go` with routing and cron jobs configured in `vercel.json`.
- Set `DATABASE_URL` (PostgreSQL / Supabase), `JWT_SECRET`, `APP_URL`, `CORS_ALLOWED_ORIGINS`, `CRON_SECRET`, and Midtrans/Supabase/SMTP variables in Vercel Project Settings.

### Provisioning a Partner

Each partner runs as an isolated standalone deployment via `scripts/provision.sh`:

```bash
bash scripts/provision.sh acme \
  --superadmin-email owner@acme.com --admin-email admin@acme.com \
  --settings api/internal/app/testdata/profiles/strict.json \
  --env-file acme.env --domain api.acme.com
```

- Creates `/opt/rentcar/<slug>` with generated DB credentials, `JWT_SECRET`, optional Caddy HTTPS (`--domain`), and optional daily backup cron (`--install-cron`).
- Supports `--image` to deploy a prebuilt release image from `ghcr.io`.

### Releases, Upgrades, Backups & Restores

```bash
# Upgrade with automatic pre-upgrade backup and rollback on failure
bash scripts/upgrade.sh acme --image ghcr.io/<owner>/rentcar-api:v1.2.0

# Backups & restores
bash scripts/backup.sh acme
bash scripts/backup.sh acme --keep 30 --dest /mnt/offsite/acme
bash scripts/restore.sh acme /opt/rentcar/acme/backups/backup-<time>.sql.gz --yes
```

---

## Tests

```bash
# Requires PostgreSQL running (default localhost:54330, override with TEST_ADMIN_DATABASE_URL)
cd api && go test ./...
```

- **OpenAPI contract validation:** Every integration test response is validated against `openapi.yaml`, and a guard test checks route parity.
- **Permission & concurrency tests:** Verifies `x-permission` enforcement per role and races concurrent bookings, holds, drivers, cancellations, and webhooks.
- **Partner profiles:** `TEST_PROFILE=<name> go test ./...` runs the suite against profile presets in `api/internal/app/testdata/profiles/`.
- **Migrations:** `000001_init` is checksum-locked; tests migrate all numbered migrations up and down twice.

---

## Known Limits

- **Operations scripts:** `provision.sh`, `upgrade.sh`, `backup.sh`, and `restore.sh` are tested in CI (`provision` job), not yet exercised on a live production VPS.
- **External services:** Midtrans, Supabase Storage, and SMTP are tested against local/fake servers in integration tests.
- **Rate limiting:** Stored in memory per API instance; multi-instance deployments require a shared store.
- **Refunds & Statements:** Refund rules and settlement statements are tracked in the ledger/database, while bank transfers are executed manually and recorded via the admin API/UI.
