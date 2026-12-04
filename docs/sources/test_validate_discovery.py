"""Negative and boundary tests for the local discovery envelope validator."""

import json
import csv
import io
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
                {"name": "municipality_code", "type": "string", "required_in_fixture": True, "status": "UNVERIFIED_CANDIDATE"}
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


class StateDiscoveryFixtureTests(unittest.TestCase):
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

    def test_each_candidate_fixture_round_trips_three_records_through_csv(self):
        manifests = sorted(self.sources_root.glob("SC-*/manifest.json"))
        self.assertEqual(len(manifests), 5)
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


if __name__ == "__main__":
    unittest.main()
