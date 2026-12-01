# syntax=docker/dockerfile:1

# The build stages run on the build machine and cross-compile, so multi-arch
# images do not need emulation.

# 1. Dashboard
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# Vite writes to ../internal/webui/static/dist
RUN mkdir -p /src/internal/webui/static && npm run build

# 2. Binary
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=auto
COPY go.mod go.sum ./
RUN go mod download
COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/internal/webui/static/dist internal/webui/static/dist
ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
ARG TARGETOS
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X github.com/abood-lmao/relaybox/internal/version.Version=${VERSION} -X github.com/abood-lmao/relaybox/internal/version.Commit=${COMMIT} -X github.com/abood-lmao/relaybox/internal/version.Date=${DATE}" \
      -o /out/relaybox ./cmd/relaybox \
 && mkdir -p /out/data

# 3. Runtime: no shell, no package manager, runs as uid 65532.
FROM gcr.io/distroless/static-debian12:nonroot
ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
LABEL org.opencontainers.image.title="relaybox" \
      org.opencontainers.image.description="Self-hosted webhook debugger" \
      org.opencontainers.image.url="https://github.com/abood-lmao/relaybox" \
      org.opencontainers.image.source="https://github.com/abood-lmao/relaybox" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${DATE}"
COPY --from=build /out/relaybox /relaybox
COPY --from=build --chown=65532:65532 /out/data /data
ENV RELAYBOX_HOST=0.0.0.0 \
    RELAYBOX_PORT=8787 \
    RELAYBOX_DATABASE_PATH=/data/relaybox.db
VOLUME ["/data"]
EXPOSE 8787
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/relaybox", "healthcheck"]
ENTRYPOINT ["/relaybox"]
CMD ["serve"]
