# syntax=docker/dockerfile:1

# The image is built for linux/amd64 or linux/arm64 (Graviton; staging
# runs on it). Every stage that runs commands runs on the builder's own
# platform, and Go cross-compiles for the target (no CGO), so no emulation
# is needed; the last stage only copies files.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS
ARG TARGETARCH
# The commit, for error reports' release (decision 0040); empty when unset.
ARG GIT_COMMIT=""
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath \
      -ldflags="-s -w -X github.com/Writ-HQ/writ/api/internal/errreport.release=${GIT_COMMIT}" -o /out/ ./cmd/server ./cmd/migrate ./cmd/worker ./cmd/purge ./cmd/geodata

# Amazon RDS certificates are signed by Amazon's own RDS authorities, which
# are not in the public trust store. The bundle lets the API verify the
# database's certificate (sslmode=verify-full with
# sslrootcert=/etc/ssl/rds/global-bundle.pem). It is unused locally.
FROM --platform=$BUILDPLATFORM alpine:3.22 AS rds-ca
RUN wget -qO /global-bundle.pem https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem \
    && grep -q "BEGIN CERTIFICATE" /global-bundle.pem

# Distroless static: no shell, no package manager, runs as UID 65532.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
# Applies database migrations; a deploy runs it before starting the server.
COPY --from=build /out/migrate /migrate
# Works background jobs; run as its own service with ENTRYPOINT ["/worker"].
COPY --from=build /out/worker /worker
# The operator's purge tool (decision 0021), run as a scheduled task.
COPY --from=build /out/purge /purge
COPY --from=build /out/geodata /geodata
COPY --from=rds-ca /global-bundle.pem /etc/ssl/rds/global-bundle.pem
ENV PORT=8080
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]
