# syntax=docker/dockerfile:1
#
# veta-public image: static Go binary -> distroless, nonroot. No SPA, no
# database driver. Build from the repository root:
#   docker build -f deploy/public/Dockerfile --build-arg VERSION=v0.2.0 -t veta-public:v0.2.0 .
ARG GO_IMAGE=golang:1.27

FROM ${GO_IMAGE} AS build
ARG VERSION=dev
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/veta-public ./cmd/veta-public
# Mount point of the cache volume, owned by nonroot (Docker seeds a new
# named volume with this ownership).
RUN mkdir -p /out/cache

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/veta-public /usr/local/bin/veta-public
COPY --from=build --chown=65532:65532 /out/cache /var/cache/veta-public
USER nonroot:nonroot
EXPOSE 8090
ENV VETA_PUBLIC_LISTEN=:8090 VETA_PUBLIC_CACHE_DIR=/var/cache/veta-public
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/veta-public", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/veta-public"]
CMD ["serve"]
