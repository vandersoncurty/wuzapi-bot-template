# syntax=docker/dockerfile:1.7

# ---- build -----------------------------------------------------------------
FROM golang:1.24-alpine AS build

WORKDIR /src

# Cache module downloads separately from the source.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/bot ./cmd/bot \
    && mkdir -p /out/data

# ---- runtime ---------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app

# Keep runtime state on the volume, including when the image runs without
# docker-compose overrides.
ENV BOT_DB_PATH=/data/bot.db \
    AI_SOUL_PATH=/data/SOUL.md \
    AI_MEMORY_MIRROR_DIR=/data/memory

COPY --from=build --chown=nonroot:nonroot /out/bot /app/bot

# SQLite database, SOUL.md and the optional memory mirror live here. The
# directory is created in the build stage so the nonroot user owns the volume.
COPY --from=build --chown=nonroot:nonroot /out/data /data
VOLUME ["/data"]

EXPOSE 8080 8081

USER nonroot:nonroot

ENTRYPOINT ["/app/bot"]
