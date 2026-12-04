#!/bin/sh
set -eu

api_port=${API_PORT:-18085}
oidc_port=${SOURCE_SMOKE_OIDC_PORT:-19085}
project=${SOURCE_SMOKE_PROJECT_NAME:-recursos-source-smoke}
api_port="$api_port" oidc_port="$oidc_port" python3 - <<'PY'
import hashlib
import json
import os
import time
import urllib.error
import urllib.request

tenant_a = "11111111-1111-4111-8111-111111111111"
tenant_b = "22222222-2222-4222-8222-222222222222"
api = f"http://127.0.0.1:{os.environ['api_port']}"
issuer = f"http://127.0.0.1:{os.environ['oidc_port']}"
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

def request(method, path, token=None, body=None, headers=None, expected=200):
    request_headers = dict(headers or {})
    if token:
        request_headers["Authorization"] = f"Bearer {token}"
    request = urllib.request.Request(api + path, data=body, method=method, headers=request_headers)
    try:
        with opener.open(request, timeout=10) as response:
            status, response_headers, payload = response.status, response.headers, response.read()
    except urllib.error.HTTPError as response:
        status, response_headers, payload = response.code, response.headers, response.read()
    if status != expected:
        raise SystemExit(f"{method} {path}: HTTP {status}, expected {expected}; response={payload[:240]!r}")
    return response_headers, payload

def token(kind):
    _, payload = request_issuer(issuer + "/token/" + kind)
    return json.loads(payload)["access_token"]

def request_issuer(url):
    try:
        with opener.open(url, timeout=10) as response:
            return response.headers, response.read()
    except urllib.error.HTTPError as response:
        raise SystemExit(f"synthetic issuer HTTP {response.code}")

for _ in range(50):
    try:
        request_issuer(issuer + "/healthz")
        break
    except urllib.error.URLError:
        time.sleep(0.2)
else:
    raise SystemExit("synthetic issuer did not become ready")

def json_request(method, path, bearer, tenant_id, value=None, expected=200):
    body = None if value is None else json.dumps(value, separators=(",", ":")).encode()
    headers = {"X-Tenant-ID": tenant_id}
    if body is not None:
        headers["Content-Type"] = "application/json"
    response_headers, payload = request(method, path, bearer, body, headers, expected)
    return response_headers, json.loads(payload) if payload else None

def multipart(metadata, filename, content):
    boundary = "r007-smoke-boundary"
    payload = (
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"metadata\"\r\n"
        "Content-Type: application/json\r\n\r\n"
        + json.dumps(metadata, separators=(",", ":"))
        + f"\r\n--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{filename}\"\r\n"
        "Content-Type: text/csv\r\n\r\n"
    ).encode() + content + f"\r\n--{boundary}--\r\n".encode()
    return payload, f"multipart/form-data; boundary={boundary}"

admin = token("platform-admin")
operator = token("source-operator")
reader_a = token("reader-a")
reader_b = token("reader-b")

_, _ = json_request("POST", "/v1/sources", admin, tenant_a, {
    "id": "SMOKE-SOURCE", "name": "R-007 synthetic source", "scope": "municipal",
    "discovery_status": "P", "official_url": "https://example.invalid/r007",
    "proposed_method": "synthetic smoke", "metadata": {"synthetic": True},
}, expected=201)
_, source = json_request("GET", "/v1/sources/SMOKE-SOURCE", reader_a, tenant_a)
if source["id"] != "SMOKE-SOURCE":
    raise SystemExit("source catalog lookup did not return the registered source")

_, _ = json_request("POST", "/v1/sources/SMOKE-SOURCE/datasets", admin, tenant_a, {
    "dataset_id": "municipalities", "name": "Synthetic municipality dataset",
    "adapter_version": "manual-v1", "schema_version": "v1", "auth_ref": "none",
    "coverage": {"status": "synthetic_fixture"}, "pagination_type": "manual", "cadence": "manual",
    "keys": ["external_key"], "source_timezone": "UTC", "visibility": "private",
    "license": "synthetic-only", "metadata": {"fixture": True},
}, expected=201)
_, dataset = json_request("GET", "/v1/sources/SMOKE-SOURCE/datasets/municipalities", reader_a, tenant_a)
if dataset["visibility"] != "private" or dataset["schema_version"] != "v1":
    raise SystemExit("dataset catalog lookup did not preserve visibility/schema version")

metadata = {
    "external_key": "row-1", "observed_at": "2026-12-04T12:00:00Z",
    "mapping_version": "mapping-v1", "entity_type": "document",
    "fields": {"municipality_ibge": "4207304", "official_code": "SMOKE-4207304"},
    "locator": {"row": 2, "sheet": "Synthetic"},
    "metadata": {"record_kind": "export_row"}, "coverage": {"period": "2026", "complete": False},
    "response_metadata": {"etag": "synthetic-r007"},
    "source_url": "https://example.invalid/r007/export.csv", "source_version": "synthetic-1",
}
csv = b"municipality_ibge,name\n4207304,Imbituba synthetic\n"
body, content_type = multipart(metadata, "../../outside/fixture.csv", csv)
headers, payload = request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/artifacts", operator, body,
                           {"X-Tenant-ID": tenant_a, "Content-Type": content_type}, 201)
first = json.loads(payload)
expected_hash = hashlib.sha256(csv).hexdigest()
artifact = first["artifact"]
if artifact["content_sha256"] != expected_hash or artifact["source_id"] != "SMOKE-SOURCE" or artifact["tenant_id"] != tenant_a:
    raise SystemExit("stored artifact did not preserve origin, tenant, or server-computed checksum")
if artifact.get("municipality_ibge") != "4207304" or first["observation"].get("municipality_ibge") != "4207304":
    raise SystemExit("municipality classification was not derived from the raw CSV")
if first["observation"]["schema_version"] != "v1" or first["observation"]["mapping_version"] != "mapping-v1":
    raise SystemExit("observation did not preserve schema and mapping versions")
if first["observation"]["metadata"] != metadata["metadata"] or first["observation"]["coverage"] != metadata["coverage"]:
    raise SystemExit("observation did not preserve metadata and coverage")
if first["artifact"]["metadata"] != metadata["response_metadata"]:
    raise SystemExit("raw artifact did not preserve sanitized response metadata")

headers, payload = request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/artifacts", operator, body,
                           {"X-Tenant-ID": tenant_a, "Content-Type": content_type}, 200)
duplicate = json.loads(payload)
if not duplicate["duplicate"] or duplicate["artifact"]["id"] != artifact["id"]:
    raise SystemExit("re-upload of the same content was not idempotent")

reprocessed_metadata = {
    "mapping_version": "mapping-v2",
    "column_map": {"municipality_ibge": "municipality_ibge", "name": "name"},
}
_, reprocessed = json_request("POST", "/v1/artifacts/" + artifact["id"] + "/observations", operator, tenant_a,
                              reprocessed_metadata, expected=201)
if reprocessed["duplicate"] or reprocessed["artifact"]["id"] != artifact["id"] or reprocessed["observation"]["version"] != 2 or \
        reprocessed["observation"]["fields"] != {"municipality_ibge": "4207304", "name": "Imbituba synthetic"} or \
        reprocessed["observation"]["metadata"] != metadata["metadata"]:
    raise SystemExit("stored-raw reprocessing did not append a versioned observation to the original artifact")

multi_record = dict(metadata)
multi_record["external_key"] = "municipality-4207304-multiple"
multi_csv = b"municipality_ibge,name\n4207304,First synthetic\n4207304,Second synthetic\n"
multi_body, multi_type = multipart(multi_record, "multi.csv", multi_csv)
_, multi_payload = request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/artifacts", operator, multi_body,
                           {"X-Tenant-ID": tenant_a, "Content-Type": multi_type}, 201)
multi_artifact = json.loads(multi_payload)["artifact"]
json_request("POST", "/v1/artifacts/" + multi_artifact["id"] + "/observations", operator, tenant_a,
             reprocessed_metadata, expected=422)

mismatched_metadata = dict(metadata)
mismatched_metadata["external_key"] = "municipality-mismatch"
mismatch_body, mismatch_type = multipart(mismatched_metadata, "mismatch.csv", b"municipality_ibge,name\n4305108,Other city\n")
request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/artifacts", operator, mismatch_body,
        {"X-Tenant-ID": tenant_a, "Content-Type": mismatch_type}, 400)

mixed_metadata = dict(metadata)
mixed_metadata["external_key"] = "mixed-municipality-raw"
mixed_body, mixed_type = multipart(mixed_metadata, "mixed.csv",
                                   b"municipality_ibge,name\n4207304,Imbituba\n4305108,Other city\n")
request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/artifacts", operator, mixed_body,
        {"X-Tenant-ID": tenant_a, "Content-Type": mixed_type}, 400)

_, metadata_response = json_request("GET", "/v1/artifacts/" + artifact["id"], reader_a, tenant_a)
if metadata_response["artifact"]["content_sha256"] != expected_hash or metadata_response["observation"]["source_id"] != "SMOKE-SOURCE" or \
        metadata_response["observation"]["mapping_version"] != "mapping-v2" or \
        metadata_response["observation"]["metadata"] != metadata["metadata"] or \
        metadata_response["observation"]["coverage"] != metadata["coverage"]:
    raise SystemExit("authorized artifact lookup did not return source and checksum")
response_headers, returned = request("GET", "/v1/artifacts/" + artifact["id"] + "/content", reader_a)
if returned != csv or response_headers.get("X-Content-SHA256") != expected_hash:
    raise SystemExit("authorized artifact content or checksum header did not match the upload")

request("GET", "/v1/artifacts/" + artifact["id"], reader_b, expected=404)
response_headers, denied = request("GET", "/v1/artifacts/" + artifact["id"] + "/content", reader_b, expected=404)
if csv in denied:
    raise SystemExit("cross-tenant raw content was exposed")

too_large, too_large_type = multipart(metadata, "too-large.csv", b"x" * (int(os.environ.get("SOURCE_SMOKE_MAX_BYTES", "256")) + 1))
request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/artifacts", operator, too_large,
        {"X-Tenant-ID": tenant_a, "Content-Type": too_large_type}, 413)

print("Source catalog: registered and retrieved synthetic source/dataset")
print("Artifact import: HTTP 201; source, tenant, schema and mapping provenance recorded")
print("Checksum/content: SHA-256 matches; authorized download returned exact synthetic CSV")
print("Metadata/reprocess: observation metadata and coverage persisted; mapping v2 became observation version 2")
print("Municipality isolation: all CSV rows verified; mismatched metadata and mixed-city raw rejected HTTP 400")
print("Idempotency/limits: duplicate HTTP 200; oversized upload HTTP 413")
print("Tenant isolation: tenant A HTTP 200; tenant B HTTP 404 with no raw content")
PY

audit_counts=$(docker exec "${project}-postgres-1" psql --no-psqlrc --tuples-only --no-align --field-separator='|' \
	-U "${POSTGRES_USER:-recursos_admin}" -d "${POSTGRES_DB:-recursos}" -c "
SELECT
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='artifact.write' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='observation.reprocess' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-reader-a' AND action='artifact.read' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-reader-b' AND action='artifact.read' AND outcome='denied' AND reason_code='not_found');")
if [ "$audit_counts" != "3|1|2|2" ]; then
	echo "Unexpected R-007 audit results: $audit_counts" >&2
	exit 1
fi
echo "Audit events: write/reprocess/read/denial attribution verified (3|1|2|2)"
