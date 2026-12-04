#!/bin/sh
set -eu

: "${DATABASE_PASSWORD:?DATABASE_PASSWORD must be configured for the API database role}"

escaped_password=$(printf '%s' "$DATABASE_PASSWORD" | sed "s/'/''/g")
{
	printf "CREATE ROLE recursos_api LOGIN INHERIT PASSWORD '%s';\n" "$escaped_password"
	printf 'GRANT recursos_app TO recursos_api;\n'
} | psql --no-psqlrc --set=ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB"
unset escaped_password
