#!/usr/bin/env python3
"""Validate current discovery manifests and their explicitly synthetic fixtures."""

import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parent
EXPECTED = {
    "GEO-01", "FED-01", "FED-02", "FED-03", "FED-04",
    "SC-01", "SC-02", "SC-03", "SC-04", "SC-05",
    "MUN-01", "MUN-02", "MUN-03",
}
EXPECTED_TRANSFEREGOV_FORMATS = {
    "FED-03": {"api"},
    "FED-04": {"api", "csv"},
}
REQUIRED_MANIFEST = {
    "manifest_version",
    "source_id",
    "name",
    "discovery_status",
    "source_server_status",
    "evidence_as_of",
    "official_documentation",
    "catalog_reference",
    "network_evidence",
    "verified_endpoints",
    "authentication",
    "pagination",
    "quota",
    "license",
    "coverage",
    "datasets",
    "fallback",
}
REQUIRED_DATASET = {
    "dataset_id",
    "name",
    "availability_status",
    "proposed_method",
    "candidate_grain",
    "candidate_keys",
    "candidate_filters",
    "candidate_period",
    "candidate_relationships",
    "candidate_schema",
    "synthetic_fixture",
}
REQUIRED_FIXTURE = {
    "fixture_version",
    "source_id",
    "dataset_id",
    "sample_kind",
    "source_payload_present",
    "source_schema_verified",
    "pilot_scope",
    "records",
}
FORBIDDEN_KEYS = {
    "cpf",
    "cnpj",
    "email",
    "phone",
    "account_number",
    "bank_account",
    "bank_account_number",
    "agency_number",
    "api_key",
    "token",
    "secret",
    "sheet_id",
    "spreadsheet_id",
    "sheetid",
    "spreadsheetid",
    "gid",
    "sheet_gid",
    "spreadsheet_gid",
    "resource_id",
    "sheet_identifier",
    "spreadsheet_identifier",
    "range",
}
NORMALIZED_FORBIDDEN_KEYS = {re.sub(r"[^a-z0-9]", "", key.lower()) for key in FORBIDDEN_KEYS}
# Google Sheets IDs are opaque mixed-case URL-safe tokens with a minimum length of 40.
PRIVATE_SHEET_ID_RE = re.compile(
    r"(?<![A-Za-z0-9_-])(?=[A-Za-z0-9_-]{40,}(?![A-Za-z0-9_-]))"
    r"(?=[A-Za-z0-9_-]*[A-Z])(?=[A-Za-z0-9_-]*\d)[A-Za-z0-9_-]{40,}(?![A-Za-z0-9_-])"
)
JSON_TYPES = {
    "string": str,
    "integer": int,
    "number": (int, float),
    "boolean": bool,
    "object": dict,
    "array": list,
}


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def require_fields(value, required, path):
    if not isinstance(value, dict):
        raise ValueError(f"{path}: expected an object")
    missing = required - value.keys()
    if missing:
        raise ValueError(f"{path}: missing fields {sorted(missing)}")


def check_no_sensitive_keys(value, path):
    if isinstance(value, dict):
        for key, child in value.items():
            if re.sub(r"[^a-z0-9]", "", key.lower()) in NORMALIZED_FORBIDDEN_KEYS:
                raise ValueError(f"sensitive field {key!r} in {path}")
            check_no_sensitive_keys(child, path)
    elif isinstance(value, list):
        for child in value:
            check_no_sensitive_keys(child, path)


def check_candidate_schema(dataset, manifest_path):
    schema = dataset["candidate_schema"]
    if not isinstance(schema, list) or not schema:
        raise ValueError(f"{manifest_path}: candidate_schema must be a non-empty list")

    fields = {}
    for field in schema:
        require_fields(field, {"name", "type", "required_in_fixture", "status"}, manifest_path)
        name = field["name"]
        if not isinstance(name, str) or not name or name in fields:
            raise ValueError(f"{manifest_path}: candidate field names must be unique strings")
        if field["type"] not in JSON_TYPES:
            raise ValueError(f"{manifest_path}: unsupported candidate type for {name}")
        if not isinstance(field["required_in_fixture"], bool) or field["status"] != "UNVERIFIED_CANDIDATE":
            raise ValueError(f"{manifest_path}: fixture fields must be explicitly required/optional and unverified")
        fields[name] = JSON_TYPES[field["type"]]
    return fields


def check_fixture(dataset, manifest, manifest_path):
    fixture_path = (manifest_path.parent / dataset["synthetic_fixture"]).resolve()
    if not fixture_path.is_relative_to(ROOT.resolve()):
        raise ValueError(f"fixture path escapes docs/sources: {fixture_path}")

    fixture = read_json(fixture_path)
    require_fields(fixture, REQUIRED_FIXTURE, fixture_path)
    if fixture["source_id"] != manifest["source_id"] or fixture["dataset_id"] != dataset["dataset_id"]:
        raise ValueError(f"{fixture_path}: manifest/fixture identity mismatch")
    if fixture["sample_kind"] != "synthetic" or fixture["source_payload_present"] is not False:
        raise ValueError(f"{fixture_path}: fixture must be explicitly synthetic")
    if fixture["source_schema_verified"] is not False:
        raise ValueError(f"{fixture_path}: source schema must remain unverified")
    if len(fixture["records"]) != 3:
        raise ValueError(f"{fixture_path}: expected exactly 3 synthetic records")

    candidate_types = check_candidate_schema(dataset, manifest_path)
    record_ids = []
    for record in fixture["records"]:
        require_fields(record, {"synthetic_id", "fields"}, fixture_path)
        record_id = record["synthetic_id"]
        fields = record["fields"]
        if not isinstance(record_id, str) or not record_id:
            raise ValueError(f"{fixture_path}: every record needs a synthetic_id")
        required_names = {
            field["name"] for field in dataset["candidate_schema"] if field["required_in_fixture"]
        }
        if not isinstance(fields, dict) or not required_names <= fields.keys() or not fields.keys() <= candidate_types.keys():
            raise ValueError(f"{fixture_path}: record fields do not match candidate schema")
        for name, value in fields.items():
            expected_type = candidate_types[name]
            if expected_type is int and isinstance(value, bool):
                raise ValueError(f"{fixture_path}: {name} must be an integer, not a boolean")
            if expected_type == (int, float) and isinstance(value, bool):
                raise ValueError(f"{fixture_path}: {name} must be numeric, not a boolean")
            if not isinstance(value, expected_type):
                raise ValueError(f"{fixture_path}: {name} does not match its candidate type")
        record_ids.append(record_id)

    if len(set(record_ids)) != 3:
        raise ValueError(f"{fixture_path}: synthetic IDs must be unique")
    check_no_sensitive_keys(fixture, fixture_path)
    return len(fixture["records"])


def check_network_evidence(manifest, manifest_path, probes):
    evidence = manifest["network_evidence"]
    status = evidence.get("status", "PROXY_BLOCKED_BEFORE_ORIGIN")
    if status == "PROXY_BLOCKED_BEFORE_ORIGIN":
        if evidence["http_status"] != 0 or evidence["curl_exit_code"] != 56:
            raise ValueError(f"{manifest_path}: expected sanitized CONNECT tunnel denial evidence")
        if len(evidence["probe_ids"]) != len(evidence["urls_tested"]):
            raise ValueError(f"{manifest_path}: each tested URL must have a probe ID")
        for probe_id, url in zip(evidence["probe_ids"], evidence["urls_tested"]):
            probe = probes.get(probe_id)
            if not probe or probe["source_id"] != manifest["source_id"] or probe["url"] != url:
                raise ValueError(f"{manifest_path}: probe reference does not match the source and URL")
            if probe["curl_exit_code"] != 56 or probe["http_status"] != 0 or probe["tls_established"] is not False:
                raise ValueError(f"{manifest_path}: probe must record the proxy denial before origin TLS")
    elif status == "NOT_RUN_NO_AUTHORIZED_RESOURCE":
        if evidence["probe_ids"] or evidence["urls_tested"]:
            raise ValueError(f"{manifest_path}: an unattempted private resource cannot list probes or URLs tested")
        if any(evidence[key] is not None for key in ("curl_exit_code", "http_status", "proxy_error", "tls_established")):
            raise ValueError(f"{manifest_path}: an unattempted private resource cannot claim network results")
        access = manifest.get("spreadsheet_access", {})
        if access.get("access_attempted") is not False or access.get("resource_id_present_in_repository") is not False:
            raise ValueError(f"{manifest_path}: private spreadsheet access must remain unattempted without its resource ID")
    else:
        raise ValueError(f"{manifest_path}: unknown network evidence status {status}")


def check_network_probe_catalog():
    evidence_path = ROOT / "network-probes.json"
    catalog = read_json(evidence_path)
    require_fields(catalog, {"probe_count", "probes"}, evidence_path)
    if catalog["probe_count"] != len(catalog["probes"]):
        raise ValueError(f"{evidence_path}: probe_count does not match probes")
    probes = {}
    for probe in catalog["probes"]:
        probe_id = probe["probe_id"]
        if probe_id in probes:
            raise ValueError(f"{evidence_path}: duplicate probe_id {probe_id}")
        probes[probe_id] = probe
    return probes


def check_transferegov_format_manifest(manifest, manifest_path, source_manifest, probes):
    require_fields(manifest, {
        "format_manifest_version", "source_id", "format_id", "format_status",
        "source_manifest", "catalog_reference", "documentation_urls",
        "documentation_accessed_in_this_run", "probe_ids", "dataset_ids",
        "automatic_ingestion_enabled",
    }, manifest_path)
    source_id = manifest["source_id"]
    format_id = manifest["format_id"]
    if source_id not in EXPECTED_TRANSFEREGOV_FORMATS or format_id not in EXPECTED_TRANSFEREGOV_FORMATS[source_id]:
        raise ValueError(f"{manifest_path}: unexpected Transferegov source/format pair")
    if manifest_path.parent.name != "formats" or manifest_path.stem != format_id:
        raise ValueError(f"{manifest_path}: each format needs its own named manifest")
    if (manifest_path.parent / manifest["source_manifest"]).resolve() != (manifest_path.parent.parent / "manifest.json").resolve():
        raise ValueError(f"{manifest_path}: source manifest reference must resolve to the source manifest")
    if source_manifest["source_id"] != source_id:
        raise ValueError(f"{manifest_path}: source manifest identity mismatch")
    if manifest["format_status"] != "UNVERIFIED_CANDIDATE":
        raise ValueError(f"{manifest_path}: source format must remain an unverified candidate")
    if manifest["documentation_accessed_in_this_run"] is not False or manifest["automatic_ingestion_enabled"] is not False:
        raise ValueError(f"{manifest_path}: unverified source formats cannot claim access or enable ingestion")

    reference = manifest["catalog_reference"]
    if reference.get("entry_id") != source_id or reference.get("proposed_method") != format_id:
        raise ValueError(f"{manifest_path}: format catalog reference does not match its source/format")
    catalog_method = source_manifest["catalog_reference"]["proposed_method"].split("/")
    if format_id not in catalog_method:
        raise ValueError(f"{manifest_path}: format is not proposed by the source catalog")

    documentation_urls = manifest["documentation_urls"]
    source_urls = {item["url"] for item in source_manifest["official_documentation"]}
    if not documentation_urls or any(url not in source_urls for url in documentation_urls):
        raise ValueError(f"{manifest_path}: format documentation must be listed in the source manifest")
    dataset_methods = {
        dataset["dataset_id"]: set(dataset["proposed_method"].split("/"))
        for dataset in source_manifest["datasets"]
    }
    dataset_ids = manifest["dataset_ids"]
    if not dataset_ids or len(set(dataset_ids)) != len(dataset_ids):
        raise ValueError(f"{manifest_path}: format datasets must be a non-empty unique list")
    if any(dataset_id not in dataset_methods or format_id not in dataset_methods[dataset_id] for dataset_id in dataset_ids):
        raise ValueError(f"{manifest_path}: format datasets must support the declared source method")

    if format_id == "api":
        require_fields(manifest, {"request", "response"}, manifest_path)
        require_fields(manifest["request"], {"endpoint", "filters", "pagination", "authentication", "verified"}, manifest_path)
        require_fields(manifest["response"], {"payload_format", "schema_status", "candidate_schema_source"}, manifest_path)
        if manifest["request"]["endpoint"] is not None or manifest["request"]["verified"] is not False:
            raise ValueError(f"{manifest_path}: an unobserved API cannot claim a verified endpoint")
        if manifest["request"]["pagination"] != "UNKNOWN" or manifest["request"]["authentication"] != "UNKNOWN":
            raise ValueError(f"{manifest_path}: unobserved API requirements must remain unknown")
        if manifest["response"]["payload_format"] != "UNKNOWN" or manifest["response"]["schema_status"] != "UNVERIFIED":
            raise ValueError(f"{manifest_path}: unobserved API payload and schema must remain unknown")
        schema_reference = manifest["response"]["candidate_schema_source"]
    else:
        require_fields(manifest, {"download", "candidate_schema_source", "candidate_schema_status"}, manifest_path)
        require_fields(manifest["download"], {"url", "artifact_name", "header", "encoding", "delimiter", "verified"}, manifest_path)
        download = manifest["download"]
        if download["url"] is not None or download["verified"] is not False:
            raise ValueError(f"{manifest_path}: an unobserved CSV download cannot claim a verified file")
        if any(download[key] != "UNKNOWN" for key in ("header", "encoding", "delimiter")):
            raise ValueError(f"{manifest_path}: unobserved CSV header/encoding/delimiter must remain unknown")
        if manifest["candidate_schema_status"] != "UNVERIFIED":
            raise ValueError(f"{manifest_path}: unobserved CSV schema must remain unverified")
        schema_reference = manifest["candidate_schema_source"]
    if (manifest_path.parent / schema_reference).resolve() != (manifest_path.parent.parent / "manifest.json").resolve():
        raise ValueError(f"{manifest_path}: candidate schema must reference the source candidate manifest")

    probe_ids = manifest["probe_ids"]
    if not probe_ids:
        raise ValueError(f"{manifest_path}: source format probes are required")
    for probe_id in probe_ids:
        probe = probes.get(probe_id)
        if not probe or probe["source_id"] != source_id or probe["url"] not in documentation_urls:
            raise ValueError(f"{manifest_path}: probe must match the source and documentation URL")
        if probe["curl_exit_code"] != 56 or probe["http_status"] != 0 or probe["tls_established"] is not False:
            raise ValueError(f"{manifest_path}: probe must record a proxy denial before origin TLS")
    check_no_sensitive_keys(manifest, manifest_path)


def check_transferegov_format_manifests(probes):
    count = 0
    for source_id, expected_formats in EXPECTED_TRANSFEREGOV_FORMATS.items():
        source_path = ROOT / source_id / "manifest.json"
        source_manifest = read_json(source_path)
        format_dir = ROOT / source_id / "formats"
        paths = sorted(format_dir.glob("*.json"))
        found = {path.stem for path in paths}
        if found != expected_formats:
            raise ValueError(f"{format_dir}: expected independent format manifests {sorted(expected_formats)}, found {sorted(found)}")
        for path in paths:
            check_transferegov_format_manifest(read_json(path), path, source_manifest, probes)
            count += 1
    return count


def check_private_sheet_manifest(manifest, manifest_path):
    if manifest["source_id"] != "MUN-03":
        return
    check_no_sensitive_keys(manifest, manifest_path)

    def check_no_private_sheet_urls(value):
        if isinstance(value, dict):
            for child in value.values():
                check_no_private_sheet_urls(child)
        elif isinstance(value, list):
            for child in value:
                check_no_private_sheet_urls(child)
        elif isinstance(value, str):
            references = re.findall(
                r"(?:https?://)?docs\.google\.com/spreadsheets/[^\s\"'<>]+",
                value,
                re.IGNORECASE,
            )
            for reference in references:
                normalized_reference = reference.rstrip(".,);]").lower().lstrip("/")
                if normalized_reference not in {
                    "https://docs.google.com/spreadsheets/",
                    "http://docs.google.com/spreadsheets/",
                    "docs.google.com/spreadsheets/",
                }:
                    raise ValueError(f"{manifest_path}: private spreadsheet URLs or identifiers must not be embedded")
            if PRIVATE_SHEET_ID_RE.search(value):
                raise ValueError(f"{manifest_path}: opaque private resource identifiers must not be embedded")

    check_no_private_sheet_urls(manifest)
    access = manifest.get("spreadsheet_access", {})
    require_fields(access, {
        "access_mode_from_plan",
        "resource_id_present_in_repository",
        "range_present_in_repository",
        "credential_binding_observed_in_cloud_environment",
        "access_attempted",
    }, manifest_path)
    if access["access_mode_from_plan"] != "READ_ONLY":
        raise ValueError(f"{manifest_path}: private sheet must use read-only access")
    if (
        access["resource_id_present_in_repository"]
        or access["range_present_in_repository"]
        or access["credential_binding_observed_in_cloud_environment"]
        or access["access_attempted"]
    ):
        raise ValueError(f"{manifest_path}: private sheet ID/range/credential or access attempt is not allowed in this discovery fixture")
    mapping = manifest.get("reported_sheet_mapping", {})
    require_fields(mapping, {"access_status", "sheets"}, manifest_path)
    if mapping["access_status"] != "PROJECT_SPEC_REPORTED_NOT_REOBSERVED" or len(mapping["sheets"]) != 6:
        raise ValueError(f"{manifest_path}: expected six sheet mappings reported by the spec, not re-observed")
    tab_names = [sheet["tab_name"] for sheet in mapping["sheets"]]
    if len(set(tab_names)) != 6:
        raise ValueError(f"{manifest_path}: sheet tab names must be unique")


def main():
    manifests = sorted(ROOT.glob("*/manifest.json"))
    probes = check_network_probe_catalog()
    seen = set()
    fixture_count = 0
    dataset_count = 0

    for path in manifests:
        manifest = read_json(path)
        require_fields(manifest, REQUIRED_MANIFEST, path)
        source_id = manifest["source_id"]
        if source_id in seen:
            raise ValueError(f"duplicate source_id {source_id}")
        if path.parent.name != source_id:
            raise ValueError(f"{path}: source directory must match source_id")
        seen.add(source_id)
        if manifest["discovery_status"] != "UNAVAILABLE_IN_ENVIRONMENT":
            raise ValueError(f"{path}: unexpected discovery state")
        if manifest["source_server_status"] != "NOT_OBSERVED":
            raise ValueError(f"{path}: proxy denial must not be attributed to source")
        if manifest["verified_endpoints"]:
            raise ValueError(f"{path}: no source endpoint was verified")
        check_network_evidence(manifest, path, probes)
        check_private_sheet_manifest(manifest, path)
        if not manifest["official_documentation"]:
            raise ValueError(f"{path}: official documentation references are required")
        if not manifest["datasets"]:
            raise ValueError(f"{path}: no dataset candidates")
        if manifest["fallback"]["mode"] != "MANUAL_ONLY_PENDING_VERIFICATION":
            raise ValueError(f"{path}: unsafe or undocumented fallback")

        for dataset in manifest["datasets"]:
            require_fields(dataset, REQUIRED_DATASET, path)
            if dataset["availability_status"] != "DOCUMENTED_CANDIDATE_NOT_DOWNLOADED":
                raise ValueError(f"{path}: dataset must distinguish documentation from download")
            fixture_count += check_fixture(dataset, manifest, path)
            dataset_count += 1

    if seen != EXPECTED:
        raise ValueError(f"expected sources {sorted(EXPECTED)}, found {sorted(seen)}")
    format_manifest_count = check_transferegov_format_manifests(probes)
    print(f"PASS: {len(seen)} manifests, {dataset_count} dataset candidates, {fixture_count} synthetic records")
    print("PASS: candidate field types match local fixtures; official schemas/endpoints remain unverified")
    print("PASS: every fixture is synthetic, has exactly 3 records, and contains no sensitive field keys")
    print(f"PASS: {format_manifest_count} Transferegov API/CSV manifests remain independent, unverified candidates")


if __name__ == "__main__":
    main()
