# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS builder

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=v3.0.1

WORKDIR /src
COPY go.mod assets.go ./
COPY config.conf ./
COPY cf_ddns/ip.txt cf_ddns/ipv6.txt ./cf_ddns/
COPY web/static/index.html ./web/static/
COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN set -eux; \
    GOARM_VAL=""; \
    ARM_VARIANT=""; \
    if [ "$TARGETARCH" = "arm" ] && [ "$TARGETVARIANT" = "v7" ]; then \
        GOARM_VAL="7"; \
        ARM_VARIANT="armv7"; \
    elif [ "$TARGETARCH" = "arm" ] && [ "$TARGETVARIANT" = "v6" ]; then \
        GOARM_VAL="6"; \
        ARM_VARIANT="armv6"; \
    fi; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" GOARM="$GOARM_VAL" \
    go build -trimpath \
        -ldflags="-s -w -X main.Version=${VERSION} -X github.com/xbajiu/CloudFastDDNS/internal/cfst.ArmVariant=${ARM_VARIANT}" \
        -o /out/cloudfastddns ./cmd/cloudfastddns

FROM alpine:3.19

LABEL maintainer="cloudfastddns" \
      description="CloudFastDDNS - Go single-binary Dockerized CloudflareSpeedTest DDNS with Web UI on port 9909"

RUN apk add --no-cache ca-certificates tzdata && \
    cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime && \
    echo "Asia/Shanghai" > /etc/timezone && \
    mkdir -p /opt/cloudfastddns /app

ENV TZ=Asia/Shanghai \
    DATA_DIR=/opt/cloudfastddns \
    PORT=9909

WORKDIR /app
COPY --from=builder /out/cloudfastddns /app/cloudfastddns

VOLUME ["/opt/cloudfastddns"]
EXPOSE 9909

ENTRYPOINT ["/app/cloudfastddns"]
