#!/bin/sh
set -eu

api_url="http://127.0.0.1:${API_PORT:-18084}"
web_url="http://127.0.0.1:${WEB_PORT:-15173}"

wait_for() {
	url=$1
	timeout_seconds=90
	started_at=$(date +%s)
	until curl --connect-timeout 2 --max-time 5 --fail --silent "$url" >/dev/null; do
		elapsed=$(( $(date +%s) - started_at ))
		if [ "$elapsed" -ge "$timeout_seconds" ]; then
			printf '::error title=app-smoke-timeout::Timed out waiting for %s after %s seconds\n' "$url" "$timeout_seconds"
			return 1
		fi
		sleep 1
	done
}

wait_for "$api_url/readyz"
wait_for "$web_url/"
health=$(curl --fail --silent "$api_url/healthz")
ready=$(curl --fail --silent "$api_url/readyz")
web_health=$(curl --fail --silent "$web_url/api/healthz")
private_status=$(curl --silent --output /dev/null --write-out '%{http_code}' "$api_url/v1/tenants/11111111-1111-4111-8111-111111111111")
source_status=$(curl --silent --output /dev/null --write-out '%{http_code}' "$api_url/v1/sources/SMOKE-SOURCE")
artifact_status=$(curl --silent --output /dev/null --write-out '%{http_code}' -X POST "$api_url/v1/sources/SMOKE-SOURCE/datasets/fixture/artifacts")

[ "$health" = '{"status":"ok"}' ]
[ "$ready" = '{"status":"ready"}' ]
[ "$web_health" = "$health" ]
[ "$private_status" = "503" ]
[ "$source_status" = "503" ]
[ "$artifact_status" = "503" ]
curl --fail --silent "$web_url/" | grep -q '<title>RECURSUS</title>'

printf 'GET /healthz: %s\n' "$health"
printf 'GET /readyz: %s\n' "$ready"
printf 'GET /api/healthz through web: %s\n' "$web_health"
printf 'GET private tenant without OIDC config: %s (closed)\n' "$private_status"
printf 'GET source catalog without OIDC config: %s (closed)\n' "$source_status"
printf 'POST raw artifact without OIDC config: %s (closed)\n' "$artifact_status"
printf 'GET /: RECURSUS web shell served\n'
