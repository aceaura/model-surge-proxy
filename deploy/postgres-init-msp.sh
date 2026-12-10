#!/bin/sh
# Run inside a PostgreSQL container during first-time initialization. The
# database and role are independent of model-surge-upstream's tables.
set -eu
: "${MSP_PG_PASSWORD:?MSP_PG_PASSWORD is required}"

escaped_password=$(printf '%s' "$MSP_PG_PASSWORD" | sed "s/'/''/g")
if [ "$(psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" -tAc "SELECT 1 FROM pg_roles WHERE rolname='msp'")" = "1" ]; then
  psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" --set=ON_ERROR_STOP=1 \
    -c "ALTER ROLE msp LOGIN PASSWORD '$escaped_password';"
else
  psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" --set=ON_ERROR_STOP=1 \
    -c "CREATE ROLE msp LOGIN PASSWORD '$escaped_password';"
fi
if [ "$(psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" -tAc "SELECT 1 FROM pg_database WHERE datname='msp'")" != "1" ]; then
  createdb --username "$POSTGRES_USER" --owner=msp msp
fi
psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" --set=ON_ERROR_STOP=1 \
  -c 'ALTER DATABASE msp OWNER TO msp; GRANT ALL ON DATABASE msp TO msp;'
psql --username "$POSTGRES_USER" --dbname msp --set=ON_ERROR_STOP=1 -c 'GRANT ALL ON SCHEMA public TO msp;'
