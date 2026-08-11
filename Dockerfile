# syntax=docker/dockerfile:1.7

FROM golang:1.25.1-alpine3.22 AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY *.go ./

ARG TARGETOS
ARG TARGETARCH
RUN go test ./... && \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/candles .

FROM alpine:3.22.1
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /work
COPY --from=builder /out/candles /usr/local/bin/candles
RUN chmod 0755 /usr/local/bin/candles && mkdir -p /data/reports

ENV TZ=UTC \
    INSTRUMENT=XAUUSD \
    START_MONTH=2003-05 \
    END_MONTH=2026-07 \
    BATCH_MONTHS=6 \
    MAX_THREADS=2 \
    MAX_MEMORY_USAGE=4294967296 \
    REPORT_PATH=/data/reports/xauusd-candles-2003-05-to-2026-07.tsv \
    CLICKHOUSE_HOST=geonera-clickhouse \
    CLICKHOUSE_PORT=9000 \
    CLICKHOUSE_DB=geonera \
    CLICKHOUSE_USER=geonera_admin \
    CLICKHOUSE_PASSWORD_FILE=/run/secrets/clickhouse_password

LABEL org.opencontainers.image.title="Geonera XAUUSD candle worker" \
      org.opencontainers.image.description="Monthly resumable XAUUSD candle backfill grouped by calendar half-years" \
      org.opencontainers.image.source="local-geonera-workspace"

ENTRYPOINT ["/usr/local/bin/candles"]
