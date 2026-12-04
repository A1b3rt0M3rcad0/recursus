"""Negative and boundary tests for the local discovery envelope validator."""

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


if __name__ == "__main__":
    unittest.main()
