# syntax=docker/dockerfile:1
# Downstream container image. Build with `make docker`, or:
#   docker build --build-arg VERSION=$(git describe --tags --always --dirty) -t downstream .
# Multi-arch, as the release workflow does it:
#   docker buildx build --platform linux/amd64,linux/arm64 --build-arg VERSION=... .
# The web and Go stages run on the build machine's platform and cross-compile;
# only the runtime stage runs (emulated, if need be) on the target platform.

# --- Web UI: web/dist -------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:24.22.2-trixie-slim AS web
WORKDIR /src/web
# pnpm comes through corepack, which ships with Node 24.
RUN corepack enable && corepack prepare pnpm@11.9.0 --activate
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# --- Daemon: static binary with the UI embedded -----------------------------
FROM --platform=$BUILDPLATFORM golang:1.26.10-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist/ web/dist/
# Declared late so a new version does not invalidate the module download.
ARG VERSION=dev
# Set by buildx from --platform; plain docker build sets them to the host's.
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/downstream ./cmd/downstream

# --- Runtime ----------------------------------------------------------------
# Debian slim, because unrar is non-free: Debian ships RARLAB's real unrar in
# its non-free component, which slim images can enable with one sources line.
# Alpine only has unrar-free / unar, which cannot open every RAR5 set, and a
# distroless image has no package manager for par2 and 7-Zip. 7zip (7zz) and
# par2 come from main. ca-certificates is needed for TLS news servers and
# HTTPS indexers; slim images ship no CA bundle. tini runs as PID 1: it
# forwards signals to the daemon and reaps orphaned par2/unrar/7z children,
# which a Go program as PID 1 would leave as zombies. tzdata lets TZ (for
# example TZ=Europe/Berlin) set the zone of the log times; without TZ it is UTC.
# The slim base already has tzdata; it is listed so it stays if that changes.
FROM debian:13.8-slim
RUN sed -i 's/^Components: main$/Components: main non-free/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates par2 unrar 7zip tini tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd --gid 1000 downstream \
 && useradd --uid 1000 --gid 1000 --no-create-home --home-dir /data --shell /usr/sbin/nologin downstream \
 && mkdir /data \
 && chown 1000:1000 /data
COPY --from=build /out/downstream /usr/local/bin/downstream
ARG VERSION=dev
LABEL org.opencontainers.image.title="Downstream" \
      org.opencontainers.image.description="Self-hosted Usenet downloader with search across Newznab indexers" \
      org.opencontainers.image.source="https://github.com/bhuaysan/downstream" \
      org.opencontainers.image.licenses="GPL-3.0-or-later" \
      org.opencontainers.image.version="${VERSION}"
USER 1000:1000
ENV DOWNSTREAM_DATA_DIR=/data DOWNSTREAM_LISTEN=:8080
WORKDIR /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/downstream"]
