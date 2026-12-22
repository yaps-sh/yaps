FROM alpine:3

RUN apk add --no-cache ca-certificates \
    && addgroup -S yaps && adduser -S yaps -G yaps \
    && mkdir -p /data/data && chown -R yaps:yaps /data

ARG TARGETPLATFORM
COPY $TARGETPLATFORM/yaps /usr/local/bin/yaps

USER yaps
WORKDIR /data

EXPOSE 3000

# Reads http.listen_addr from config.toml, so it follows a custom port. Override it
# when running with -config (see the README). The start period covers migrations
# and the version check.
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD ["/usr/local/bin/yaps", "healthcheck"]

ENTRYPOINT ["/usr/local/bin/yaps"]