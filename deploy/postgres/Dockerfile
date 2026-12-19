# syntax=docker/dockerfile:1
#
# PostgreSQL 18 + pgBackRest for Veta.
#
# Base: Ubuntu 26.04 LTS, whose archive ships postgresql-18 and pgbackrest
# (ruling R27: the PGDG route on postgres:18 could not be built and tested
# where this image was developed; Ubuntu keeps one tested image). Binaries
# live in /usr/lib/postgresql/18/bin. The server runs as the unprivileged
# `postgres` user.
#
# Behind a TLS-intercepting proxy only (never needed in production), pass the
# proxy as the standard HTTPS_PROXY build arg and its CA as a build secret
# (--secret id=build_ca,src=ca.pem): apt then uses HTTPS with that CA for this
# build step only; nothing of it remains in the image.

FROM ubuntu:26.04

ARG DEBIAN_FRONTEND=noninteractive
ENV PG_MAJOR=18
ENV PATH=/usr/lib/postgresql/${PG_MAJOR}/bin:$PATH \
    PGDATA=/var/lib/postgresql/data \
    LANG=C.UTF-8

# postgresql-common would create a "main" cluster on install: Veta's
# entrypoint creates its own in PGDATA instead.
RUN --mount=type=secret,id=build_ca,mode=0444 \
    set -eu; \
    mkdir -p /etc/postgresql-common/createcluster.d; \
    echo 'create_main_cluster = false' > /etc/postgresql-common/createcluster.d/00-veta.conf; \
    if [ -s /run/secrets/build_ca ]; then \
        echo 'Acquire::https::CAInfo "/run/secrets/build_ca";' > /etc/apt/apt.conf.d/99build-ca; \
        sed -i 's|http://|https://|g' /etc/apt/sources.list.d/ubuntu.sources; \
    fi; \
    apt-get update; \
    apt-get install -y --no-install-recommends "postgresql-${PG_MAJOR}" pgbackrest; \
    if [ -f /etc/apt/apt.conf.d/99build-ca ]; then \
        rm /etc/apt/apt.conf.d/99build-ca; \
        sed -i 's|https://|http://|g' /etc/apt/sources.list.d/ubuntu.sources; \
    fi; \
    rm -rf /var/lib/apt/lists/*; \
    postgres --version; pgbackrest version

COPY postgresql.conf pg_hba.conf /etc/veta-postgres/
COPY pgbackrest.conf /etc/pgbackrest/pgbackrest.conf
COPY --chmod=0755 docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh

# Volume mount points owned by postgres, so new named volumes inherit it.
RUN set -eu; \
    install -d -o postgres -g postgres -m 0700 "$PGDATA" /var/lib/pgbackrest; \
    install -d -o postgres -g postgres -m 0775 /var/run/postgresql

USER postgres
VOLUME ["/var/lib/postgresql/data", "/var/lib/pgbackrest"]
EXPOSE 5432
STOPSIGNAL SIGINT
# TCP on purpose: during first-boot setup the server listens only on the
# Unix socket, so "healthy" means the final server is up.
HEALTHCHECK --interval=5s --timeout=5s --start-period=30s --retries=10 \
    CMD ["pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", "postgres"]
ENTRYPOINT ["docker-entrypoint.sh"]
CMD ["postgres"]
