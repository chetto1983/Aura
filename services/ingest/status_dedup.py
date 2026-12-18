"""Publish the ingest status when it changes, not on every CocoIndex snapshot.

Between changes CocoIndex keeps yielding the same counts, and each snapshot was one
ArcadeDB write; on the lab VM that write timed out under load. The row says where the
reconciler is now, so a repeat of what it already says carries nothing.

The remembered state is per process. A status row that someone else recreates or empties would
not come back until the counts next change, so the full pass asks for it again (again()): the
row is rewritten at least once per pass, and observed_at in it means "when the status was last
written", which is at most one pass old.
"""

from collections.abc import Callable

State = tuple[str, int, int, int]


class OnChange:
    """Remembers the last state that was written, for one identity (one process owns one)."""

    def __init__(self) -> None:
        self._published: State | None = None
        self._last_write: Callable[[], None] | None = None

    def publish(self, state: State, write: Callable[[], None]) -> None:
        """Run write() unless state is what was last written.

        The state is remembered only after write() returns: a write that raises leaves
        the old one in place, so the next snapshot with the same counts tries again.
        """
        if state == self._published:
            return
        write()
        self._published = state
        self._last_write = write

    def again(self) -> None:
        """Run the last successful write() once more, whatever the counts; nothing before the first."""
        if self._last_write is not None:
            self._last_write()
