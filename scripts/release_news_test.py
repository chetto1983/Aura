from __future__ import annotations

import pathlib
import tempfile
import unittest

import release_news

TWELVE = "".join(f"- Line {n}.\n" for n in range(1, 13))


class ReleaseNewsTest(unittest.TestCase):
    def check(self, tag: str, **news: str | bytes) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            for lang, text in news.items():
                content = text if isinstance(text, bytes) else text.encode()
                (root / f"v1.3.0.{lang}.md").write_bytes(content)
            release_news.check(root, tag)

    def test_twelve_lines_in_both_languages_pass(self) -> None:
        self.check("v1.3.0", it=TWELVE, en=TWELVE)

    def test_thirteen_lines_fail(self) -> None:
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0\.en\.md has 13 lines"):
            self.check("v1.3.0", it=TWELVE, en=TWELVE + "- One more.\n")

    def test_blank_lines_count(self) -> None:
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0\.it\.md has 13 lines"):
            self.check("v1.3.0", it="\n" * 12 + "- One.\n", en=TWELVE)

    def test_over_4096_bytes_fail(self) -> None:
        self.check("v1.3.0", it="a" * 4096, en=TWELVE)
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0\.it\.md has 4097 bytes"):
            self.check("v1.3.0", it="a" * 4095 + "\u00e8", en=TWELVE)

    def test_one_language_alone_fails(self) -> None:
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0\.en\.md is missing"):
            self.check("v1.3.0", it=TWELVE)
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0\.it\.md is missing"):
            self.check("v1.3.0", en=TWELVE)

    def test_empty_news_fail(self) -> None:
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0\.it\.md is empty"):
            self.check("v1.3.0", it=" \n\n", en=TWELVE)

    def test_html_fails(self) -> None:
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0\.en\.md holds HTML"):
            self.check("v1.3.0", it=TWELVE, en="- New <b>calendar</b>.\n")
        self.check("v1.3.0", it="- Meno di 5 < 10 secondi.\n", en=TWELVE)

    def test_a_prerelease_needs_its_own_news(self) -> None:
        with self.assertRaisesRegex(ValueError, r"v1\.3\.0-rc1\.it\.md is missing"):
            self.check("v1.3.0-rc1", it=TWELVE, en=TWELVE)

    def test_a_malformed_tag_or_unreadable_text_is_a_fault(self) -> None:
        with self.assertRaisesRegex(ValueError, "not a version tag"):
            self.check("../v1.3.0", it=TWELVE, en=TWELVE)
        with self.assertRaises(UnicodeDecodeError):
            self.check("v1.3.0", it=b"\xff\xfe", en=TWELVE)


if __name__ == "__main__":
    unittest.main()
