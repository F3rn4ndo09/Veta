#!/usr/bin/env bash
# Entrypoint of the Veta db image. On first boot it creates the cluster, the
# application role and database; on every boot it syncs the role password
# from VETA_DB_PASSWORD and makes sure the pgBackRest stanza exists, then
# runs postgres in the foreground. Other commands (pgbackrest, psql, ...) are
# executed as given.
set -euo pipefail

CONF=/etc/veta-postgres/postgresql.conf
STANZA=veta

if [ "$#" -gt 0 ] && [ "$1" != "postgres" ]; then
	exec "$@"
fi

: "${VETA_DB_PASSWORD:?VETA_DB_PASSWORD is required}"
: "${PGDATA:?PGDATA is required}"

if [ ! -s "$PGDATA/PG_VERSION" ]; then
	echo "entrypoint: initializing cluster in $PGDATA"
	initdb -D "$PGDATA" -U postgres --encoding=UTF8 --locale=C.UTF-8 \
		--auth-local=peer --auth-host=scram-sha-256 --data-checksums
fi

# Setup runs with the Unix socket only: no client can connect and the TCP
# health check stays red until the final server starts.
pg_ctl -D "$PGDATA" -w -t 120 -o "-c config_file=$CONF -c listen_addresses=''" start

# After a pgBackRest restore the server first replays WAL (read-only); the
# setup below needs a writable primary, so wait for the promotion
# (restore with --target-action=promote, or no target at all).
until [ "$(psql -X -U postgres -d postgres -Atc 'SELECT pg_is_in_recovery()')" = f ]; do
	echo "entrypoint: waiting for recovery to finish"
	sleep 2
done

psql -v ON_ERROR_STOP=1 -U postgres -d postgres <<'SQL'
\getenv pw VETA_DB_PASSWORD
SELECT NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'veta') AS create_role \gset
\if :create_role
CREATE ROLE veta LOGIN;
\endif
ALTER ROLE veta PASSWORD :'pw';
SELECT NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'veta') AS create_db \gset
\if :create_db
CREATE DATABASE veta OWNER veta;
\endif
SQL

# Idempotent: a no-op when the stanza already matches this cluster.
pgbackrest --stanza="$STANZA" stanza-create

pg_ctl -D "$PGDATA" -w -t 120 -m fast stop

exec postgres -D "$PGDATA" -c config_file="$CONF"
