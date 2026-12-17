"""How a file is named in the index: its searchable words, and the name its card is parsed under."""

import pathlib
import re


def name_words(file_name: str) -> str:
    """The name as written plus its non-alphanumeric runs split, for the full-text index."""
    return file_name + " " + re.sub(r"[^0-9A-Za-z]+", " ", file_name)


def card_name(file_name: str, converted_path: str) -> str:
    """The real stem under the extension filecard will actually parse.

    The name filecard is given does TWO jobs and both have to be served here.

    It ROUTES: Request.ext() prefers FileName over Path, so carding a converted .ods under
    the name "x.ods" falls through to "file, 12 KB" -- the conversion happens and is then
    thrown away. MEASURED: 12/12 fixture formats card structurally when the CONVERTED
    extension is used, against 4/12 before.

    And it is DISPLAYED: the card opens with this name, that first line is indexed, and the
    agent reads it back. Passing the converted temp file's whole basename served the routing
    and lost the name -- measured 2026-08-16, a chat attachment carded as "tmptq9teunw.pdf"
    while the file_name stored beside it was already correct.

    LibreOffice keeps the stem, so this only ever changes the extension, which is an honest
    statement of what was parsed. source_key on the row still carries the true original key.
    """
    return pathlib.PurePosixPath(file_name).stem + pathlib.PurePosixPath(converted_path).suffix
