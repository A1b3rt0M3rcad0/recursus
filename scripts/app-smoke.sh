#!/bin/sh
set -eu

api_url="http://127.0.0.1:${API_PORT:-18084}"
web_url="http://127.0.0.1:${WEB_PORT:-15173}"

wait_for() {
	url=$1
	attempt=0
	until curl --fail --silent "$url" >/dev/null; do
		attempt=$((attempt + 1))
		if [ "$attempt" -ge 30 ]; then
			echo "Timed out waiting for $url" >&2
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

[ "$health" = '{"status":"ok"}' ]
[ "$ready" = '{"status":"ready"}' ]
[ "$web_health" = "$health" ]
curl --fail --silent "$web_url/" | grep -q '<title>RECURSUS</title>'

printf 'GET /healthz: %s\n' "$health"
printf 'GET /readyz: %s\n' "$ready"
printf 'GET /api/healthz through web: %s\n' "$web_health"
printf 'GET /: RECURSUS web shell served\n'
