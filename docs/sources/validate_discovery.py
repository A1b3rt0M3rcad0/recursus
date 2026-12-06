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
    print(f"PASS: {len(seen)} manifests, {dataset_count} dataset candidates, {fixture_count} synthetic records")
    print("PASS: candidate field types match local fixtures; official schemas/endpoints remain unverified")
    print("PASS: every fixture is synthetic, has exactly 3 records, and contains no sensitive field keys")


if __name__ == "__main__":
    main()
