#!/usr/bin/env python3
"""Validate current discovery manifests and their explicitly synthetic fixtures."""

import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent
EXPECTED = {
    "GEO-01", "FED-01", "FED-02", "FED-03", "FED-04",
    "SC-01", "SC-02", "SC-03", "SC-04", "SC-05",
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
    "api_key",
    "token",
}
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
            if key.lower() in FORBIDDEN_KEYS:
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
        if field["required_in_fixture"] is not True or field["status"] != "UNVERIFIED_CANDIDATE":
            raise ValueError(f"{manifest_path}: fixture fields must be required in the fixture and unverified")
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
        if not isinstance(fields, dict) or fields.keys() != candidate_types.keys():
            raise ValueError(f"{fixture_path}: record fields do not match candidate schema")
        for name, expected_type in candidate_types.items():
            value = fields[name]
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


def main():
    manifests = sorted(ROOT.glob("*/manifest.json"))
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
        evidence = manifest["network_evidence"]
        if evidence["http_status"] != 0 or evidence["curl_exit_code"] != 56:
            raise ValueError(f"{path}: expected sanitized CONNECT tunnel denial evidence")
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
