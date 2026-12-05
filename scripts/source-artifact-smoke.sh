#!/bin/sh
set -eu

api_port=${API_PORT:-18085}
oidc_port=${SOURCE_SMOKE_OIDC_PORT:-19085}
project=${SOURCE_SMOKE_PROJECT_NAME:-recursos-source-smoke}
api_port="$api_port" oidc_port="$oidc_port" python3 - <<'PY'
import hashlib
import io
import json
import os
import time
import urllib.error
import urllib.request
import zipfile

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

def multipart(metadata, filename, content, part_type="text/csv"):
    boundary = "r007-smoke-boundary"
    payload = (
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"metadata\"\r\n"
        "Content-Type: application/json\r\n\r\n"
        + json.dumps(metadata, separators=(",", ":"))
        + f"\r\n--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{filename}\"\r\n"
        f"Content-Type: {part_type}\r\n\r\n"
    ).encode() + content + f"\r\n--{boundary}--\r\n".encode()
    return payload, f"multipart/form-data; boundary={boundary}"

admin = token("platform-admin")
operator = token("source-operator")
operator_b = token("source-operator-b")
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

manual_import_input = {
    "mapping_version": "manual-mapping-v1",
    "entity_type": "financial_event",
    "parser": {
        "encoding": "auto",
        "delimiter": ",",
        "header_row": 1,
        "external_key_column": "id",
        "observed_at_column": "date",
        "observed_at_layouts": ["2006-01-02"],
        "columns": {
            "id": {"target": "official_id", "type": "identifier", "required": True},
            "amount": {"target": "amount", "type": "money"},
        },
    },
}
manual_csv = b"id,date,amount\n00123,2025-01-01,0\n00124,2025-01-02,1\n00125,not-a-date,3\n"
manual_body, manual_type = multipart(manual_import_input, "manual.csv", manual_csv)
_, manual_payload = request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/imports", operator, manual_body,
                            {"X-Tenant-ID": tenant_a, "Content-Type": manual_type}, 201)
manual_import = json.loads(manual_payload)
manual_id = manual_import["id"]
manual_hash = hashlib.sha256(manual_csv).hexdigest()
if manual_import["status"] != "previewed" or manual_import["artifact"]["content_sha256"] != manual_hash or \
        manual_import["report"]["content_sha256"] != manual_hash or \
        manual_import["report"]["input_count"] != 3 or manual_import["report"]["accepted_count"] != 2 or \
        manual_import["report"]["rejected_count"] != 1 or len(manual_import["report"]["sample"]) != 3 or \
        manual_import["report"]["sample"][2]["status"] != "rejected" or \
        manual_import["report"]["sample"][2]["error_codes"] != ["date_invalid"]:
    raise SystemExit("manual import preview did not report accepted rows and row-level quarantine")
if "00123" in json.dumps(manual_import["report"]) or "2025-01-01" in json.dumps(manual_import["report"]):
    raise SystemExit("manual import report exposed source values instead of structural sample metadata")
_, manual_repeat_payload = request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/imports", operator, manual_body,
                                   {"X-Tenant-ID": tenant_a, "Content-Type": manual_type}, 200)
manual_repeat = json.loads(manual_repeat_payload)
if not manual_repeat["duplicate"] or manual_repeat["id"] != manual_id:
    raise SystemExit("same-file manual preview did not return the existing import idempotently")
raw_headers, raw_content = request("GET", "/v1/manual-imports/" + manual_id + "/content", operator,
                                   headers={"X-Tenant-ID": tenant_a})
if raw_content != manual_csv or raw_headers.get("X-Content-SHA256") != manual_hash:
    raise SystemExit("manual import raw download did not preserve bytes and checksum")
_, manual_foreign_metadata = request("GET", "/v1/manual-imports/" + manual_id, operator_b,
                                      headers={"X-Tenant-ID": tenant_b}, expected=404)
_, manual_foreign_raw = request("GET", "/v1/manual-imports/" + manual_id + "/content", operator_b,
                                headers={"X-Tenant-ID": tenant_b}, expected=404)
if manual_csv in manual_foreign_metadata or manual_csv in manual_foreign_raw:
    raise SystemExit("cross-tenant manual import lookup exposed source bytes")
manual_v2_input = dict(manual_import_input)
manual_v2_input["mapping_version"] = "manual-mapping-v2"
_, manual_v2 = json_request("POST", "/v1/manual-imports/" + manual_id + "/reprocess", operator, tenant_a,
                            manual_v2_input, expected=201)
if manual_v2["id"] == manual_id or manual_v2["mapping_version"] != "manual-mapping-v2" or \
        manual_v2["artifact"]["content_sha256"] != manual_hash:
    raise SystemExit("manual import reprocessing did not create a new mapping over the stored raw file")
_, manual_commit = json_request("POST", "/v1/manual-imports/" + manual_id + "/commit", operator, tenant_a, None)
if manual_commit["status"] != "committed" or manual_commit["published_count"] != 2:
    raise SystemExit("manual import commit did not publish the accepted rows")
_, manual_commit_repeat = json_request("POST", "/v1/manual-imports/" + manual_id + "/commit", operator, tenant_a, None)
if not manual_commit_repeat["duplicate"]:
    raise SystemExit("repeated manual import commit was not idempotent")

json_import_input = {
    "mapping_version": "manual-json-v1", "entity_type": "financial_event",
    "parser": {
        "encoding": "auto", "external_key_column": "id", "observed_at_column": "date",
        "observed_at_layouts": ["2006-01-02"],
        "columns": {
            "id": {"target": "official_id", "type": "identifier", "required": True},
            "amount": {"target": "amount", "type": "money"},
        },
    },
}
manual_json = b'[{"id":"00031","date":"2025-02-01","amount":"12.34"}]'
json_body, json_type = multipart(json_import_input, "manual.json", manual_json, "application/json")
_, json_payload = request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/imports", operator, json_body,
                          {"X-Tenant-ID": tenant_a, "Content-Type": json_type}, 201)
json_import = json.loads(json_payload)
if json_import["artifact"]["content_type"] != "application/json" or json_import["report"]["accepted_count"] != 1 or \
        json_import["report"]["sample"][0]["fields"][0]["target"] != "amount":
    raise SystemExit("manual import JSON path did not return a normalized structural preview")

def make_xlsx():
    workbook = io.BytesIO()
    files = {
        "xl/workbook.xml": '<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>',
        "xl/_rels/workbook.xml.rels": '<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>',
        "xl/worksheets/sheet1.xml": '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>id</t></is></c><c r="B1" t="inlineStr"><is><t>date</t></is></c><c r="C1" t="inlineStr"><is><t>amount</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>00041</t></is></c><c r="B2" t="inlineStr"><is><t>2025-02-02</t></is></c><c r="C2" t="inlineStr"><is><t>R$ 1.234,56</t></is></c></row></sheetData></worksheet>',
    }
    with zipfile.ZipFile(workbook, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for name, content in files.items():
            archive.writestr(name, content)
    return workbook.getvalue()

xlsx_import_input = dict(json_import_input)
xlsx_import_input["mapping_version"] = "manual-xlsx-v1"
xlsx_bytes = make_xlsx()
xlsx_body, xlsx_type = multipart(
    xlsx_import_input, "manual.xlsx", xlsx_bytes,
    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
)
_, xlsx_payload = request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/imports", operator, xlsx_body,
                          {"X-Tenant-ID": tenant_a, "Content-Type": xlsx_type}, 201)
xlsx_import = json.loads(xlsx_payload)
if xlsx_import["artifact"]["content_type"] != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" or \
        xlsx_import["report"]["accepted_count"] != 1 or \
        xlsx_import["artifact"]["content_sha256"] != hashlib.sha256(xlsx_bytes).hexdigest():
    raise SystemExit("manual import XLSX path did not parse or preserve the original artifact")

_, _ = json_request("POST", "/v1/sources/SMOKE-SOURCE/datasets", admin, tenant_a, {
    "dataset_id": "public-manual", "name": "Synthetic public import dataset",
    "adapter_version": "manual-v1", "schema_version": "v1", "auth_ref": "none",
    "coverage": {"status": "synthetic_fixture"}, "pagination_type": "manual", "cadence": "manual",
    "keys": ["external_key"], "source_timezone": "UTC", "visibility": "public",
    "license": "synthetic-only", "metadata": {"fixture": True},
}, expected=201)
public_body, public_type = multipart(
    manual_import_input, "public.csv", b"id,date,amount\n00051,2025-02-03,1.00\n"
)
request("POST", "/v1/sources/SMOKE-SOURCE/datasets/public-manual/imports", operator, public_body,
        {"X-Tenant-ID": tenant_a, "Content-Type": public_type}, 403)

too_large, too_large_type = multipart(metadata, "too-large.csv", b"x" * (int(os.environ.get("SOURCE_SMOKE_MAX_BYTES", "4096")) + 1))
request("POST", "/v1/sources/SMOKE-SOURCE/datasets/municipalities/artifacts", operator, too_large,
        {"X-Tenant-ID": tenant_a, "Content-Type": too_large_type}, 413)

print("Source catalog: registered and retrieved synthetic source/dataset")
print("Artifact import: HTTP 201; source, tenant, schema and mapping provenance recorded")
print("Checksum/content: SHA-256 matches; authorized download returned exact synthetic CSV")
print("Metadata/reprocess: observation metadata and coverage persisted; mapping v2 became observation version 2")
print("Municipality isolation: all CSV rows verified; mismatched metadata and mixed-city raw rejected HTTP 400")
print("Idempotency/limits: duplicate HTTP 200; oversized upload HTTP 413")
print("Tenant isolation: tenant A HTTP 200; tenant B HTTP 404 with no raw content")
print("Manual import: CSV quarantine/commit and JSON/XLSX previews passed with structural samples")
print("Manual import authorization: non-admin public preview denied HTTP 403")
PY

audit_counts=$(docker exec "${project}-postgres-1" psql --no-psqlrc --tuples-only --no-align --field-separator='|' \
	-U "${POSTGRES_USER:-recursos_admin}" -d "${POSTGRES_DB:-recursos}" -c "
SELECT
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='artifact.write' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='observation.reprocess' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-reader-a' AND action='artifact.read' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-reader-b' AND action='artifact.read' AND outcome='denied' AND reason_code='not_found') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='manual_import.preview' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='manual_import.reprocess' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='manual_import.commit' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r007-smoke-operator' AND action='manual_import.raw.read' AND outcome='allowed' AND reason_code='success') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r011-smoke-operator-b' AND action='manual_import.read' AND outcome='denied' AND reason_code='not_found') || '|' ||
 (SELECT count(*) FROM audit_event WHERE actor_sub='r011-smoke-operator-b' AND action='manual_import.raw.read' AND outcome='denied' AND reason_code='not_found');")
if [ "$audit_counts" != "3|1|2|2|4|1|2|1|1|1" ]; then
	echo "Unexpected R-007 audit results: $audit_counts" >&2
	exit 1
fi
echo "Audit events: artifact and manual import actions verified (3|1|2|2|4|1|2|1|1|1)"
