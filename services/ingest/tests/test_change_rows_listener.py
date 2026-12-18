"""The listener's failure is reported once per kind, with no database."""

import asyncio

from ingest.changes import ChangeRows

IDENTITY = "11111111-1111-1111-1111-111111111111"


def rows_listening(outcomes):
    """A ChangeRows whose _listen follows `outcomes`: an exception is raised, None succeeds."""
    rows = ChangeRows("postgres://unused", IDENTITY, "bucket")
    pending = list(outcomes)

    async def listen():
        outcome = pending.pop(0)
        if outcome is not None:
            raise outcome

    rows._listen = listen
    return rows


def waits(rows, count):
    async def run():
        for _ in range(count):
            await rows.wait(0.0)

    asyncio.run(run())


def test_the_same_listener_failure_is_printed_once(capsys):
    waits(rows_listening([OSError("down")] * 3), 3)

    assert capsys.readouterr().err.count("not listening, polling: OSError") == 1


def test_a_different_failure_is_printed_again(capsys):
    waits(rows_listening([OSError("down"), TimeoutError("slow"), TimeoutError("slow")]), 3)

    err = capsys.readouterr().err
    assert err.count("polling: OSError") == 1
    assert err.count("polling: TimeoutError") == 1


def test_the_failure_is_printed_again_after_the_listener_has_been_back(capsys):
    waits(rows_listening([OSError("down"), None, OSError("down again")]), 3)

    assert capsys.readouterr().err.count("not listening, polling: OSError") == 2


def test_only_the_type_is_logged_not_the_message(capsys):
    waits(rows_listening([OSError("postgres://user:secret@host/db")]), 1)

    assert "secret" not in capsys.readouterr().err
