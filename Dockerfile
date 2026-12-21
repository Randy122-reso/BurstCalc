# Build stage: Go 1.24 statis. TARGETARCH diisi BuildKit saat buildx --platform.
FROM golang:1.24-alpine AS build
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" \
    -o /out/burst-calc ./cmd/burst-calc

# Runtime scratch: tanpa shell, tanpa volume, user non-root 65534:65534.
# Tanpa tzdata dan tanpa env TZ; log server memakai UTC, waktu UI dari browser.
FROM scratch
COPY --from=build /out/burst-calc /burst-calc
USER 65534:65534
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/burst-calc", "healthcheck"]
ENTRYPOINT ["/burst-calc"]
