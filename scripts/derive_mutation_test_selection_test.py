from __future__ import annotations

import hashlib
import json
import pathlib
import tempfile
import unittest

import derive_mutation_test_selection as derive
import go_mutation_cache

REPO = pathlib.Path(__file__).resolve().parents[1]
TARGET = "internal/p/target.go"
TEST_FILE = "package p\n\nimport \"testing\"\n\n{body}"


def go_test_functions(*names: str) -> str:
    return "".join(f"func {name}(t *testing.T) {{}}\n\n" for name in names)


class SelectionDriftTest(unittest.TestCase):
    """The tripwire: a list derived on one state of a target says nothing about another."""

    def test_every_recorded_selection_still_matches_its_target(self) -> None:
        document = json.loads(go_mutation_cache.TEST_SELECTION_PATH.read_text(encoding="utf-8"))
        for relative_path, entry in document["selections"].items():
            with self.subTest(path=relative_path):
                self.assertEqual(
                    derive.drift(REPO, relative_path, entry),
                    [],
                    f"re-derive: PYTHONPATH=scripts python3 scripts/derive_mutation_test_selection.py --write {relative_path}",
                )

    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)
        self.write(TARGET, "package p\n\nfunc F() int { return 1 }\n")
        self.write("internal/p/target_test.go", TEST_FILE.format(body=go_test_functions("TestF", "TestOther")))
        self.write("internal/p/target_edge_test.go", TEST_FILE.format(body=go_test_functions("TestEdge")))
        self.write("internal/p/targetish_test.go", TEST_FILE.format(body=go_test_functions("TestNotNextToIt")))
        self.write(
            "internal/p/target_db_test.go",
            "//go:build db_integration\n\n" + TEST_FILE.format(body=go_test_functions("TestTagged")),
        )
        self.entry = {
            "derived_at_commit": "1" * 40,
            "target_sha256": hashlib.sha256((self.root / TARGET).read_bytes()).hexdigest(),
            "tests": ["TestEdge", "TestF"],
            "excluded": {"TestOther": "covers another file"},
        }

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def write(self, relative: str, body: str) -> None:
        path = self.root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(body, encoding="utf-8")

    def test_a_current_entry_has_no_drift(self) -> None:
        # Neither a tagged test nor one in a file that merely shares the prefix is "next to" it.
        self.assertEqual(derive.drift(self.root, TARGET, self.entry), [])

    def test_a_changed_target_is_drift(self) -> None:
        self.write(TARGET, "package p\n\nfunc F() int { return 2 }\n")
        self.assertEqual(derive.drift(self.root, TARGET, self.entry), [f"{TARGET} changed since 111111111111"])

    def test_a_new_test_next_to_the_target_is_drift(self) -> None:
        self.write("internal/p/target_more_test.go", TEST_FILE.format(body=go_test_functions("TestNew")))
        self.assertEqual(
            derive.drift(self.root, TARGET, self.entry),
            [f"TestNew, declared next to {TARGET}, is neither selected nor excluded"],
        )

    def test_an_exclusion_must_give_a_reason_and_name_a_declared_unselected_test(self) -> None:
        self.entry["excluded"] = {"TestOther": " ", "TestF": "dup", "TestGone": "was here"}
        self.assertEqual(
            derive.drift(self.root, TARGET, self.entry),
            [
                "excluded TestF is also selected or gives no reason",
                "excluded TestGone is no longer declared next to internal/p/target.go",
                "excluded TestOther is also selected or gives no reason",
            ],
        )


class DerivationRuleTest(unittest.TestCase):
    def test_a_profile_yields_the_target_blocks_and_their_counts_only(self) -> None:
        profile = (
            "mode: set\n"
            "example.com/m/internal/p/target.go:3.2,5.1 2 1\n"
            "example.com/m/internal/p/target.go:7.2,9.1 1 0\n"
            "example.com/m/internal/p/other_target.go:3.2,5.1 2 1\n"
        )
        self.assertEqual(
            derive.parse_profile(profile, "/internal/p/target.go"),
            {(3, 2, 5, 1): 1, (7, 2, 9, 1): 0},
        )

    def test_a_block_most_tests_run_selects_nobody_and_any_other_block_selects_its_runners(self) -> None:
        setup, handler, unused = (1, 2, 3, 1), (5, 2, 9, 1), (11, 2, 12, 1)
        hits = {f"TestBuildsAServer{i}": {setup} for i in range(9)}
        hits["TestTheHandler"] = {setup, handler}
        hits["TestPure"] = set()
        selected, setup_blocks = derive.covered_selection(hits, 0.1)
        self.assertEqual(selected, {"TestTheHandler"})
        self.assertEqual(setup_blocks, {setup})
        self.assertNotIn(unused, setup_blocks)

    def test_only_a_mutant_coverage_cannot_attribute_is_probed(self) -> None:
        setup, handler = (3, 2, 5, 1), (8, 2, 12, 1)
        blocks = {setup, handler}
        self.assertFalse(derive.unattributable({9, 10}, blocks, {setup}))
        self.assertTrue(derive.unattributable({4}, blocks, {setup}), "inside the setup block")
        self.assertTrue(derive.unattributable({1}, blocks, {setup}), "a package-level declaration")
        self.assertTrue(derive.unattributable({9, 1}, blocks, {setup}), "one unattributable line is enough")

    def test_changed_lines_name_the_original_lines_a_mutant_rewrites(self) -> None:
        original = "a\nb\nc\nd\n"
        self.assertEqual(derive.changed_lines(original, "a\nB\nc\nd\n"), {2})
        self.assertEqual(derive.changed_lines(original, "a\nB\nC\nd\n"), {2, 3})
        self.assertEqual(derive.changed_lines(original, "a\nb\nx\nc\nd\n"), {2, 3}, "an insertion names its neighbours")

    def test_the_killers_are_the_failing_top_level_tests(self) -> None:
        events = "\n".join(
            [
                json.dumps({"Action": "fail", "Test": "TestA"}),
                json.dumps({"Action": "fail", "Test": "TestA/sub"}),
                json.dumps({"Action": "pass", "Test": "TestB"}),
                json.dumps({"Action": "fail"}),
                "# build output that is not JSON",
            ]
        )
        self.assertEqual(derive.failing_tests(events), {"TestA"})


if __name__ == "__main__":
    unittest.main()
