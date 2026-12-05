# syntax=docker/dockerfile:1

FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/cob-short-link ./cmd/server

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g 10001 -S cobshortlink \
    && adduser -u 10001 -S -G cobshortlink -h /app cobshortlink \
    && mkdir -p /app/config /app/data /app/data/pic /app/data/geo /app/data/tmp \
    && chown -R 10001:10001 /app
WORKDIR /app
COPY --from=build /out/cob-short-link /app/cob-short-link
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
RUN chmod +x /app/docker-entrypoint.sh

ENV TZ=Asia/Shanghai \
    COB_SHORT_LINK_DATA_DIR=/app/data \
    COB_SHORT_LINK_CONFIG=/app/config/config.json \
    COB_SHORT_LINK_ADMIN_ADDR=:8080 \
    COB_SHORT_LINK_SHORT_ADDR=:8081 \
    COB_SHORT_LINK_LOG_FORMAT=json

USER 10001:10001
EXPOSE 8080 8081
VOLUME ["/app/config", "/app/data"]

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -q -O - http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/app/docker-entrypoint.sh"]
