"""Score recorded outcomes offline: python3 evaluate.py RESULTS.json [dev|reserved].

Does not call a model or certify receipts. RESULTS is a list of {id,status} objects.
Use separate runs for baseline and candidate. Never pass expected labels to a model.
"""

import json
import pathlib
import sys

from gate import score


if __name__ == "__main__":
    split = sys.argv[2] if len(sys.argv) > 2 else "reserved"
    cases = json.loads((pathlib.Path(__file__).parent / "fixtures/cases.json").read_text())
    expected = {case["id"]: case["expected"] for case in cases if case["split"] == split}
    results = json.loads(pathlib.Path(sys.argv[1]).read_text())
    print(json.dumps(score(expected, results), indent=2))
