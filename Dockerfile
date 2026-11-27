# syntax=docker/dockerfile:1
# Downstream container image. Build with `make docker`, or:
#   docker build --build-arg VERSION=$(git describe --tags --always --dirty) -t downstream .

# --- Web UI: web/dist -------------------------------------------------------
FROM node:24.22.2-trixie-slim AS web
WORKDIR /src/web
# pnpm comes through corepack, which ships with Node 24.
RUN corepack enable && corepack prepare pnpm@11.9.0 --activate
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# --- Daemon: static binary with the UI embedded -----------------------------
FROM golang:1.26.10-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist/ web/dist/
# Declared late so a new version does not invalidate the module download.
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/downstream ./cmd/downstream

# --- Runtime ----------------------------------------------------------------
# Debian slim, because unrar is non-free: Debian ships RARLAB's real unrar in
# its non-free component, which slim images can enable with one sources line.
# Alpine only has unrar-free / unar, which cannot open every RAR5 set, and a
# distroless image has no package manager for par2 and 7-Zip. 7zip (7zz) and
# par2 come from main. ca-certificates is needed for TLS news servers and
# HTTPS indexers; slim images ship no CA bundle.
FROM debian:13.8-slim
RUN sed -i 's/^Components: main$/Components: main non-free/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates par2 unrar 7zip \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd --gid 1000 downstream \
 && useradd --uid 1000 --gid 1000 --no-create-home --home-dir /data --shell /usr/sbin/nologin downstream \
 && mkdir /data \
 && chown 1000:1000 /data
COPY --from=build /out/downstream /usr/local/bin/downstream
USER 1000:1000
ENV DOWNSTREAM_DATA_DIR=/data DOWNSTREAM_LISTEN=:8080
WORKDIR /data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/downstream"]
