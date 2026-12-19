# syntax=docker/dockerfile:1
#
# Veta image: SPA build (node) -> static Go binary -> distroless, nonroot.
# Build from the repository root:
#   docker build -f deploy/Dockerfile --build-arg VERSION=v0.1.0 -t veta:v0.1.0 .
#
# Behind a TLS-intercepting proxy only (never needed in production), pass the
# proxy as the standard HTTPS_PROXY build arg and its CA as a build secret:
#   --secret id=build_ca,src=/path/to/ca.pem
# The secret is mounted for single RUN steps and never stored in a layer.

FROM node:22 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=secret,id=build_ca \
    if [ -s /run/secrets/build_ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/build_ca; fi; \
    npm ci --no-audit --no-fund
COPY web/ ./
# vite.config.ts writes the build to ../internal/web/dist.
RUN mkdir -p /src/internal/web/dist && npm run build

FROM golang:1.27 AS build
ARG VERSION=dev
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN --mount=type=secret,id=build_ca \
    if [ -s /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/internal/web/dist/ internal/web/dist/
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/veta ./cmd/veta

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/veta /usr/local/bin/veta
USER nonroot:nonroot
EXPOSE 8080
ENV VETA_LISTEN_ADDR=:8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/veta", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/veta"]
CMD ["serve"]
