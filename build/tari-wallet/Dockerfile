FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
WORKDIR /src
COPY --chmod=0644 build/tari-wallet/go.mod ./
COPY --chmod=0644 build/tari-wallet/launcher.go ./
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /tari-wallet-launcher .

FROM ghcr.io/tari-project/minotari_console_wallet:v6.3.0-mainnet@sha256:f7ed5e6242d2ab8ec166a28cfcf588d24b1274ea7fad581c63066a030ce521fb
USER 0
COPY --from=build --chmod=0755 /tari-wallet-launcher /usr/local/bin/tari-wallet-launcher
COPY --chmod=0644 build/tari-wallet/config.toml /var/tari/config/config.toml
RUN chmod 0755 /var/tari /var/tari/config && \
    mkdir -p /tari-wallet/private && chown -R 1000:1000 /tari-wallet
USER 1000:1000
STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/tari-wallet-launcher"]
