# Rent-car

A car-rental backend written in Go (Gin + pgx + PostgreSQL), built as a portfolio project. One API serves three
kinds of clients: customers (storefront), admins (back office) and management (reports). Frontends are not built yet.

The whole HTTP surface is described in [`api/docs/openapi.yaml`](api/docs/openapi.yaml). A running server serves an
interactive reference (Scalar, with a built-in request client) at `GET /docs` and the raw spec at
`GET /openapi.yaml`. The page (Scalar) loads its viewer script from jsDelivr, so it needs internet access in the browser.

## What it does

- **Catalog:** browse cars, filter by category, seats, price and availability for a date range, see unavailable dates.
- **Booking:** hold a car for 15 minutes (self-drive or with a driver), pay through Midtrans Snap, cancel with a
  refund rule, see history.
- **Back office:** manage cars (photos upload to Supabase Storage), drivers, maintenance and driver leave, run the
  rental (pickup, return with late fee, complete), cancel, reassign drivers, record manual refunds.
- **Reports:** revenue per day, week or month, fleet utilisation, top cars, self-drive versus with-driver.
- **Accounts:** register, login, refresh, logout, profile, change password, forgot and reset password and email verification by SMTP. Staff accounts are created from the CLI and start verified.

## Design in brief

**Double-booking is prevented by the database, not by application checks.** `bookings` has PostgreSQL exclusion
constraints on `(car_id, period)` and `(driver_id, period)` where `status IN ('held','confirmed','picked_up')`, with
`period` a half-open `daterange`. Services add row locks (`SELECT ... FOR UPDATE` on user, then car) for the rules a
constraint cannot express (hold limit, maintenance and driver leave). The lock order is always user, car or booking,
then payment, so concurrent requests cannot deadlock.

**Holds expire lazily and by sweeper.** A booking is `held` for 15 minutes. Expired holds are marked `expired`
inside the booking transaction before inserting, and by a background sweeper every minute.

```
held ──pay──▶ confirmed ──pickup──▶ picked_up ──return──▶ returned ──▶ completed
  │               │
  ├─ expire       └─ cancel ──▶ cancelled
  └─ cancel ──▶ cancelled
```

**Payments (Midtrans Snap).** `POST /bookings/{id}/pay` creates a transaction whose amount comes from the booking and
whose expiry equals the remaining hold. The webhook `POST /webhooks/midtrans` verifies the SHA512 signature,
confirms a transition to *paid* with the Midtrans status API, ignores duplicates, never moves a payment backwards and
handles late payments: a payment after the hold lapsed re-confirms the booking if the schedule is still free,
otherwise the booking stays `expired`, the payment stays `paid` and the booking shows up in the admin review queue
(`GET /admin/bookings?review=true`) until an admin records a manual refund. Cancelling a booking cancels its pending
Midtrans transactions.

**Permissions, not roles.** Every route is guarded by one permission (`booking.cancel`, `report.revenue.read`, ...).
Roles (`customer`, `admin`, `management`, `superadmin`) are just sets of permissions. The customer set is fixed in `internal/platform/permission.go`, the superadmin holds every staff permission, and what `admin` and `management` may do is stored in the `role_permissions` table (seeded with the defaults) and edited by the superadmin through `GET /admin/permissions` and `PUT /admin/permissions/{role}` (each change, and each save or reset of the site colors, is recorded in `access_audit` and listed by `GET /admin/access-log`). Promotions and vouchers are managed apart with two permissions: a voucher is a promotion with a code, `voucher.manage` reaches vouchers and `promotion.manage` the codeless promotions, flash sales included (a flash sale needs an end time and a quota); both use the `/admin/promotions` routes, which answer 403 for the kind the caller may not manage. A promotion or voucher applies to all cars, to any set of car types, or to chosen cars (`scope` `all` or `selected`; `selected` takes `categories` and `car_ids`, which may be used together). A promotion and a voucher apply together only when both are `combinable`: the promotion first, then the voucher on what is left, and a booking records both (`promotion`, `voucher`, `voucher_discount_amount`), and `GET /admin/promotions/cars` lists the cars to choose from. The back office has a Cars page (list, add, edit, price, photos, maintenance, delete: `DELETE /admin/cars/{id}` or `POST /admin/cars/delete`, refused for a car bookings used) on the existing `/admin/cars` routes. Its first page reads `GET /admin/today/fleet` (`car.read`) and `GET /admin/today/queues` (`booking.read`); the change applies at once on the server that took it and at the next start on any other, since the table is read at startup. JWTs
carry only the role; `GET /me` returns the permissions for the UI.

**Promotions.** The `promotions` table holds both kinds of discount: a row with a `code` is a voucher the customer types, a row without one applies by itself (a sale, a flash sale when its window is short). A promotion has a name, a type (`percent`, 1 to 100, or `fixed`, rupiah off the whole rental), a window (`starts_at`, optional `ends_at`), an optional total number of uses (`max_redemptions`), an optional minimum rental length (`min_days`), an optional target (one `car_id` or one `category`, never both) and a status (`active` or `inactive`). Until the back office exists it is managed in the database; a sample is in `.dev/seed-promotions.sql`. One promotion applies per booking: the one with the largest discount among the running automatic promotions and the voucher code that was sent, a tie going to the voucher; a code that is unknown, expired, not started, inactive, used up, too short for its minimum or not for this car is refused with the reason under `details.voucher_code` instead of being ignored. The discount is taken from the whole rental (days times the daily rate plus the driver fee) and never exceeds it. The price is worked out in the database transaction that creates the booking, with the promotion rows locked, so a code limited to one use cannot be won twice at the same time; a booking that is cancelled or whose hold expires gives its use back. `bookings` keeps `subtotal_amount` (before the discount), `discount_amount`, `promotion_id` and `total_amount`, which is now the amount to pay: the Midtrans charge, the refund, the commission base and the reports all start from it, so the commission is taken on the price after the discount. `GET /cars/{slug}/quote` prices a rental before booking, and `CarSummary.promotion` carries the best automatic promotion running now so a list can show it. A discount is only compared with the car's own daily rate; the API never stores or invents a higher "was" price. The price order (`sort=price_asc|price_desc`) and the `price_min` and `price_max` filters use the daily price after the percentage promotions that are running and apply (a promotion with a `min_days` counts only when `from` and `to` are at least that long); fixed discounts, which come off the whole rental, and vouchers do not change it.

**Membership.** A customer applies through `/me/membership` (details plus photos of the KTP, KK, SIM, a selfie with the KTP, proof of work and, when the domicile differs from the KTP address, proof of residence). Staff move the application with `POST /admin/members/{id}/status`: submitted, survey, verification, active; it can be rejected with a reason and sent again, and a membership can be revoked. The applicant is emailed on survey, approval and rejection. A self-drive renter who is not an active member owes the deposit of the setting `booking.member_deposit`; pickup is refused without a `deposit_amount` covering it, and the return of a rental with a deposit is refused without `deposit_returned` (plus `deposit_note` when part is kept). The deposit is not a payment and carries no commission.

**Promotions and banners.** Promotions (automatic discounts and voucher codes) are managed through `GET`, `POST` and `PUT /admin/promotions` with the permission `promotion.manage` (the superadmin today; the permission, not the role name, is what the endpoints check). A promotion that no booking used can be deleted (`DELETE /admin/promotions/{id}`, or `POST /admin/promotions/delete` with up to 100 ids, which returns `deleted` and `skipped`); one that bookings used is refused with 409 `promotion_used` and is only set `inactive`. It may have one banner (`PUT` and `DELETE /admin/promotions/{id}/banner`: headline, text, an optional link and button label, a `position` and its own `status`), and `GET /storefront` returns the banners of the promotions that are live now whose banner is switched on, in `position` order, as `banners`; an empty list means none. A promotion is switched on or off with `PATCH /admin/promotions/{id}` (`status` only). A banner may carry an image: `POST /admin/promotions/{id}/banner/image` takes a JPEG or PNG up to 5 MB in the banner's standard shape, 16:5 and 1200 to 4000 px wide (1600 x 500 px is the standard; anything else is a `400`), as `multipart/form-data` with the field `file` (the type is detected from the content), stores it in the same Supabase bucket as car photos under `promotions/{id}/`, replaces and deletes the previous one, and `DELETE` on the same path (or on the banner) removes it; the banner must exist first (`409 banner_missing`), and without storage configured the answer is `503 storage_unavailable`. Migration 000010 moves a banner set through the old `storefront.banner_*` settings onto the first active promotion and removes those settings.

**Settings.** Business rules that differ between deployments (longest rental, hold minutes, refund days and percentages, the booking code prefix, an email footer) are not constants: `internal/settings` holds a typed registry with a default, a range and a description for each key, and only the `superadmin` role (permission `settings.manage`) can read or change them through `GET` and `PUT /settings`. A change is applied all together or not at all, validated per key and as a combination (partial refund never above the full refund), serialised with an advisory lock, recorded in `settings_audit` with who changed what from which value, and used by the next request without a restart. A setting is a whole number (with a range) or text (with a maximum length and a pattern the whole text must match); a value of the wrong type, such as a fraction or a number for text, is rejected. Text settings today are: `booking.code_prefix` (2 to 6 capital letters or digits, default `RC`; it only affects bookings made afterwards, and the payment order id follows it) `general.partner_name`, `general.address`, `general.phone` and `general.email` (the business profile, all empty by default) and `email.footer` (one line of up to 200 characters added after a `-- ` delimiter to every email the API sends, empty by default). The storefront banners are no longer settings: a banner is an optional child of a promotion (see Promotions). Only overrides are stored, so a deployment that never changes anything behaves exactly like the defaults, and a setting that is set to its default is not stored. The superadmin account is created only from the CLI (`createuser -role superadmin`), never through the API, and it cannot use the back office or the reports. Code never branches on which partner a deployment belongs to; a difference becomes a setting here.

**Commission.** For the platform owner's cut, `commission.rate_bps` (basis points, 100 = 1%) and `commission.flat_fee` (rupiah) are settings, both 0 by default, so nothing is recorded until the superadmin sets them. `internal/commission` keeps an append-only ledger (`commission_entries`): an `accrual` is written in the same transaction that marks a payment paid, and a `reversal` in the same transaction that refunds it, in proportion to the refund (a full refund reverses the whole commission, rounded down otherwise). The commission of a payment is `floor(amount * rate_bps / 10000) + flat_fee`, never more than the payment, and the rate in force is stored on the entry, so changing a setting never rewrites history. The base is the amount paid (rental total including the driver fee, without late fees). At most one accrual and one reversal exist per payment, enforced by the database together with sign and size checks. `GET /commission/summary` and `GET /commission/entries` (superadmin only, WIB dates, `to` exclusive, at most 366 days) give the totals and the lines behind them, so a billing service can pull them per period.

**Flash sale label.** The `promotion` of a car and of a quote carries `flash_sale` and `left` (how many more bookings can use it before its quota runs out, or null without a quota), so the storefront can label a flash sale and say how many places are left next to when it ends.

**Business profile.** `GET /business` (public, no login) returns the name, address, phone and contact email the partner entered under General in the back office (`general.partner_name`, `general.address`, `general.phone`, `general.email`); a field left empty is `null`. The storefront reads it to name its header, page titles and structured data, and falls back to the product name when the name is empty.

**Drivers.** A driver has a name, a WhatsApp number (`phone`) and an optional second one (`phone2`), an optional email, address, date of birth and emergency contact, notes, and the details that make them assignable: the 16-digit KTP number (unique), the license number, class (`A`, `A Umum`, `B1`, `B1 Umum`, `B2`, `B2 Umum`) and expiry (today or later), and the photos of the license and of the KTP. The photos are uploaded with `PUT /admin/drivers/{id}/documents/{license|ktp}` into a private bucket and are read back only through `GET` on the same path with a staff login (`Cache-Control: private, no-store`); no response carries a storage URL. Creating a driver needs only the name, the WhatsApp number and the license number, so older clients keep working, but `complete` stays false until every detail and both photos are there, and an incomplete driver is skipped when a booking picks a driver and refused by the reassign endpoint (`409 driver_unavailable`). A driver nobody booked can be deleted (`DELETE /admin/drivers/{id}` or `POST /admin/drivers/delete`, which also deletes the stored photos); a driver a booking used is refused with `409 driver_used` and is only set `inactive`. 

**MDR and commission per payment method.** `GET` and `PUT /commission/rates` (permission `settings.manage`) hold one row per payment method the gateway reports (`bank_transfer`, `echannel`, `qris`, `gopay`, `shopeepay`, `credit_card`, `cstore`, `akulaku`): `mdr_bps`, the merchant discount rate the gateway keeps and the partner bears, and `commission_bps`, the platform commission for that method or `null` to follow `commission.rate_bps`. The commission of a payment is taken on what is left after the MDR (`floor((amount - mdr) * rate / 10000) + commission.flat_fee`, never above that remainder), and a ledger entry records `mdr_bps`, `mdr_amount` and the rate it used, so a later change of the table never rewrites history; `operator_amount` is the payment minus the MDR minus the commission. A method with no row has no MDR and follows the setting, and a payment that earns no commission records no entry, so its MDR is not recorded either. A reversal records no MDR (the gateway does not give its fee back).

**Commission statements.** The superadmin bills the ledger with statements (permissions `commission.read` and `commission.bill`, both held only by the superadmin). `POST /commission/statements` with a `period_end` (a WIB date, exclusive, never in the future) bills every ledger entry that no statement has billed yet and that was recorded before that date, so each entry is billed exactly once: a refund reversed after a statement lands in the next one as a negative line, and a statement whose net is negative is a credit for the partner. A statement gets a number (`CS-00012`), a due date `commission.due_days` days away (setting, default 14), totals that always equal the sum of its lines (`GET /commission/statements/{id}/entries`), and the status `issued`. `GET /commission/statements/preview` shows what issuing would bill without changing anything. A statement also carries `mdr_amount` (the gateway fees of the payments it bills, borne by the partner) and its `operator_amount` is the payments minus the MDR minus the commission. `POST .../paid` records a payment (with an optional reference) and `POST .../void` takes back a statement issued by mistake: its entries become unbilled again and the statement stays on record as `void`. A paid or void statement cannot change again, an issued one past its due date is flagged `overdue`, and issuing, paying and voiding are serialised, so two callers can never bill the same entry or settle the same statement twice.

**Hardening.** JSON bodies are capped at 1 MiB (`413 payload_too_large`; photo uploads have their own 5 MB cap). Unknown
routes, wrong methods and panics answer in the same JSON error format. Every response carries `X-Request-ID` and security
headers (`nosniff`, CSP for `/api/`, HSTS over HTTPS). The access log has one line per request and never contains query
strings or bodies, so search terms and emails do not end up in logs.

**Email.** `internal/mailer` is a small `Sender` interface with an SMTP implementation (STARTTLS when the server offers it, optional login, timeouts, header-injection checks). Emails are sent in the background so a slow mail server never slows a request, and a mail failure never fails the request that caused it. Password reset and email verification use random single-use tokens that are stored hashed (reset links last 1 hour, verification links 24 hours, at most one email per minute per account). `POST /auth/forgot-password` answers the same way for unknown addresses, and a successful reset signs every session out. Verification is recorded and shown in `/me` (`email_verified`) and is required to create a booking (`403 email_not_verified`); everything else works unverified. `internal/notify` reuses the same `Sender` to email the customer when a payment confirms a booking (also when a late payment re-confirms an expired hold) and when a booking is cancelled by the customer or an admin, stating the refund if one was paid. Each event sends at most one email: replayed webhooks and rejected cancellations send nothing.

**Safe retries.** `POST /bookings` accepts an `Idempotency-Key` header. Repeating a request with the same key returns the original booking (`Idempotent-Replayed: true`) instead of creating a second one, even when the retries run in parallel; reusing a key for a different request answers `422`. Keys are per customer and purged after 24 hours. Failed attempts are not remembered, so a retry after the conflict is gone works.

**Brute-force protection.** Besides the per-IP limit, a login that fails `LOGIN_FAILURES_ALLOWED` times (default 5) for the same email is locked for 15 minutes (`429` with `Retry-After`); a successful login resets the count.

**Public ids.** The API never shows the sequential database ids. Every resource (user, car, driver, booking, payment, photo, block) has a random UUID `public_id`, used in every path, body, query and response, so ids cannot be guessed or counted and the number of users or bookings does not leak. Inside the database the integer keys still do the joins and the exclusion constraints. The access token carries the user's public id, and every request looks the user up by it, so a role change or a deleted account takes effect immediately instead of after the token expires. Photo object paths use the public id too.

**Money** is an integer number of rupiah. **Dates** are half-open and rentals are counted in WIB.

## Layout

```
api/
  cmd/api            HTTP server (graceful shutdown, hold sweeper)
  cmd/migrate        up / down for api/migrations
  cmd/createuser     create an admin, management or superadmin user
  cmd/bootstrap      first-run setup of a partner: the superadmin and its initial settings
scripts/provision.sh   set up one standalone partner deployment on a server
scripts/upgrade.sh     move a provisioned partner to a new version, with a backup and a rollback
scripts/backup.sh      dump a partner's database and keep the newest backups
scripts/restore.sh     replace a partner's database with a backup, after a safety copy
  docs/              openapi.yaml, embedded and served by the API
  internal/
    app/             router, server lifecycle, integration tests
    platform/        config, errors, JWT, permissions, CORS, rate limiting
    mailer/ notify/  SMTP sender; booking confirmation and cancellation emails
    settings/        business settings only the superadmin can change
    commission/      commission ledger and its superadmin-only reports
    auth/ car/ booking/ payment/ fleet/ report/     handler -> service -> repository
  migrations/        plain SQL, no ORM
```

Each feature package follows `handler.go` (HTTP), `service.go` (rules, validation) and `repository.go` (hand-written
SQL with pgx).

## Running it

Requirements: Go, PostgreSQL 14 or newer with the `btree_gist` extension.

```bash
cd api
cp .env.example .env            # then fill DATABASE_URL and JWT_SECRET
go run ./cmd/migrate up
go run ./cmd/createuser -email admin@example.com -name "Admin" -role admin   # prints a generated password once, or set STAFF_PASSWORD to choose it
go run ./cmd/api
```

Configuration lives in `api/.env.example`. Notable settings:

| Variable | Purpose |
|---|---|
| `MIDTRANS_SERVER_KEY`, `MIDTRANS_SIGNATURE_KEY` | Snap calls and webhook verification. Midtrans documents a separate signature secret since October 2026; it equals the server key for older merchants. Check both in the dashboard. |
| `MIDTRANS_BASE_URL`, `MIDTRANS_API_URL` | Snap and Core API hosts. They default to the sandbox (`app.sandbox.midtrans.com`, `api.sandbox.midtrans.com`); set the production hosts to go live. |
| `SUPABASE_URL`, `SUPABASE_SERVICE_KEY`, `SUPABASE_BUCKET` | Photo uploads. Without them uploads answer 503 and registering a photo URL still works. |
| `SUPABASE_PRIVATE_BUCKET` | The private bucket (default `driver-documents`, created as not public) for the photos of a driver's license and KTP and for the photo of the pickup note the renter signed; they have no public URL and are read only through `GET /admin/drivers/{id}/documents/{kind}` and `GET /admin/bookings/{id}/pickup-note`. Without it those endpoints answer 503, and a pickup cannot be recorded because it needs the signed note (`PUT /admin/bookings/{id}/pickup-note`) first. |
| `PRIVATE_STORAGE_DIR` | Development only: a folder that keeps those private files when Supabase is not configured. Leave empty in production. |
| `CORS_ALLOWED_ORIGINS` | Exact browser origins allowed to call the API. Empty allows none. |
| `TRUSTED_PROXIES` | Reverse proxies whose `X-Forwarded-For` is trusted for rate limiting. Empty trusts none. |
| `JWT_SECRET` | At least 32 characters; the placeholder from `.env.example` is rejected. |
| `GIN_MODE` | Defaults to `release`; set `debug` for route logging. |
| `HTTP_READ_TIMEOUT_SECONDS`, `HTTP_WRITE_TIMEOUT_SECONDS`, `LOGIN_FAILURES_ALLOWED` | Server timeouts (30 and 90 seconds) and failed logins allowed per email (5). |
| `APP_URL` | Frontend base URL used in emailed links (`APP_URL/reset-password?token=...`, `/verify-email?token=...`). |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Outgoing mail. Empty `SMTP_HOST` disables sending (requests still succeed). Port 587 with STARTTLS or a plain local server such as Mailpit on 1025; implicit TLS on port 465 is not supported. |
| `RATE_LIMIT_AUTH_PER_MINUTE`, `RATE_LIMIT_WRITE_PER_MINUTE` | Per IP for login, register and refresh; per user for booking, payment, profile and password changes. |

### Docker

```bash
JWT_SECRET=$(openssl rand -hex 32) docker compose up --build
```

Starts PostgreSQL, applies the migrations and serves the API on port 8080. `docker compose run --rm api createuser -email admin@example.com -name Admin -role admin` creates a staff account.

### Provisioning a partner

Every partner runs as its own standalone deployment: one server, one database, the same code. `scripts/provision.sh` sets one up on a Linux host that has Docker with the compose plugin and curl:

```bash
bash scripts/provision.sh acme \
  --superadmin-email owner@acme.com --admin-email admin@acme.com \
  --settings api/internal/app/testdata/profiles/strict.json \
  --env-file acme.env --domain api.acme.com
```

It creates `/opt/rentcar/acme` (`PROVISION_ROOT` changes the place) with a compose file, a database password and a JWT secret generated for that partner (`.env` and `db.env`, mode 600), starts the database, runs the migrations, starts the API, waits for `/healthz`, and creates the superadmin (with the initial settings, audited as that account) and, if asked, an admin. The passwords are generated, printed once and stored nowhere. Options:

- `--settings` takes a profile file, the same format the CI matrix uses, so one file can describe a partner both in production and in tests.
- `--env-file` carries the partner's own Midtrans, Supabase, SMTP and `APP_URL` values as `KEY=VALUE` lines. Only those keys are accepted, so it cannot override the database or the JWT secret.
- `--domain` adds Caddy for automatic HTTPS (the DNS record must already point at the host), keeps the API on 127.0.0.1 and trusts only Caddy's forwarded addresses for rate limiting.
- `--image` uses a published image instead of building from the checkout.
- `--install-cron` (needs root) schedules a daily backup in `/etc/cron.d/rentcar-backup-<slug>`, at 02:30 server time or at `--backup-time HH:MM`; without it nothing is scheduled and the summary says so.

A partner is provisioned once: the script refuses an existing folder, and prints the command that undoes a failed run. `cmd/bootstrap` does the in-container part and validates the settings file before it creates anything.

### Releases and upgrades

A version is a Git tag such as `v1.2.0`. Pushing it runs `.github/workflows/release.yml`, which refuses to continue unless every CI job of that commit is green, builds the image with the version compiled in (`GET /healthz` reports it), provisions a throw-away partner from that image to prove it starts, and only then pushes `ghcr.io/<owner>/rentcar-api:v1.2.0`. A published version is never overwritten. The workflow can also be started by hand with `publish` switched off to try a build without publishing it.

```bash
bash scripts/upgrade.sh acme --image ghcr.io/<owner>/rentcar-api:v1.2.0
```

`upgrade.sh` first dumps the database to `backups/pre-upgrade-<time>.sql.gz` in the partner's folder (mode 600) and stops if the dump fails or is empty. It then saves the current configuration as `docker-compose.yml.before-<time>`, points the migrate and api services at the new image, starts them (the migrations run first), waits for `/healthz` and prints the version the API reports. If the new version does not come up, it restores the saved configuration and starts the previous version again. The database is **not** restored automatically: migrations only add, so the previous version runs on the new schema, and restoring would lose the writes made since the backup. A partner that was built from a checkout is upgraded by running `upgrade.sh <slug>` without `--image`, which rebuilds it; that mode has no previous image to roll back to.

### Backups and restores

```bash
bash scripts/backup.sh acme                        # dump now, keep the newest 14 backups
bash scripts/backup.sh acme --keep 30 --dest /mnt/offsite/acme   # also copy to another disk and keep 30 there
bash scripts/restore.sh acme /opt/rentcar/acme/backups/backup-<time>.sql.gz --yes
```

`backup.sh` writes a gzip-compressed SQL dump to the partner's `backups/` folder (mode 600) through a temporary file, so a failed or empty dump never leaves a bad backup behind, and it **deletes nothing unless the new backup succeeded**. It trims the scheduled backups to `--keep`, the copies made before upgrades (`pre-upgrade-*`) and before restores (`pre-restore-*`) to the newest 5 each, and never touches any other file. A lock folder stops two runs from overlapping (a lock older than three hours is taken over). `--dest` copies the new backup to another folder, such as a mounted disk, and trims that folder too; shipping files off the server (rsync, rclone, object storage) is left to you. With `provision.sh --install-cron` a daily run is scheduled and logs to `backups/backup.log`.

`restore.sh` replaces the whole database with a backup made by `backup.sh` or `upgrade.sh`, and refuses to run without `--yes`. It checks the file is a usable dump, makes a safety copy of the current database first (`pre-restore-*`), stops the API, recreates the database, loads the dump, runs the migrations (so a backup from an older version fits the running code) and starts the API again. If loading fails it stops there, leaves the API stopped and names the safety copy. A backup taken on a newer version than the running code cannot be restored by it, because the migrations that backup already contains are unknown to the older code.

The `provision` CI job exercises all of this on real Docker: repeated backups with trimming and a copy folder, then a restore that goes back in time and a safety copy that still holds the newer data.

### Migrations

`000001_init` is frozen: a test checks its checksum. Every schema change goes into a new numbered migration (`000002` onwards), and a test migrates all the way up and down twice.

## The storefront

The customer storefront lives in its own repository, [go-rent-web](https://github.com/Razzaq44/go-rent-web) (Next.js, TypeScript). This repository holds the API only.

The two meet at the contract: `api/docs/openapi.yaml`. The storefront generates its TypeScript types from it, pins the API version it was built against in a file called `.api-version`, and fails its CI when the committed types differ from what that version produces. So a change to the API contract should be tagged or committed first, and then `.api-version` in the storefront moved to it.

The storefront reads these API features: the car catalog and availability, promotions and price quotes, accounts and bookings, payments, and the partner's promotion banner at `GET /storefront` (set with the `storefront.banner_*` settings below). To run both locally, clone the two repositories side by side (`go-rent` and `go-rent-web`) and start this API on port 8080.

## Tests

```bash
# a PostgreSQL server must be running; set TEST_ADMIN_DATABASE_URL if it is not on localhost:54330
cd api && go test ./...
```

Integration tests create a throwaway database from the migrations and drive the real router, with fake Midtrans and
Supabase servers. Notable properties:

- Every response in every integration test is **validated against `openapi.yaml`**, so the spec cannot drift from the
  behaviour, and a test asserts the spec and the registered routes are the same set.
- A spec-driven matrix checks that each operation's `x-permission` matches what the middleware enforces for every role.
- Concurrency tests race bookings, drivers, holds, cancellations, webhooks and maintenance and assert the invariants
  (no overlapping active bookings, one refund, one confirmation).
- Constraints are tested in SQL directly, apart from the HTTP layer.
- **Partner profiles.** `TEST_PROFILE=<name> go test ./...` runs the whole suite with that profile's settings stored (`api/internal/app/testdata/profiles/<name>.json`: `commission` turns the commission on, `strict` tightens rentals, holds and refunds, `branded` sets a code prefix and an email footer). CI runs every profile as a matrix job next to the default run, so a change made for one kind of partner that breaks another fails before it is released. A test whose expected numbers are the defaults (refund tiers, the 15-minute hold, the settings API itself) starts with `resetDefaults` instead of `reset` and so ignores the profile; every other test runs under all of them. Guard tests check that each profile file is valid, is really applied, and is listed in the CI matrix. A new kind of partner means a new profile file and a name in `.github/workflows/ci.yml`.
- The suite sets `Config.BcryptCost` to the cheapest cost, because hashing a password for every test user was about half of the run time (from about 142 s to 75 s). Production never sets it and always uses bcrypt's default; a test pins that.

## Known limits

- **The operations scripts have not run on a production VPS.** `provision.sh`, `upgrade.sh`, `backup.sh` and `restore.sh` are tested with a fake `docker` in the Go tests and, on real Docker, by the `provision` CI job. Backups stay on the same server unless you use `--dest` or copy them away yourself, and no script monitors that the schedule keeps running.
- **Email is only tested against a fake SMTP server,** not a real provider. Mail is fire-and-forget: there is no retry queue, so an email lost to an SMTP outage is not resent (the user can ask again).
- **Commission statements are records, not invoices sent out.** The API issues, tracks and settles them, but it does not email or print them, does not collect the money, and does not notify anyone when one becomes overdue. Only the superadmin account can use these endpoints, so an automated billing job needs its own login for now.
- **Refunds are recorded, not paid.** The refund amount and rule are applied in the database; the money is returned
  manually and recorded with `POST /admin/bookings/{id}/refund`.
- **Not exercised against real services.** Midtrans and Supabase are tested against fakes that follow their
  documentation. The Supabase object delete call is the part least verified.
- **Rate limiting is in memory** and per instance; behind several instances use a shared store.
- **Utilisation reports scan per day,** which is fine for dozens of cars; a large fleet needs an index or summary table.
- **Docker and CI files are untested here.** The Dockerfile, `docker-compose.yml` and the GitHub Actions workflow (which also runs `-race` and `govulncheck`) were written and YAML-checked but never run on this machine.
- The back office and superadmin frontends are not built; the customer storefront is in the separate `go-rent-web` repository. `provision.sh`, `upgrade.sh` and this repository's release workflow do not deploy the storefront yet: a partner gets the API only.
