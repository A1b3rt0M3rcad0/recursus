#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
container_name="recursos-geography-migration-$$"
bootstrap_sql=$(mktemp)
cp "$root/migrations/000001_bootstrap.sql" "$bootstrap_sql"
chmod 0444 "$bootstrap_sql"
cleanup() {
	docker rm -f "$container_name" >/dev/null 2>&1 || true
	rm -f "$bootstrap_sql"
}
trap cleanup EXIT HUP INT TERM

docker run --rm --detach \
	--name "$container_name" \
	--env POSTGRES_DB=recursos \
	--env POSTGRES_USER=recursos \
	--env POSTGRES_PASSWORD=test-only \
	--mount "type=bind,src=$bootstrap_sql,dst=/docker-entrypoint-initdb.d/000001_bootstrap.sql,readonly" \
	postgres:18.1-alpine >/dev/null

attempt=0

while :; do
	if baseline=$(docker exec "$container_name" psql -X -At -U recursos -d recursos -c 'SELECT MAX(version) FROM schema_migrations' 2>/dev/null) && [ "$baseline" = "1" ]; then
		break
	fi
	attempt=$((attempt + 1))
	if [ "$attempt" -ge 30 ]; then
		echo "PostgreSQL did not finish the v1 bootstrap for the geography migration test" >&2
		docker logs "$container_name" >&2 || true
		exit 1
	fi
	sleep 1
done

docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000002_geography_tenancy.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000003_auth_audit.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/geography-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/auth-migration-assertions.sql"
echo "PASS: v1 database upgraded to v3; geography, tenant RLS, audit grants and audit persistence passed"
