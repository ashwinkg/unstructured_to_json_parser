# Multi-stage Dockerfile producing a minimal single-binary JSONForge container
FROM golang:1.26-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/jsonforge ./cmd/jsonforge

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -u 10001 jsonforge && \
    mkdir -p /data && chown jsonforge:jsonforge /data

COPY --from=builder /out/jsonforge /usr/local/bin/jsonforge

USER jsonforge
WORKDIR /data

ENV JSONFORGE_ADDR=":8080" \
    JSONFORGE_DB_PATH="/data/jsonforge.db"

EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/jsonforge"]
