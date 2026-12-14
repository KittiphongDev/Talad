# Talad — second-hand marketplace

A full-stack web app where people post items for sale, browse and search listings, and send purchase requests that the seller can accept or reject.

**Live demo:** [talad-bice.vercel.app](https://talad-bice.vercel.app)

**Stack:** Go (net/http, pgx) · PostgreSQL · React + TypeScript (Vite) · JWT auth · GitHub Actions CI

![Home](docs/home.png)

## Features

- Sign up / log in with email and password (bcrypt hashes, JWT access tokens)
- Post, edit and delete listings with a photo upload (type-checked by file content, 4 MB limit, stored in PostgreSQL so the server needs no writable disk); a 400 px JPEG thumbnail is made on upload, turned upright from the photo's EXIF orientation, and used in the grids
- Search that works for Thai (no spaces between words) and tolerates typos ("keychorn" finds Keychron), using Postgres trigrams with GIN indexes; results sort by relevance, newest or price
- Buy flow: a buyer sends a request with a message → the seller accepts or rejects → on accept the item is marked sold, every other pending request is rejected, and both sides see each other's contact email
- The accept step runs in one database transaction with row locks, so two accepts for the same item can never both succeed (covered by a concurrency test)
- Per-IP rate limits (token bucket) on log in, sign up, posting and uploads; over the limit returns 429 with Retry-After
- One JSON log line per request with a request ID (also sent back as X-Request-ID), status, duration and user
- Real-time chat between the buyer and seller of each request over WebSocket. Messages are saved, then announced with Postgres NOTIFY, so they reach people connected to different server instances. Reconnects resume from the last message; if WebSockets are blocked, the chat polls instead
- Purchase requests the seller doesn't answer within 3 days expire (a daily Vercel Cron job, or a background goroutine when self-hosted)
- Thai UI, responsive down to phone width

## Project layout

```
backend/
  cmd/server      HTTP server (serves the API, photos, and optionally the built frontend)
  cmd/seed        demo data
  internal/api    routes, handlers, middleware, validation, integration tests
  internal/chat   WebSocket fan-out hub over Postgres LISTEN/NOTIFY
  internal/imaging thumbnails
  internal/ratelimit token bucket
  internal/store  SQL queries and the order state machine
  internal/auth   password hashing and JWT
  internal/db     connection pool and schema
frontend/         React + TypeScript app (Vite)
```

## API

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/api/auth/register` | | Create account → token |
| POST | `/api/auth/login` | | Log in → token |
| GET | `/api/me` | ✓ | Current user |
| GET | `/api/listings?q=&category=&minPrice=&maxPrice=&sort=&limit=&offset=` | | Search listings |
| GET | `/api/listings/{id}` | | Listing detail |
| POST / PUT / DELETE | `/api/listings[/{id}]` | ✓ owner | Create, edit, delete |
| GET | `/api/me/listings` | ✓ | My listings (incl. sold) |
| POST | `/api/listings/{id}/orders` | ✓ | Send a purchase request |
| GET | `/api/orders/incoming` · `/api/orders/outgoing` | ✓ | Requests received / sent |
| POST | `/api/orders/{id}/accept` · `reject` · `cancel` | ✓ | Seller accepts/rejects, buyer cancels |
| GET / POST | `/api/orders/{id}/messages?after=` | ✓ buyer or seller | Chat history / send |
| GET | `/api/orders/{id}/ws?after=` | token as subprotocol | Live chat (WebSocket) |
| POST | `/api/uploads` | ✓ | Upload a photo → URL |
| GET | `/uploads/{name}[?size=thumb]` | | Photo or its thumbnail |
| GET | `/api/cron/expire-orders` | `CRON_SECRET` | Expire stale requests |
| POST | `/api/uploads` | ✓ | Upload an image (multipart field `image`) |

## Run it locally

You need **Go 1.26+**, **Node 20+**, and **PostgreSQL 14+** (installed, or via Docker).

### 1. Start PostgreSQL

With Docker:

```
docker compose up -d --wait db
```

The container listens on **localhost:5433** (not 5432), so it can run next to a PostgreSQL you already have installed. Pick another port with `$env:DB_PORT = "5444"` before `docker compose up`, and use that port in `DATABASE_URL`.

Or with a local install, create the databases (Windows: `winget install PostgreSQL.PostgreSQL.16`, then open *SQL Shell (psql)*):

```sql
CREATE DATABASE talad;
CREATE DATABASE talad_test;
```

A local install listens on port 5432, so use `5432` instead of `5433` (and your own postgres password) in the URLs below.

### 2. Start the API (port 8080)

PowerShell:

```powershell
cd backend
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5433/talad?sslmode=disable"
$env:JWT_SECRET  = "change-me"
go run ./cmd/seed      # optional demo data
go run ./cmd/server
```

macOS / Linux: use `export DATABASE_URL=...` instead of `$env:`.

Demo accounts from the seed: `mint@example.com` and `beam@example.com`, password `password123`.

### 3. Start the frontend (port 5173)

```
cd frontend
npm install
npm run dev
```

Open http://localhost:5173. Vite forwards `/api` and `/uploads` to the Go server.

### Run everything with Docker (no Go or Node needed)

```
docker compose up --build -d
docker compose exec app /app/seed   # optional demo data
```

Then open http://localhost:8080 (the Go server also serves the built frontend).

## Tests

The API tests are integration tests that run against a real PostgreSQL database and reset it on every test:

```powershell
cd backend
$env:TEST_DATABASE_URL = "postgres://postgres:postgres@localhost:5433/talad_test?sslmode=disable"
go test ./...
```

They cover auth, ownership checks, validation, search/filter/sort/pagination, the whole buy flow, cancel/reject rules, concurrent accepts, and upload checks. CI runs them on every push (see `.github/workflows/ci.yml`).

## Configuration

| Variable | Default | |
|---|---|---|
| `DATABASE_URL` | `postgres://postgres:postgres@localhost:5433/talad?sslmode=disable` | |
| `JWT_SECRET` | insecure dev value (warns) | Set this in any real deployment |
| `PORT` | `8080` | |
| `STATIC_DIR` | empty | Path to `frontend/dist` to serve the app from Go |
| `TRUST_PROXY` | empty | Set to `1` behind a proxy (Vercel) so rate limits use the client IP from X-Forwarded-For |
| `CRON_SECRET` | empty | Enables `/api/cron/expire-orders` for Vercel Cron |
| `EXPIRE_EVERY` | empty | e.g. `1h`: expire stale requests from a background goroutine (self-hosting) |
| `WS_ORIGINS` | empty | Extra origins allowed to open the chat WebSocket, e.g. `localhost:5173` for the Vite dev server |

## Deployment

The live demo runs on Vercel as two services from one repository ([`vercel.json`](vercel.json)): the Vite build of `frontend/` serves the pages, and `backend/` runs as a Go function that receives `/api/*` and `/uploads/*`. The database is PostgreSQL on Neon. The project needs two environment variables, `DATABASE_URL` and `JWT_SECRET`; the schema is applied when the server starts.
