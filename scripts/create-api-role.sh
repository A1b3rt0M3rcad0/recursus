#!/bin/sh
set -eu

: "${DATABASE_PASSWORD:?DATABASE_PASSWORD must be configured for the API database role}"

escaped_password=$(printf '%s' "$DATABASE_PASSWORD" | sed "s/'/''/g")
role_exists=$(psql --no-psqlrc --tuples-only --no-align --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
	--command "SELECT 1 FROM pg_roles WHERE rolname = 'recursos_api'")
if [ "$role_exists" = "1" ]; then
	role_statement="ALTER ROLE recursos_api WITH LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '$escaped_password';"
else
	role_statement="CREATE ROLE recursos_api LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '$escaped_password';"
fi
{
	printf '%s\n' "$role_statement"
	printf 'GRANT recursos_app TO recursos_api;\n'
} | psql --no-psqlrc --set=ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB"
unset escaped_password
unset role_exists role_statement
