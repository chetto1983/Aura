import copy
import hashlib
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

from gate import requirements_hash, score, verdict
from make_fixtures import generate


class GateTests(unittest.TestCase):
    def setUp(self):
        self.requirements = {"subject": "A red square", "position": "Left of the blue circle"}
        self.asset_hash = hashlib.sha256(b"synthetic image").hexdigest()
        self.receipt = {
            "authorized": True, "image_capable": True, "image_sent": True,
            "completed": True, "fallback": False, "asset_sha256": self.asset_hash,
            "requirements_sha256": requirements_hash(self.requirements),
            "run_id": "simulated-run", "model": "fake", "provider": "fake",
            "payload_sha256": hashlib.sha256(b"resized synthetic image").hexdigest(),
        }
        self.response = {"observations": [
            {"id": "subject", "state": "SUPPORTED", "evidence": "Red square visible."},
            {"id": "position", "state": "SUPPORTED", "evidence": "Square is on the left."},
        ]}

    def run_gate(self):
        return verdict(self.requirements, self.asset_hash, self.receipt, self.response)

    def test_supported(self):
        self.assertEqual(self.run_gate()["status"], "PASS")

    def test_contradiction_beats_supported_and_uncertain(self):
        for state in ("SUPPORTED", "UNCERTAIN"):
            self.response["observations"][0]["state"] = state
            self.response["observations"][1]["state"] = "CONTRADICTED"
            self.assertEqual(self.run_gate()["status"], "FAIL")

    def test_uncertain(self):
        self.response["observations"][0]["state"] = "UNCERTAIN"
        self.assertEqual(self.run_gate()["status"], "UNVERIFIED")

    def test_transport_guards_override_model(self):
        original = copy.deepcopy(self.receipt)
        for key in ("authorized", "image_capable", "image_sent", "completed"):
            for value in (False, None, "true", 1):
                self.receipt = {**original, key: value}
                self.assertEqual(self.run_gate()["status"], "UNVERIFIED", (key, value))
        for value in (True, None, "false", 0):
            self.receipt = {**original, "fallback": value}
            self.assertEqual(self.run_gate()["status"], "UNVERIFIED")

    def test_changed_asset_or_requirement_invalidates_evidence(self):
        for key in ("asset_sha256", "requirements_sha256"):
            original = self.receipt[key]
            self.receipt[key] = "0" * 64
            self.assertEqual(self.run_gate()["reason"], "stale_evidence")
            self.receipt[key] = original

    def test_receipt_metadata_required(self):
        original = copy.deepcopy(self.receipt)
        for key in ("run_id", "model", "provider", "payload_sha256"):
            for value in (None, "", 1):
                self.receipt = {**original, key: value}
                self.assertEqual(self.run_gate()["status"], "UNVERIFIED")
        self.receipt = {**original, "payload_sha256": "not-a-digest"}
        self.assertEqual(self.run_gate()["reason"], "invalid_payload_hash")

    def test_invalid_requests(self):
        for requirements in (None, {}, [], {"": "subject"}, {"r": ""}, {1: "subject"}):
            self.assertEqual(verdict(requirements, self.asset_hash, self.receipt, self.response)
                             ["reason"], "invalid_requirements")
        for digest in (None, "", "g" * 64):
            self.assertEqual(verdict(self.requirements, digest, self.receipt, self.response)
                             ["reason"], "invalid_asset_hash")
        self.receipt = None
        self.assertEqual(self.run_gate()["reason"], "missing_runtime_receipt")

    def test_malformed_response(self):
        for response in (None, [], {}, {"status": "PASS"}, {"observations": None},
                         {"observations": []}, {"observations": [None, None]}):
            self.response = response
            self.assertEqual(self.run_gate()["status"], "UNVERIFIED")

    def test_invalid_observations(self):
        original = copy.deepcopy(self.response)
        for field, value in (("id", "unknown"), ("id", []), ("state", "PASS"),
                             ("evidence", ""), ("evidence", None), ("evidence", "x" * 2001)):
            self.response = copy.deepcopy(original)
            self.response["observations"][0][field] = value
            self.assertEqual(self.run_gate()["status"], "UNVERIFIED")
        self.response = {"observations": [original["observations"][0]] * 2}
        self.assertEqual(self.run_gate()["reason"], "invalid_requirement_id")

    def test_no_aesthetic_override(self):
        self.response["aesthetic_score"] = 100
        self.assertEqual(self.run_gate()["status"], "UNVERIFIED")

    def test_stable_requirement_fingerprint(self):
        self.assertEqual(requirements_hash(self.requirements),
                         requirements_hash(dict(reversed(list(self.requirements.items())))))
        self.assertNotEqual(requirements_hash({"r": "red"}), requirements_hash({"r": "blue"}))

    def test_score_does_not_reward_always_abstain(self):
        expected = {"a": "PASS", "b": "FAIL", "c": "UNVERIFIED"}
        result = score(expected, [{"id": key, "status": "UNVERIFIED"} for key in expected])
        self.assertEqual((result["correct"], result["abstentions"]), (1, 3))
        self.assertFalse(result["live_accuracy_verified"])

    def test_score_counts_errors(self):
        result = score({"a": "PASS", "b": "FAIL", "c": "UNVERIFIED"}, [
            {"id": "a", "status": "FAIL"}, {"id": "b", "status": "PASS"},
            {"id": "c", "status": "PASS"},
        ])
        self.assertEqual((result["unsafe_passes"], result["false_rejections"]), (2, 1))

    def test_score_rejects_incomplete_or_duplicate_runs(self):
        for rows in ([], [{"id": "a", "status": "PASS"}] * 2,
                     [{"id": "a", "status": "OK"}], [{"id": "b", "status": "PASS"}]):
            with self.assertRaises(ValueError):
                score({"a": "PASS"}, rows)
        for expected in ({}, {"a": "OK"}):
            with self.assertRaises(ValueError):
                score(expected, [])

    def test_fixtures_reproduce_and_hashes_match(self):
        source = pathlib.Path(__file__).parent / "fixtures"
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            generate(root)
            for path in source.iterdir():
                self.assertEqual(path.read_bytes(), (root / path.name).read_bytes())
            for case in json.loads((root / "cases.json").read_text()):
                data = (root / case["file"]).read_bytes()
                self.assertEqual(hashlib.sha256(data).hexdigest(), case["sha256"])
                self.assertTrue(data.startswith(b"\x89PNG\r\n\x1a\n"))

    def test_evaluator_cli_and_missing_case_failure(self):
        root = pathlib.Path(__file__).parent
        cases = json.loads((root / "fixtures/cases.json").read_text())
        with tempfile.TemporaryDirectory() as directory:
            path = pathlib.Path(directory) / "simulated.json"
            rows = [{"id": c["id"], "status": "UNVERIFIED"}
                    for c in cases if c["split"] == "reserved"]
            path.write_text(json.dumps(rows))
            run = subprocess.run([sys.executable, str(root / "evaluate.py"), str(path)],
                                 capture_output=True, text=True, check=True)
            result = json.loads(run.stdout)
            self.assertEqual((result["cases"], result["abstentions"]), (4, 4))
            path.write_text(json.dumps(rows[:-1]))
            failed = subprocess.run([sys.executable, str(root / "evaluate.py"), str(path)],
                                    capture_output=True, text=True, check=False)
            self.assertNotEqual(failed.returncode, 0)


if __name__ == "__main__":
    unittest.main()
