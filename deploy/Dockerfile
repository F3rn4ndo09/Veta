# syntax=docker/dockerfile:1
#
# Veta image: SPA build (node) -> static Go binary -> distroless, nonroot.
# Build from the repository root:
#   docker build -f deploy/Dockerfile --build-arg VERSION=v0.1.0 -t veta:v0.1.0 .
#
# The base-image build args exist only so that a test harness can substitute
# equivalent images (deploy/scripts/smoke.sh behind a TLS-intercepting proxy);
# production uses the defaults.
ARG NODE_IMAGE=node:22
ARG GO_IMAGE=golang:1.27

FROM ${NODE_IMAGE} AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# vite.config.ts writes the build to ../internal/web/dist.
RUN mkdir -p /src/internal/web/dist && npm run build

FROM ${GO_IMAGE} AS build
ARG VERSION=dev
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/internal/web/dist/ internal/web/dist/
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/veta ./cmd/veta
# Mount point of the uploads volume: Docker seeds a new named volume with this
# directory's ownership, so the nonroot user can write to it.
RUN mkdir -p /out/files

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/veta /usr/local/bin/veta
COPY --from=build --chown=65532:65532 /out/files /var/lib/veta/files
USER nonroot:nonroot
EXPOSE 8080
ENV VETA_LISTEN_ADDR=:8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/veta", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/veta"]
CMD ["serve"]
