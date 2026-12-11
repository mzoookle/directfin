FROM docker.io/library/golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY internal ./internal
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X directfin/internal/buildinfo.Version=${VERSION}" -o /directfin ./cmd/directfin
RUN apk add --no-cache ca-certificates
RUN cp -L /etc/ssl/certs/ca-certificates.crt /ca-bundle.crt
FROM scratch
LABEL org.opencontainers.image.title="Directfin" org.opencontainers.image.licenses="AGPL-3.0-only"
COPY LICENSE /licenses/Directfin-LICENSE
COPY --from=build /usr/local/go/LICENSE /licenses/Go-LICENSE
COPY --from=build /directfin /directfin
COPY --from=build /ca-bundle.crt /etc/ssl/certs/ca-certificates.crt
USER 65532:65532
EXPOSE 8096 8097 32400 8200 1900/udp
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s CMD ["/directfin", "healthcheck"]
ENTRYPOINT ["/directfin"]
