"""How a test learns that its environment is missing: it skips locally and fails under $CI.

A skip under $CI is a falsely green job that exercised nothing, so a test never reads $CI or
skips by itself; it asks here (the Go side's internal/testenv).
"""

import os

import pytest


def require_env(name: str) -> str:
    """The value of `name`; with it unset the test skips, and under $CI it fails."""
    value = os.environ.get(name, "")
    if value:
        return value
    if os.environ.get("CI"):
        pytest.fail(f"{name} is unset under CI: this test never ran")
    pytest.skip(f"{name} is unset")
