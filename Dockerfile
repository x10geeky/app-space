# UGOS Community App Store — container image packaged into a UGOS Pro Docker app (.upk)
#
# Build (from repo root):
#   docker buildx build --platform linux/amd64 -t ugos-community/appstore:0.1.0 --load .

# ---- 1. Frontend (runs natively on the build host) ----
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# ---- 2. Backend (cross-compiled, static, no CGO) ----
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS api
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src/backend
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/ugos-appstore .

# ---- 3. Runtime: docker CLI + compose plugin + sqlite3 CLI ----
FROM docker:27-cli
RUN apk add --no-cache sqlite tzdata ca-certificates
COPY --from=api /out/ugos-appstore /app/bin/ugos-appstore
COPY --from=web /src/dist /app/www

ENV UGOS_PORT=8090 \
    UGOS_FRONTEND_DIR=/app/www \
    UGOS_AUTH_MODE=auto \
    UGOS_REQUIRE_DOCKER=1 \
    DOCKER_HOST=unix:///var/run/docker.sock

WORKDIR /app
EXPOSE 8090
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD wget -qO- http://127.0.0.1:8090/api/v1/health >/dev/null || exit 1

ENTRYPOINT ["/app/bin/ugos-appstore"]
