# --- Web app ---
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# --- Go binary ---
# Cross-compile natively instead of under QEMU emulation.
FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS server
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X github.com/tsundoku-shelf/tsundoku/internal/version.Version=${VERSION}" -o /out/tsundoku ./cmd/tsundoku

# --- Runtime: Calibre for ebook conversion, 7z/unrar/MuPDF for comic archives ---
FROM debian:bookworm-slim
LABEL org.opencontainers.image.title="Tsundoku" \
      org.opencontainers.image.description="Self-hosted library and reader for books, manga and comics" \
      org.opencontainers.image.source="https://github.com/tsundoku-shelf/tsundoku" \
      org.opencontainers.image.url="https://github.com/tsundoku-shelf/tsundoku" \
      org.opencontainers.image.licenses="AGPL-3.0-only"
RUN apt-get update \
 && apt-get install -y --no-install-recommends calibre p7zip-full unar mupdf-tools ca-certificates tini util-linux \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd --gid 1000 tsundoku \
 && useradd --uid 1000 --gid 1000 --home-dir /home/tsundoku --create-home --shell /usr/sbin/nologin tsundoku
COPY --from=server /out/tsundoku /usr/local/bin/tsundoku
COPY docker/entrypoint.sh /usr/local/bin/tsundoku-entrypoint
ENV TSUNDOKU_ADDR=:8080 \
    TSUNDOKU_DATA_DIR=/data \
    QT_QPA_PLATFORM=offscreen \
    HOME=/home/tsundoku
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=10s --start-period=30s --retries=3 CMD ["tsundoku", "healthcheck"]
# The entrypoint starts as root only to fix /data ownership, then runs tsundoku as PUID:PGID
# (default 1000:1000). With "user:" in compose it runs unprivileged from the start.
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/tsundoku-entrypoint"]
