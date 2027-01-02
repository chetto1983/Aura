from __future__ import annotations

import contextlib
import io
import pathlib
import tempfile
import unittest
from unittest import mock

import release_channel

# Other tags live in the same repository: they name no version of Aura.
FOREIGN = ["installer-v0.2.16", "pre-rewrite-2026-05-27", "v2", "edge", ""]


class MayMoveTest(unittest.TestCase):
    def test_the_highest_stable_version_moves_the_channel(self) -> None:
        self.assertTrue(release_channel.may_move("v1.4.0", ["v1.3.0", "v1.4.0", *FOREIGN]))

    def test_a_rerun_of_the_highest_moves_it_again(self) -> None:
        self.assertTrue(release_channel.may_move("v1.4.0", ["v1.3.0", "v1.4.0", "v1.4.0"]))

    def test_a_prerelease_never_moves_it(self) -> None:
        self.assertFalse(release_channel.may_move("v1.3.0-rc1", ["v1.2.0", "v1.3.0-rc1"]))

    def test_a_prerelease_of_a_later_version_does_not_hold_a_release_back(self) -> None:
        self.assertTrue(release_channel.may_move("v1.3.0", ["v1.3.0", "v1.4.0-rc1"]))

    def test_an_old_patch_published_late_does_not_move_it_back(self) -> None:
        self.assertFalse(release_channel.may_move("v1.3.1", ["v1.3.0", "v1.3.1", "v1.4.0"]))

    def test_versions_compare_as_numbers(self) -> None:
        tags = ["v1.9.0", "v1.10.0"]
        self.assertTrue(release_channel.may_move("v1.10.0", tags))
        self.assertFalse(release_channel.may_move("v1.9.0", tags))

    def test_a_malformed_tag_is_a_fault(self) -> None:
        for tag in ("1.3.0", "v1.3", "v1.3.0\n", "v01.3.0", "v1.3.0-", "v1.3.0;id", "v1.3.0/../x", "v1.\u0663.0", ""):
            with self.subTest(tag=tag), self.assertRaisesRegex(ValueError, "not a version tag"):
                release_channel.may_move(tag, [tag])

    def test_a_tag_that_is_not_in_the_list_is_a_fault(self) -> None:
        for tags in ([], ["v1.2.0"], FOREIGN):
            with self.subTest(tags=tags), self.assertRaisesRegex(ValueError, "not among"):
                release_channel.may_move("v1.3.0", tags)


class ExitStatusTest(unittest.TestCase):
    def run_main(self, tag: str, tags: str | None) -> int:
        self.printed = io.StringIO()
        with tempfile.TemporaryDirectory() as directory:
            path = pathlib.Path(directory) / "tags"
            if tags is not None:
                path.write_text(tags, encoding="utf-8")
            argv = ["release_channel.py", "--tag", tag, "--tags-from", str(path)]
            with (
                mock.patch("sys.argv", argv),
                contextlib.redirect_stdout(self.printed),
                contextlib.redirect_stderr(io.StringIO()),
            ):
                return release_channel.main()

    def test_zero_may_move_three_may_not_one_is_a_fault(self) -> None:
        self.assertEqual(self.run_main("v1.4.0", "v1.3.0\nv1.4.0\n"), 0)
        self.assertEqual(self.run_main("v1.3.0", "v1.3.0\nv1.4.0\n"), 3)
        self.assertEqual(self.run_main("v1.3.0", ""), 1)
        self.assertEqual(self.run_main("v1.3", "v1.3\n"), 1)
        self.assertEqual(self.run_main("v1.3.0", None), 1)

    def test_a_held_back_version_warns_and_names_the_higher_one(self) -> None:
        self.run_main("v1.3.1", "v1.3.1\nv1.10.0\nv1.9.0\nv2.0.0-rc1\n")
        self.assertRegex(self.printed.getvalue(), r"\A::warning::v1\.3\.1 is below v1\.10\.0")

    def test_a_prerelease_and_the_highest_do_not_warn(self) -> None:
        for tag in ("v1.4.0-rc1", "v1.3.0"):
            self.run_main(tag, "v1.3.0\nv1.4.0-rc1\n")
            self.assertNotIn("::warning::", self.printed.getvalue())


if __name__ == "__main__":
    unittest.main()
