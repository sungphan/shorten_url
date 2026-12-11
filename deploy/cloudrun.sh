#!/usr/bin/env bash
# Build the image (UI + API), push it, migrate the database, deploy to Cloud Run.
#
#   PROJECT_ID=my-project ./deploy/cloudrun.sh
#
# By default the database and Redis live outside Google Cloud (Supabase, Redis
# Cloud) and are reached over the internet: no Cloud SQL, no VPC needed.
# For Cloud SQL set CLOUD_SQL_MODE=socket (with CLOUD_SQL_INSTANCE) or
# CLOUD_SQL_MODE=private; for Memorystore or private IPs set VPC_NETWORK and
# VPC_SUBNET.
#
# One-time setup requires the relevant APIs, Artifact Registry and secrets.
set -euo pipefail

: "${PROJECT_ID:?set PROJECT_ID to your Google Cloud project id}"
CLOUD_SQL_MODE="${CLOUD_SQL_MODE:-none}"
case "$CLOUD_SQL_MODE" in
  none) JOB_SQL_ARGS=(); SERVICE_SQL_ARGS=() ;;
  socket) : "${CLOUD_SQL_INSTANCE:?set CLOUD_SQL_INSTANCE to project:region:instance}"
          JOB_SQL_ARGS=(--set-cloudsql-instances "$CLOUD_SQL_INSTANCE")
          SERVICE_SQL_ARGS=(--add-cloudsql-instances "$CLOUD_SQL_INSTANCE") ;;
  private) JOB_SQL_ARGS=(); SERVICE_SQL_ARGS=()
           : "${VPC_NETWORK:?CLOUD_SQL_MODE=private needs VPC_NETWORK}" ;;
  *) echo "CLOUD_SQL_MODE must be none, socket or private" >&2; exit 1 ;;
esac
VPC_ARGS=()
if [[ -n "${VPC_NETWORK:-}" ]]; then
  : "${VPC_SUBNET:?set VPC_SUBNET together with VPC_NETWORK}"
  VPC_ARGS=(--network "$VPC_NETWORK" --subnet "$VPC_SUBNET" --vpc-egress private-ranges-only)
fi
REGION="${REGION:-asia-southeast1}"
SERVICE="${SERVICE:-tinyr}"
UI_DIR="${UI_DIR:-../shorten_url_ui/src}"
ENV_FILE="${ENV_FILE:-deploy/cloudrun.env.yaml}"
# Secret Manager secret for each sensitive variable (ENV_VAR=secret-name:version).
SECRETS="${SECRETS:-DATABASE_URL=tinyr-database-url:latest,JWT_SECRET=tinyr-jwt-secret:latest,REDIS_PASSWORD=tinyr-redis-password:latest}"

MIN_INSTANCES="${MIN_INSTANCES:-0}"
[[ "$MIN_INSTANCES" =~ ^[0-9]+$ ]] || { echo "MIN_INSTANCES must be a non-negative integer." >&2; exit 1; }

cd "$(dirname "$0")/.."
[[ -f "$ENV_FILE" ]] || { echo "Missing $ENV_FILE: copy deploy/cloudrun.env.yaml.example and fill it in." >&2; exit 1; }
[[ -f "$UI_DIR/package.json" ]] || { echo "UI not found at $UI_DIR (set UI_DIR)." >&2; exit 1; }

TAG="$(git rev-parse --short HEAD 2>/dev/null || echo dev)-$(date +%Y%m%d%H%M%S)"
IMAGE="$REGION-docker.pkg.dev/$PROJECT_ID/$SERVICE/app:$TAG"

echo "==> Building $IMAGE"
docker build --platform linux/amd64 --build-context ui="$UI_DIR" -t "$IMAGE" .
docker push "$IMAGE"

echo "==> Migrating the database"
gcloud run jobs deploy "$SERVICE-migrate" \
  --project "$PROJECT_ID" --region "$REGION" \
  --image "$IMAGE" --args migrate \
  ${JOB_SQL_ARGS[@]+"${JOB_SQL_ARGS[@]}"} ${VPC_ARGS[@]+"${VPC_ARGS[@]}"} \
  --env-vars-file "$ENV_FILE" --set-secrets "$SECRETS" \
  --max-retries 0 --task-timeout 10m
gcloud run jobs execute "$SERVICE-migrate" --project "$PROJECT_ID" --region "$REGION" --wait

echo "==> Deploying $SERVICE"
gcloud run deploy "$SERVICE" \
  --project "$PROJECT_ID" --region "$REGION" \
  --image "$IMAGE" \
  ${SERVICE_SQL_ARGS[@]+"${SERVICE_SQL_ARGS[@]}"} ${VPC_ARGS[@]+"${VPC_ARGS[@]}"} \
  --allow-unauthenticated \
  --env-vars-file "$ENV_FILE" --set-secrets "$SECRETS" \
  --cpu 1 --cpu-throttling --memory 256Mi --concurrency 80 \
  --min-instances "$MIN_INSTANCES" --max-instances "${MAX_INSTANCES:-3}"

gcloud run services describe "$SERVICE" --project "$PROJECT_ID" --region "$REGION" --format 'value(status.url)'
