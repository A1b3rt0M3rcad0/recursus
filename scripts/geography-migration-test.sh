#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
container_name="recursos-geography-migration-$$"
test_password=dev
bootstrap_sql=$(mktemp)
api_role_script=$(mktemp)
cp "$root/migrations/000001_bootstrap.sql" "$bootstrap_sql"
cp "$root/scripts/create-api-role.sh" "$api_role_script"
chmod 0444 "$bootstrap_sql"
chmod 0555 "$api_role_script"
cleanup() {
	docker rm -f "$container_name" >/dev/null 2>&1 || true
	rm -f "$bootstrap_sql" "$api_role_script"
}
trap cleanup EXIT HUP INT TERM

docker run --rm --detach \
	--name "$container_name" \
	--env POSTGRES_DB=recursos \
	--env POSTGRES_USER=recursos \
	--env "POSTGRES_PASSWORD=$test_password" \
	--mount "type=bind,src=$bootstrap_sql,dst=/docker-entrypoint-initdb.d/000001_bootstrap.sql,readonly" \
	--mount "type=bind,src=$api_role_script,dst=/tmp/create-api-role.sh,readonly" \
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
docker exec "$container_name" psql --no-psqlrc --set=ON_ERROR_STOP=1 -U recursos -d recursos \
	--command 'CREATE ROLE recursos_app LOGIN SUPERUSER CREATEDB CREATEROLE REPLICATION BYPASSRLS'
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000003_auth_audit.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/geography-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/auth-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000004_sources_artifacts.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/source-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000005_sync_jobs.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/sync-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000006_canonical_amendments.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/canonical-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000007_financial_events.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/financial-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000008_manual_imports.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/manual-import-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000009_identity_resolution.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/identity-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000010_canonical_query_permissions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000011_reconciliation_external_links.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/reconciliation-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000012_public_source_ingestor.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/public-source-ingestor-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000013_worker_audit_transport.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/worker-audit-migration-assertions.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/migrations/000014_financial_document_links.sql"
docker exec -i "$container_name" psql -v ON_ERROR_STOP=1 -U recursos -d recursos < "$root/scripts/financial-document-link-migration-assertions.sql"
schema_version=$(docker exec "$container_name" psql --no-psqlrc --tuples-only --no-align -U recursos -d recursos --command 'SELECT MAX(version) FROM schema_migrations')
if [ "$schema_version" != "14" ]; then
	echo "expected schema version 14 after financial document link migration; got $schema_version" >&2
	exit 1
fi
docker exec --env POSTGRES_USER=recursos --env POSTGRES_DB=recursos --env "DATABASE_PASSWORD=$test_password" "$container_name" /tmp/create-api-role.sh
docker exec --env POSTGRES_USER=recursos --env POSTGRES_DB=recursos --env "DATABASE_PASSWORD=$test_password" "$container_name" /tmp/create-api-role.sh
docker exec "$container_name" psql --no-psqlrc --set=ON_ERROR_STOP=1 -U recursos -d recursos \
	--command 'ALTER ROLE recursos_api SUPERUSER CREATEDB CREATEROLE REPLICATION BYPASSRLS'
docker exec --env POSTGRES_USER=recursos --env POSTGRES_DB=recursos --env "DATABASE_PASSWORD=$test_password" "$container_name" /tmp/create-api-role.sh
api_login=$(docker exec --env "PGPASSWORD=$test_password" "$container_name" psql --no-psqlrc --set=ON_ERROR_STOP=1 --tuples-only --no-align -h 127.0.0.1 -U recursos_api -d recursos --command "SELECT CASE WHEN current_user = 'recursos_api' AND pg_has_role(current_user, 'recursos_app', 'member') AND (SELECT rolinherit AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls FROM pg_roles WHERE rolname = current_user) THEN 'PASS' ELSE 'FAIL' END")
if [ "$api_login" != "PASS" ]; then
	echo "The recursos_api role could not authenticate as a member of recursos_app" >&2
	exit 1
fi
echo "PASS: v1 database upgraded to v14; geography, tenant RLS, audit, source artifacts, sync queue, canonical domain, financial events, manual import, identity, query permissions, reconciliation/link ceiling, public source ingestor, worker audit and financial document link assertions passed"
