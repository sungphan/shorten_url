# TinyR API

TinyR shortens URLs, redirects visitors, and lets signed-in users manage their links and view click statistics. This repository contains the Go API; the React interface lives in [shorten_url_ui](https://github.com/sungphan/shorten_url_ui).

**Live demo:** [rutgon.site](https://rutgon.site) · **Stack:** Go, Gin, PostgreSQL, Redis, Firebase Auth

## What it does

- Create short links as a guest; signed-in users can edit, delete, and review link statistics.
- Validate destination URLs, support custom aliases and expiry dates, and block redirects back to the service's own domains.
- Serve the API, web app, and short links from one domain.

## Requirements

- Go 1.26+
- PostgreSQL
- Redis

## Run locally

1. Clone the repository and enter it:

   ```sh
   git clone https://github.com/sungphan/shorten_url.git
   cd shorten_url
   ```

2. Create a PostgreSQL database and Redis instance, then configure the API:

   ```sh
   cp .env.example .env
   ```

   Replace the sample `DATABASE_URL` with your PostgreSQL connection string, keep `REDIS_HOST` at `localhost:6379` if Redis is local, and set `JWT_SECRET` to a long random value. The server listens on port `8080` by default. The app applies versioned SQL migrations at startup; use a fresh local database for development. `.env.example` includes a Redis Docker command.

3. Start the API:

   ```sh
   go run ./cmd/api
   ```

   It is available at <http://localhost:8080>. The API is under `/api/v1`; for example, `POST /api/v1/shorten` creates a short link. Short codes redirect from `/<code>`.

## Work with the UI

Clone [shorten_url_ui](https://github.com/sungphan/shorten_url_ui) beside this repository. In its `src` directory, run `pnpm install --frozen-lockfile` and `pnpm dev`. The committed development config proxies `/api/v1` to `http://localhost:8080`.

To serve a production-style UI build from the API, build it in the UI repository with `pnpm build`, then start the API with `STATIC_DIR=../shorten_url_ui/src/dist go run ./cmd/api`.

## Test

```sh
go test ./...
go vet ./...
```

Database integration tests use `TEST_POSTGRES_URL` when set; otherwise they skip.

## Configuration notes

The UI can shorten links without signing in. Firebase web settings (`FIREBASE_PROJECT_ID`, `FIREBASE_API_KEY`, and `FIREBASE_AUTH_DOMAIN`) enable sign-in. See `.env.example` for the full local configuration template. Do not commit `.env` or service credentials.

For deployment and infrastructure setup, see the Render and Cloud Run configuration in this repository.
