import json
import os
import tempfile
import unittest

import briefing_baseline

BOARD = """## Due within 24 hours, overdue first (now 2026-11-02T06:30:00Z)
- [c1] Pay the invoice (in todo, high priority, due 2026-10-30T09:00:00Z)
- [c2] Call the bank (in doing, due 2026-11-02T16:00:00Z)
## To do (todo): 3 card(s)
- [c3] Plan the offsite (due 2026-11-05T09:00:00Z)
- [c4] Read the contract
## Doing (doing): 1 card(s)
## Done (done): 1 card(s)
- [c5] Ship the release (due 2026-10-28T09:00:00Z)
(2 more card(s) not shown; use search or list one column)
"""

# Gofer's list_events: a timed event's start and end carry the offset; an all-day one is a date.
EVENTS = {"from": "2026-11-02", "to": "2026-11-02", "time_zone": "Europe/Rome", "events": [
    {"id": "e2", "summary": "Lunch with Anna", "start": "2026-11-02T13:00:00+01:00", "end": "2026-11-02T14:00:00+01:00"},
    {"id": "e1", "summary": "Standup", "start": "2026-11-02T08:00:00Z", "end": "2026-11-02T08:15:00Z"},
]}

# Gofer's list_messages page with unread_only.
EMAILS = {"total": 7, "messages": [
    {"id": f"m{i}", "subject": f"Subject {i}", "from": {"email": f"sender{i}@example.test"},
     "date": f"2026-11-02T0{i}:00:00+01:00", "read": False} for i in range(7)
]}


def bundle(**over):
    b = {"now": "2026-11-02T06:30:00Z", "zone": "Europe/Rome", "board": BOARD,
         "events": json.dumps(EVENTS), "emails": json.dumps(EMAILS)}
    b.update(over)
    return b


class BriefingBaselineTests(unittest.TestCase):
    def test_events_are_in_time_order_in_the_operators_zone(self) -> None:
        out = briefing_baseline.render(bundle())
        self.assertLess(out.index("09:00-09:15 Standup"), out.index("13:00-14:00 Lunch with Anna"))

    def test_an_all_day_event_comes_first(self) -> None:
        events = {"events": [*EVENTS["events"], {"id": "e3", "summary": "Holiday", "all_day": True,
                                                  "start": "2026-11-02", "end": "2026-11-02"}]}
        out = briefing_baseline.render(bundle(events=json.dumps(events)))
        self.assertLess(out.index("- all day Holiday"), out.index("09:00-09:15 Standup"))

    def test_cards_due_on_or_before_today_by_due_date_in_any_column(self) -> None:
        out = briefing_baseline.render(bundle())
        self.assertLess(out.index("Ship the release"), out.index("Pay the invoice"))
        self.assertLess(out.index("Pay the invoice"), out.index("Call the bank"))
        self.assertNotIn("Plan the offsite", out)
        self.assertNotIn("Read the contract", out)
        self.assertNotIn("[c", out)

    def test_today_is_the_operators_day_not_utcs(self) -> None:
        # 23:30 UTC on the 1st is already the 2nd in Rome: a card due at 16:00 UTC on the 2nd is today.
        out = briefing_baseline.render(bundle(now="2026-11-01T23:30:00Z"))
        self.assertIn("Call the bank", out)
        out = briefing_baseline.render(bundle(now="2026-11-01T22:30:00Z", zone="UTC"))
        self.assertNotIn("Call the bank", out)

    def test_unread_count_and_the_five_newest_senders(self) -> None:
        out = briefing_baseline.render(bundle())
        self.assertIn("Unread mail: 7", out)
        for i in (6, 5, 4, 3, 2):
            self.assertIn(f"sender{i}@example.test", out)
        for i in (1, 0):
            self.assertNotIn(f"sender{i}@example.test", out)

    def test_the_snapshot_cap_is_named_not_guessed(self) -> None:
        self.assertIn("2 more cards not shown", briefing_baseline.render(bundle()))

    def test_a_missing_source_is_named(self) -> None:
        out = briefing_baseline.render(bundle(events=None, emails=None))
        self.assertIn("Calendar unavailable", out)
        self.assertIn("Mail unavailable", out)
        self.assertIn("Pay the invoice", out)

    def test_the_total_counts_the_unread_pages_not_read(self) -> None:
        mail = {**EMAILS, "total": 30, "next_offset": 7}
        self.assertIn("Unread mail: 30", briefing_baseline.render(bundle(emails=json.dumps(mail))))

    def test_a_page_mixing_read_mail_counts_only_the_unread(self) -> None:
        read = {"id": "r", "subject": "Seen", "from": {"email": "seen@example.test"},
                "date": "2026-11-02T09:00:00+01:00", "read": True}
        mail = {"total": 8, "messages": [*EMAILS["messages"], read]}
        out = briefing_baseline.render(bundle(emails=json.dumps(mail)))
        self.assertIn("Unread mail: 7", out)
        self.assertNotIn("seen@example.test", out)

    def test_a_quiet_day_is_one_line(self) -> None:
        out = briefing_baseline.render(bundle(board="## To do (todo): 0 card(s)\n",
                                              events=json.dumps({"events": []}),
                                              emails=json.dumps({"total": 0, "messages": []})))
        self.assertEqual(out.strip(), "Nothing on the calendar, nothing due, no unread mail.")

    def test_a_sender_is_named_by_its_name(self) -> None:
        mail = {"total": 1, "messages": [{"id": "m", "subject": "Hi", "read": False,
                                          "from": {"name": "Anna", "email": "anna@example.test"},
                                          "date": "2026-11-02T05:00:00Z"}]}
        self.assertIn("Anna: Hi", briefing_baseline.render(bundle(emails=json.dumps(mail))))



def kept(tool, action, result, status="ok", sidecar="", ended="2026-11-02T06:31:00Z"):
    args = json.dumps({"action": action}) if action else "{}"
    return json.dumps({"tool_call_id": f"{tool}-{action}", "tool": tool, "arguments": args, "status": status,
                       "result": result, "result_sidecar_path": sidecar, "ended_at": ended})


class KeptResultsTests(unittest.TestCase):
    """A job scheduled with keep_results writes results.jsonl; the bundle comes from it."""

    def lines(self, *extra):
        return [kept("board", "list", BOARD, ended="2026-11-02T06:30:30Z"),
                kept("mail__list_events", None, json.dumps(EVENTS)),
                kept("mail__list_messages", None, json.dumps(EMAILS)), *extra]

    def test_the_three_reads_make_the_bundle(self) -> None:
        b = briefing_baseline.bundle_from_results(self.lines(), "Europe/Rome")
        self.assertEqual(b["now"], "2026-11-02T06:30:30Z")
        self.assertEqual(b["board"], BOARD)
        self.assertEqual(briefing_baseline.render(b), briefing_baseline.render(bundle()))

    def test_a_mail_search_feeds_the_mail(self) -> None:
        lines = [kept("board", "list", BOARD, ended="2026-11-02T06:30:30Z"),
                 kept("mail__list_events", None, json.dumps(EVENTS)),
                 kept("mail__search_messages", None, json.dumps(EMAILS))]
        b = briefing_baseline.bundle_from_results(lines, "Europe/Rome")
        self.assertEqual(briefing_baseline.render(b), briefing_baseline.render(bundle()))

    def test_other_mail_tools_and_the_retired_pim_are_not_the_briefings_reads(self) -> None:
        lines = [kept("mail__get_unread_summary", None, json.dumps(EMAILS)),
                 kept("mail__read_event", None, json.dumps(EVENTS)),
                 kept("calendar__get_emails", None, json.dumps(EMAILS)),
                 kept("calendar__get_calendar_events", None, json.dumps(EVENTS))]
        b = briefing_baseline.bundle_from_results(lines, "UTC")
        self.assertIsNone(b["events"])
        self.assertIsNone(b["emails"])

    def test_now_is_the_earliest_instant_as_go_writes_it(self) -> None:
        lines = [kept("board", "list", BOARD, ended="2026-11-02T06:31:00.5Z"),
                 kept("mail__list_messages", None, "{}", ended="2026-11-02T06:31:00Z"),
                 kept("mail__list_events", None, "{}", ended="2026-11-02T06:31:00.123456789Z")]
        self.assertEqual(briefing_baseline.bundle_from_results(lines, "UTC")["now"], "2026-11-02T06:31:00Z")

    def test_the_last_successful_read_wins(self) -> None:
        later = kept("mail__list_messages", None, json.dumps({"total": 0, "messages": []}))
        failed = kept("mail__list_events", None, "boom", status="error")
        b = briefing_baseline.bundle_from_results(self.lines(later, failed), "Europe/Rome")
        self.assertEqual(json.loads(b["emails"]), {"total": 0, "messages": []})
        self.assertEqual(json.loads(b["events"]), EVENTS)

    def test_a_source_not_read_or_failed_is_null(self) -> None:
        lines = [kept("board", "list", BOARD), kept("mail__list_messages", None, "x", status="error")]
        b = briefing_baseline.bundle_from_results(lines, "UTC")
        self.assertIsNone(b["events"])
        self.assertIsNone(b["emails"])

    def test_other_board_actions_are_not_the_list(self) -> None:
        lines = [kept("board", "list", BOARD), kept("board", "search", "1 card(s) match x:")]
        self.assertEqual(briefing_baseline.bundle_from_results(lines, "UTC")["board"], BOARD)

    def test_a_spilled_result_is_read_from_its_sidecar(self) -> None:
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "full.txt")
            with open(path, "w", encoding="utf-8") as f:
                f.write(BOARD)
            lines = [kept("board", "list", "preview only", sidecar=path)]
            self.assertEqual(briefing_baseline.bundle_from_results(lines, "UTC")["board"], BOARD)

if __name__ == "__main__":
    unittest.main()
