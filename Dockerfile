# syntax=docker/dockerfile:1
#
# One image serving the UI, the API and the short links on a single domain.
# The UI lives in its own repo and is passed in as a named build context:
#
#   docker build --build-context ui=../shorten_url_ui/src -t tinyr .
#
# API only (no UI):  docker build --target api -t tinyr-api .

# --- Frontend build ---
FROM node:24-alpine AS ui-build
WORKDIR /ui
RUN corepack enable
COPY --from=ui package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY --from=ui . .
# .env.production sets VITE_API_BASE_URL=/api/v1 (same origin).
RUN pnpm build

# --- Backend build ---
FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o /app/main ./cmd/api

# --- API only ---
# Distroless: no shell, ships CA certificates, runs as a non-root user.
FROM gcr.io/distroless/static-debian12:nonroot AS api
WORKDIR /app
COPY --from=builder /app/main .
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["./main"]

# --- API + UI (default) ---
FROM api AS app
COPY --from=ui-build /ui/dist /app/web
ARG DEPLOY_ID
ENV DEPLOY_ID=$DEPLOY_ID
ENV STATIC_DIR=/app/web
