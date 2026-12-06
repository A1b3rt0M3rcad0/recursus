"""Negative and boundary tests for the local discovery envelope validator."""

import csv
import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import validate_discovery


class DiscoveryValidatorTests(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.root = Path(self.temp_dir.name)
        self.source_dir = self.root / "GEO-01"
        self.fixture_path = self.source_dir / "fixtures" / "municipios.json"
        self.source_dir.mkdir()
        self.fixture_path.parent.mkdir()
        self.manifest_path = self.source_dir / "manifest.json"
        self.dataset = {
            "dataset_id": "municipios",
            "synthetic_fixture": "fixtures/municipios.json",
            "candidate_schema": [
                {"name": "municipality_code", "type": "string", "required_in_fixture": True, "status": "UNVERIFIED_CANDIDATE"},
                {"name": "optional_cnpj", "type": "string", "required_in_fixture": False, "status": "UNVERIFIED_CANDIDATE"},
            ],
        }
        self.manifest = {"source_id": "GEO-01"}
        self.fixture = {
            "fixture_version": 1,
            "source_id": "GEO-01",
            "dataset_id": "municipios",
            "sample_kind": "synthetic",
            "source_payload_present": False,
            "source_schema_verified": False,
            "pilot_scope": {"municipality_ibge_code": "4207304"},
            "records": [
                {"synthetic_id": "SYN-001", "fields": {"municipality_code": "SYN-CODE-001"}},
                {"synthetic_id": "SYN-002", "fields": {"municipality_code": "SYN-CODE-002"}},
                {"synthetic_id": "SYN-003", "fields": {"municipality_code": "SYN-CODE-003"}},
            ],
        }

    def tearDown(self):
        self.temp_dir.cleanup()

    def check_fixture(self):
        self.fixture_path.write_text(json.dumps(self.fixture), encoding="utf-8")
        with patch.object(validate_discovery, "ROOT", self.root):
            return validate_discovery.check_fixture(self.dataset, self.manifest, self.manifest_path)

    def test_accepts_exactly_three_matching_synthetic_records(self):
        self.assertEqual(self.check_fixture(), 3)

    def test_accepts_optional_candidate_field_when_present(self):
        self.fixture["records"][0]["fields"]["optional_cnpj"] = "12345678000195"
        self.assertEqual(self.check_fixture(), 3)

    def test_rejects_fixture_fields_outside_candidate_schema(self):
        self.fixture["records"][0]["fields"]["unknown"] = "value"
        with self.assertRaisesRegex(ValueError, "do not match candidate schema"):
            self.check_fixture()

    def test_rejects_fixture_without_three_records(self):
        self.fixture["records"].pop()
        with self.assertRaisesRegex(ValueError, "exactly 3"):
            self.check_fixture()

    def test_rejects_candidate_schema_type_mismatch(self):
        self.fixture["records"][0]["fields"]["municipality_code"] = 4207304
        with self.assertRaisesRegex(ValueError, "candidate type"):
            self.check_fixture()

    def test_rejects_source_payload_claimed_as_synthetic(self):
        self.fixture["source_payload_present"] = True
        with self.assertRaisesRegex(ValueError, "explicitly synthetic"):
            self.check_fixture()

    def test_rejects_sensitive_field_names(self):
        self.fixture["pilot_scope"]["cnpj"] = "SYNTHETIC"
        with self.assertRaisesRegex(ValueError, "sensitive field"):
            self.check_fixture()

    def test_rejects_private_spreadsheet_resource_identifiers(self):
        self.fixture["pilot_scope"]["spreadsheet_id"] = "SYNTHETIC"
        with self.assertRaisesRegex(ValueError, "sensitive field"):
            self.check_fixture()


class DiscoveryFixtureRoundTripTests(unittest.TestCase):
    sources_root = Path(__file__).resolve().parent

    @staticmethod
    def parse_csv_value(value, field_type):
        if field_type == "integer":
            return int(value)
        if field_type == "number":
            return float(value)
        if field_type == "boolean":
            if value not in {"True", "False"}:
                raise ValueError(f"invalid boolean CSV value: {value}")
            return value == "True"
        return value

    def test_transferegov_api_and_csv_manifests_are_independent_unverified_candidates(self):
        probes = validate_discovery.check_network_probe_catalog()
        self.assertEqual(validate_discovery.check_transferegov_format_manifests(probes), 3)
        fed03_api = self.sources_root / "FED-03/formats/api.json"
        fed04_api = self.sources_root / "FED-04/formats/api.json"
        fed04_csv = self.sources_root / "FED-04/formats/csv.json"
        self.assertNotEqual(fed04_api, fed04_csv)
        self.assertFalse(json.loads(fed03_api.read_text(encoding="utf-8"))["automatic_ingestion_enabled"])
        self.assertFalse(json.loads(fed04_api.read_text(encoding="utf-8"))["automatic_ingestion_enabled"])
        self.assertFalse(json.loads(fed04_csv.read_text(encoding="utf-8"))["automatic_ingestion_enabled"])

    def test_transferegov_format_validator_rejects_enabled_ingestion(self):
        path = self.sources_root / "FED-04/formats/csv.json"
        manifest = json.loads(path.read_text(encoding="utf-8"))
        manifest["automatic_ingestion_enabled"] = True
        source_manifest = json.loads((self.sources_root / "FED-04/manifest.json").read_text(encoding="utf-8"))
        probes = validate_discovery.check_network_probe_catalog()
        with self.assertRaisesRegex(ValueError, "cannot claim access or enable ingestion"):
            validate_discovery.check_transferegov_format_manifest(manifest, path, source_manifest, probes)

    def test_each_candidate_fixture_round_trips_three_records_through_csv(self):
        manifests = sorted([
            *self.sources_root.glob("SC-*/manifest.json"),
            *self.sources_root.glob("MUN-*/manifest.json"),
        ])
        self.assertEqual(len(manifests), 8)
        for manifest_path in manifests:
            manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
            for dataset in manifest["datasets"]:
                fixture_path = manifest_path.parent / dataset["synthetic_fixture"]
                fixture = json.loads(fixture_path.read_text(encoding="utf-8"))
                field_types = {field["name"]: field["type"] for field in dataset["candidate_schema"]}
                self.assertEqual(len(fixture["records"]), 3, fixture_path)

                exported = io.StringIO(newline="")
                writer = csv.DictWriter(exported, fieldnames=list(field_types))
                writer.writeheader()
                for record in fixture["records"]:
                    writer.writerow(record["fields"])

                exported.seek(0)
                imported = [
                    {
                        name: self.parse_csv_value(value, field_types[name])
                        for name, value in row.items()
                    }
                    for row in csv.DictReader(exported)
                ]
                expected = [record["fields"] for record in fixture["records"]]
                self.assertEqual(imported, expected, fixture_path)

    def test_reported_sc_periods_remain_distinct_from_unverified_fixtures(self):
        sc01 = json.loads((self.sources_root / "SC-01/manifest.json").read_text(encoding="utf-8"))
        sc01_dataset = next(dataset for dataset in sc01["datasets"] if dataset["dataset_id"] == "transferencias_instrumentos")
        sc01_fixture = json.loads((self.sources_root / "SC-01" / sc01_dataset["synthetic_fixture"]).read_text(encoding="utf-8"))
        sc01_years = {record["fields"]["exercise"] for record in sc01_fixture["records"]}
        self.assertEqual(sc01_years, {2024, 2025, 2026})
        self.assertEqual(sc01["coverage"]["reported_period_in_plan"], "2012–2023")
        self.assertEqual(sc01["coverage"]["current_coverage_after_2023"], "NOT_VERIFIED")
        self.assertFalse(sc01["coverage"]["coverage_verified"])

        sc05 = json.loads((self.sources_root / "SC-05/manifest.json").read_text(encoding="utf-8"))
        self.assertEqual(sc05["coverage"]["reported_history_since"], 2015)
        self.assertEqual(sc05["coverage"]["reported_payment_traceability_from"], 2026)
        self.assertFalse(sc05["coverage"]["coverage_verified"])
        self.assertFalse(sc05["aggregation_constraints"]["automatic_sum_with_primary_sources"])
        self.assertEqual(sc05["aggregation_constraints"]["deduplication_status"], "NOT_MEASURED")

    def test_municipal_sheet_mapping_is_six_tabs_and_spec_reported_only(self):
        manifest_path = self.sources_root / "MUN-03/manifest.json"
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        mapping = manifest["reported_sheet_mapping"]
        self.assertEqual(mapping["access_status"], "PROJECT_SPEC_REPORTED_NOT_REOBSERVED")
        self.assertEqual(len(mapping["sheets"]), 6)
        self.assertEqual(
            [sheet["header_row_reported"] for sheet in mapping["sheets"]],
            [1, 1, 1, 2, 2, 1],
        )
        excluded = {
            sheet["tab_name"]: {column["position"] for column in sheet["excluded_columns"]}
            for sheet in mapping["sheets"]
        }
        self.assertIn("M", excluded["CONVÊNIO ESTADO"])
        self.assertIn("G", excluded["UNIÃO"])
        self.assertIn("N", excluded["EMENDAS VEREADORES 2025-2026"])
        self.assertIn("N", excluded["EMENDAS VEREADORES 2024-2025"])
        self.assertIn("K", excluded["EMENDAS ESTADUAIS"])
        self.assertIn("M", excluded["CONVÊNIO ESTADO-PORTARIA NÃO PUBLICADA AINDA"])
        self.assertTrue(all(sheet["mapping_confidence"] == "PROJECT_SPEC_REPORTED_NOT_REOBSERVED" for sheet in mapping["sheets"]))

    def test_private_sheet_resource_is_not_embedded_or_accessed(self):
        manifest_path = self.sources_root / "MUN-03/manifest.json"
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        access = manifest["spreadsheet_access"]
        self.assertFalse(access["resource_id_present_in_repository"])
        self.assertFalse(access["range_present_in_repository"])
        self.assertFalse(access["credential_binding_observed_in_cloud_environment"])
        self.assertFalse(access["access_attempted"])
        evidence = manifest["network_evidence"]
        self.assertEqual(evidence["status"], "NOT_RUN_NO_AUTHORIZED_RESOURCE")
        self.assertEqual(evidence["probe_ids"], [])
        self.assertEqual(evidence["urls_tested"], [])
        self.assertIsNone(evidence["curl_exit_code"])
        self.assertEqual(manifest["verified_endpoints"], [])

    def test_validator_rejects_private_sheet_url_in_any_manifest_field(self):
        manifest_path = self.sources_root / "MUN-03/manifest.json"
        private_urls = (
            "https://docs.google.com/spreadsheets/d/SYNTHETIC_PRIVATE_SHEET_ID/edit#gid=123",
            "docs.google.com/spreadsheets/d/SYNTHETIC_PRIVATE_SHEET_ID/edit#gid=123",
        )
        for private_url in private_urls:
            with self.subTest(private_url=private_url):
                manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
                manifest["unrelated_note"] = private_url
                with self.assertRaisesRegex(ValueError, "private spreadsheet URLs or identifiers"):
                    validate_discovery.check_private_sheet_manifest(manifest, manifest_path)

    def test_validator_rejects_private_sheet_identifiers_in_any_manifest_field(self):
        manifest_path = self.sources_root / "MUN-03/manifest.json"
        sensitive_keys = ("spreadsheet_id", "spreadsheetId", "sheet_id", "gid", "range")
        for key in sensitive_keys:
            with self.subTest(key=key):
                manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
                manifest["unrelated_metadata"] = {key: "SYNTHETIC_PRIVATE_RESOURCE_ID"}
                with self.assertRaisesRegex(ValueError, "sensitive field"):
                    validate_discovery.check_private_sheet_manifest(manifest, manifest_path)

    def test_validator_rejects_opaque_private_sheet_id_in_plain_text(self):
        manifest_path = self.sources_root / "MUN-03/manifest.json"
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        manifest["unrelated_note"] = "SYNTHETIC_PRIVATE_RESOURCE_ID_12345678901234567890"
        with self.assertRaisesRegex(ValueError, "opaque private resource identifiers"):
            validate_discovery.check_private_sheet_manifest(manifest, manifest_path)

    def test_validator_rejects_manifest_claiming_a_private_resource_id_exists(self):
        manifest_path = self.sources_root / "MUN-03/manifest.json"
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        manifest["spreadsheet_access"]["resource_id_present_in_repository"] = True
        with self.assertRaisesRegex(ValueError, "private sheet ID/range/credential"):
            validate_discovery.check_private_sheet_manifest(manifest, manifest_path)

    def test_private_and_unpublished_sheet_columns_are_not_promoted_as_data(self):
        manifest_path = self.sources_root / "MUN-03/manifest.json"
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        datasets = {dataset["dataset_id"]: dataset for dataset in manifest["datasets"]}
        estadual = datasets["sheet_emendas_estaduais"]
        field_names = {field["name"] for field in estadual["candidate_schema"]}
        self.assertIn("payment_column_date_candidate", field_names)
        self.assertNotIn("paid_amount", field_names)
        self.assertNotIn("account", field_names)

        pending = datasets["sheet_convenio_portaria_pendente"]
        pending_names = {field["name"] for field in pending["candidate_schema"]}
        self.assertIn("instrument_published", pending_names)
        self.assertNotIn("instrument_code", pending_names)
        fixture = json.loads((manifest_path.parent / pending["synthetic_fixture"]).read_text(encoding="utf-8"))
        self.assertTrue(all(record["fields"]["instrument_published"] is False for record in fixture["records"]))

    def test_municipal_coverage_claims_remain_unverified(self):
        mun02 = json.loads((self.sources_root / "MUN-02/manifest.json").read_text(encoding="utf-8"))
        self.assertEqual(mun02["coverage"]["reported_structured_2026_download"], "NOT_FOUND_IN_PROJECT_RESEARCH")
        self.assertFalse(mun02["coverage"]["coverage_verified"])
        mun03 = json.loads((self.sources_root / "MUN-03/manifest.json").read_text(encoding="utf-8"))
        self.assertEqual(mun03["fallback"]["mode"], "MANUAL_ONLY_PENDING_VERIFICATION")
        self.assertFalse(mun03["fallback"]["automatic_ingestion_enabled"])


if __name__ == "__main__":
    unittest.main()
