# syntax=docker/dockerfile:1

# ---------------------------------------------------------------- dashboard --
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# --------------------------------------------------------------- extension --
FROM node:22-alpine AS extension
WORKDIR /src/extension
COPY extension/package.json extension/package-lock.json ./
RUN npm ci
COPY extension/ ./
RUN npm run build && node scripts/zip.mjs

# -------------------------------------------------------------------- build --
FROM golang:1.26-alpine AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

# ------------------------------------------------------------------ runtime --
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S app \
 && adduser -S -G app -h /app app \
 && mkdir -p /app/web /data/storage \
 && chown -R app:app /app /data

WORKDIR /app
COPY --from=build /out/api /app/api
COPY --from=build /out/worker /app/worker
COPY --from=build /out/migrate /app/migrate
COPY --from=web /src/web/dist /app/web
COPY --from=extension /src/extension/universal-scraper-1.0.0.zip /app/extension.zip

ENV APP_ENV=production \
    HTTP_ADDR=:8080 \
    SERVE_WEB=true \
    WEB_DIR=/app/web \
    EXTENSION_ZIP_PATH=/app/extension.zip \
    STORAGE_DIR=/data/storage \
    RUN_WORKER_IN_API=false \
    SHOW_DEV_CREDENTIALS=false

USER app
EXPOSE 8080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=3s --start-period=20s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/app/api"]
