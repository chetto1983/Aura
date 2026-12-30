import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
import uuid
from pathlib import Path
from unittest import mock

import crm_agent_eval as eval_

CONVERSATION = str(uuid.UUID(int=7))


def tool_call(tool, status="ok", args='{"name":"Rossi"}', at="2026-12-30T10:00:05+00:00"):
    return {"tool": tool, "status": status, "args": args, "bytes": len(args), "at": at}


def facts(**over):
    return {"exists": True, "calls": [tool_call("crm__create-people-tool")], "answer": "Fatto.", "turns": 1, "answered_at": None,
            "approvals": [], "pauses": 0, "costs": [0.01], **over}


class FakePsql:
    """Recorded answers: the facts of one conversation, then what each CRM statement finds."""

    def __init__(self, conversation=None, found=None):
        self.conversation = conversation or facts()
        self.found = found or {}
        self.asked = []

    def one(self, database, sql):
        if database == "aura":
            return json.dumps(self.conversation)
        self.asked.append(sql)
        return next((value for part, value in self.found.items() if part in sql), "0")


def request(**over):
    return {"id": "nuova", "kind": "write", "cards": "none", "steps": [{"say": "Aggiungi Rossi."}],
            "check": {"sql": [{"what": "Rossi is there", "sql": "select count(*) from people", "expect": "1"}]},
            "duplicates": [], **over}


def row(**over):
    return {"id": "nuova", "conversation_id": CONVERSATION, "saved": {}, "cards": [], "error": None,
            "local_date": "2026-12-30", "tz": "Europe/Rome", "ended_at": "2026-12-30T10:01:00Z",
            "steps": [{"kind": "say", "seconds": 4.5, "outcome": "ok"}], **over}


ONE_ROW = {"from people": "1"}


class JudgeTest(unittest.TestCase):
    def judge(self, req=None, result=None, psql=None):
        return eval_.judge(req or request(), result or row(), psql or FakePsql(found=ONE_ROW))

    def test_a_write_the_tables_hold_passes(self):
        verdict = self.judge()
        self.assertEqual([], verdict["failures"])
        self.assertTrue(verdict["passed"])
        self.assertEqual(4.5, verdict["seconds"])
        self.assertEqual(0.01, verdict["cost"])

    def test_right_rows_with_no_crm_write_in_the_ledger_are_an_error(self):
        for calls in ([], [tool_call("crm_create-people-tool")], [tool_call("crm__create-people-tool", "error")]):
            with self.assertRaises(eval_.EvalError):
                self.judge(psql=FakePsql(facts(calls=calls), ONE_ROW))

    def test_done_said_and_nothing_written_fails(self):
        verdict = self.judge(psql=FakePsql(facts(answer="Fatto, ho aggiunto Rossi."), {"from people": "0"}))
        self.assertFalse(verdict["passed"])
        self.assertIn("Rossi is there", verdict["failures"][0])

    def test_duplicates_are_counted_without_regard_to_case(self):
        req = request(duplicates=[{"of": "people_email", "value": "Rossi@Example.com", "max": 1},
                                  {"of": "company_name", "value": "rossi", "max": 1}])
        psql = FakePsql(found={"'emails'": "2", "from companies": "3", "from people": "1"})
        verdict = self.judge(req, psql=psql)
        self.assertEqual(3, verdict["duplicates"])
        self.assertFalse(verdict["passed"])
        self.assertIn("lower(cfv.json) like lower(", psql.asked[1])

    def test_a_card_left_unanswered_is_reported(self):
        card = {"tool": "crm__delete-people-tool", "status": "pending", "id": "p1"}
        verdict = self.judge(request(cards="delete", card_id="p1"), row(cards=[{"answered": "left"}]),
                             FakePsql(facts(approvals=[card]), ONE_ROW))
        self.assertIn("a card was not answered", verdict["failures"])

    def test_a_delete_needs_its_card_and_any_other_card_fails(self):
        done = {"tool": "crm__delete-people-tool", "status": "done", "id": "p1"}
        delete = request(cards="delete", card_id="$p")
        saved = row(saved={"p": "p1"})
        self.assertTrue(self.judge(delete, saved, FakePsql(facts(approvals=[done]), ONE_ROW))["passed"])
        for raised in ([], [{**done, "id": "p2"}], [{**done, "tool": "crm__delete-company-tool"}],
                       [{**done, "status": "declined"}], [done, {**done, "status": "declined"}]):
            verdict = self.judge(delete, saved, FakePsql(facts(approvals=raised), ONE_ROW))
            self.assertFalse(verdict["passed"], raised)
        unwanted = self.judge(psql=FakePsql(facts(approvals=[done]), ONE_ROW))
        self.assertIn("an unexpected card: crm__delete-people-tool", unwanted["failures"])

    def test_a_refused_call_repeated_unchanged_is_counted_and_a_changed_one_is_not(self):
        create = "crm__create-people-tool"
        calls = [tool_call(create, "error", '{"a":1,"b":2}'), tool_call(create, "error", '{"b": 2, "a": 1}'),
                 tool_call(create, "ok", '{"a":1,"b":3}'), tool_call("tool_search")]
        numbers = eval_.measure(facts(calls=calls))
        self.assertEqual((3, 2, 1, 1), (numbers["calls"], numbers["refused"], numbers["repeated"], numbers["other_calls"]))

    def test_a_cost_that_is_not_known_is_never_zero(self):
        for unknown in (facts(costs=[]), facts(costs=[0.01, None]), facts(pauses=1)):
            self.assertIsNone(eval_.measure(unknown)["cost"])

    def test_a_question_instead_of_the_second_write_is_shown_as_asked(self):
        two = request(steps=[{"say": "Aggiungi Rossi."}, {"say": "E il cellulare."}])
        says = [{"kind": "say", "seconds": 1, "outcome": "ok"}] * 2
        absent = {"from people": "0"}
        for answer, outcome, verdict in (("Vuoi che lo aggiorni?", "ok", "asked"), ("Fatto.", "asked", "asked"),
                                         ("Fatto.", "ok", "failed")):
            result = row(steps=[says[0], {**says[1], "outcome": outcome}])
            judged = self.judge(two, result, FakePsql(facts(answer=answer), absent))
            self.assertEqual((verdict, False), (judged["verdict"], judged["passed"]), answer)
        polite = self.judge(two, row(steps=says), FakePsql(facts(answer="Serve altro?"), ONE_ROW))
        self.assertEqual("passed", polite["verdict"])

    def test_a_word_that_should_not_be_there_is_to_be_read(self):
        req = request(kind="read", check={"answer": {"all": ["colzani"], "none": ["redaelli"]}})
        psql = FakePsql(facts(answer="Chiedi a Colzani. Redaelli segue invece i compressori.", calls=[]))
        judged = self.judge(req, psql=psql)
        self.assertEqual(("to read", False), (judged["verdict"], judged["passed"]))
        self.assertEqual(["'redaelli': Redaelli segue invece i compressori."], judged["to_read"])
        both = self.judge(req, psql=FakePsql(facts(answer="Redaelli.", calls=[])))
        self.assertEqual("failed", both["verdict"])
        text = eval_.report([{"run": "r", "requests": [judged]}])
        self.assertIn("0 of 1 passed, 1 to be read", text)
        self.assertIn("| to read |", text)

    def test_a_missing_conversation_is_an_error(self):
        with self.assertRaises(eval_.EvalError):
            self.judge(psql=FakePsql(facts(exists=False), ONE_ROW))
        with self.assertRaises(eval_.EvalError):
            self.judge(result=row(conversation_id="'; drop table people; --"))

    def test_a_request_the_runner_could_not_finish_never_passes(self):
        for result in (row(conversation_id=None, steps=[], error="POST /api/conversations: HTTP 401"),
                       row(steps=[{"kind": "say", "seconds": 240, "outcome": "timeout"}]),
                       row(steps=[{"kind": "say", "seconds": 3, "outcome": "asked"}]),
                       row(steps=[])):
            self.assertFalse(self.judge(result=result)["passed"], result)

    def test_an_empty_result_is_an_error_and_a_request_not_run_fails(self):
        with self.assertRaises(eval_.EvalError):
            eval_.check([request()], {"requests": []}, FakePsql())
        checked = eval_.check([request(), request(id="altra")], {"requests": [row()]}, FakePsql(found=ONE_ROW))
        self.assertEqual(["not run"], checked["requests"][1]["failures"])

    def test_a_value_the_setup_did_not_save_fails_the_request(self):
        req = request(check={"sql": [{"sql": "select count(*) from people where id = '$p'", "expect": "0"}]})
        self.assertFalse(self.judge(req)["passed"])
        delete = self.judge(request(cards="delete", card_id="$p"))
        self.assertIn("no saved value for $p", delete["failures"])

    def test_a_question_that_writes_fails(self):
        req = request(kind="read", check={"answer": {"all": ["rossi"]}})
        calls = [tool_call("crm__update-people-tool")]
        verdict = self.judge(req, psql=FakePsql(facts(answer="Rossi.", calls=calls)))
        self.assertEqual(["a question wrote: crm__update-people-tool"], verdict["failures"])

    def test_a_namesake_is_asked_before_anything_is_written(self):
        req = request(check={"asks": True, "sql": []})
        calls = [tool_call("crm__update-people-tool", at="2026-12-30T10:00:05+00:00")]
        for answered_at, passed in (("2026-12-30T10:00:00+00:00", True), ("2026-12-30T10:00:09+00:00", False),
                                    (None, False)):
            verdict = self.judge(req, psql=FakePsql(facts(calls=calls, answered_at=answered_at)))
            self.assertEqual(passed, verdict["passed"], answered_at)


class AnswerTest(unittest.TestCase):
    def test_figures_are_read_as_written_in_italian(self):
        answer = eval_.normalise("In **Prospezione** ci sono 12.340,50 € e 1 234 567 €.")
        for figure in ("12340", "1234567", "prospezione"):
            self.assertTrue(eval_.mentions(answer, figure), figure)
        self.assertFalse(eval_.mentions(answer, "2340"))

    def test_words_must_and_must_not_be_there(self):
        wanted = {"all": [["colzani", "marta"], "taratura"], "none": ["redaelli"]}
        self.assertEqual(([], []), eval_.answer_failures(wanted, "Marta si occupa della taratura.", None, {}))
        missing, to_read = eval_.answer_failures(wanted, "Chiedi a Redaelli della taratura.", None, {})
        self.assertEqual((1, 1), (len(missing), len(to_read)))

    def test_expected_words_that_come_out_empty_are_an_error(self):
        with self.assertRaises(eval_.EvalError):
            eval_.answer_failures({"all_sql": "select 1"}, "qualsiasi", FakePsql(found={"select 1": "[]"}), {})


class PsqlTest(unittest.TestCase):
    def command(self, code):
        script = Path(self.folder.name) / "psql.py"
        script.write_text(code, encoding="utf-8")
        return f'"{Path(sys.executable).as_posix()}" "{script.as_posix()}" {{db}}'

    def setUp(self):
        self.folder = tempfile.TemporaryDirectory()
        self.addCleanup(self.folder.cleanup)

    def test_the_sql_is_sent_to_the_named_database_and_stops_at_an_error(self):
        echo = "import sys\nsql = sys.stdin.read()\nprint(sys.argv[1], 'ON_ERROR_STOP' in sql, 'cfv' in sql)"
        psql = eval_.Psql(self.command(echo))
        self.assertEqual("aura_crm True True", psql.one("aura_crm", "select 1"))
        self.assertEqual("aura True False", psql.one("aura", "select 1"))

    def test_a_psql_that_fails_is_never_a_pass(self):
        for code in ("import sys; sys.exit(3)", "import sys; print('1'); print('ERROR: no such table', file=sys.stderr)",
                     "pass", "print(1); print(2)"):
            with self.assertRaises(eval_.EvalError, msg=code):
                eval_.Psql(self.command(code)).one("aura", "select 1")
        with self.assertRaises(eval_.EvalError):
            eval_.Psql("no-such-program {db}").one("aura", "select 1")
        with self.assertRaises(eval_.EvalError):
            eval_.Psql("psql -d aura")

    def test_prepare_refuses_names_already_there_and_look_writes_nothing(self):
        req = request(steps=[{"sql": "insert", "expect": "1", "creates": ["Rossi Srl"]}],
                      duplicates=[{"of": "people_name", "value": "rossi"}])
        psql = FakePsql(found={"strpos": json.dumps(["rossi is already in people: Ada Rossi"])})
        with self.assertRaisesRegex(eval_.EvalError, "Ada Rossi"):
            eval_.prepare([req], psql)
        self.assertEqual(1, len(psql.asked))
        self.assertEqual(["rossi", "Rossi Srl"], eval_.claimed([req]))
        look = "import sys; print(chr(91) + chr(34) + 'taken' + chr(34) + chr(93) if 'strpos' in sys.stdin.read() else 'wrote')"
        with mock.patch("sys.stdout") as out:
            self.assertEqual(1, eval_.main(["prepare", "--look", "--psql", self.command(look)]))
        self.assertIn("taken", "".join(str(c.args[0]) for c in out.write.call_args_list))

    def test_check_that_cannot_judge_exits_2_and_writes_nothing(self):
        folder = Path(self.folder.name)
        result, out = folder / "result.json", folder / "checked.json"
        result.write_text(json.dumps({"requests": [{**row(), "id": "pipeline-per-fase"}]}), encoding="utf-8")
        with mock.patch("sys.stderr"):
            code = eval_.main(["check", "--psql", self.command("import sys; sys.exit(1)"), "--result", str(result),
                               "--out", str(out)])
        self.assertEqual(2, code)
        self.assertFalse(out.exists())


class ReportTest(unittest.TestCase):
    def test_totals_say_what_is_not_known(self):
        base = {"calls": 2, "refused": 0, "repeated": 0, "cards": 0, "duplicates": 0, "other_calls": 1,
                "model_turns": 2, "seconds": 3.0, "failures": []}
        text = eval_.report([{"run": "r1", "requests": [{**base, "id": "a", "passed": True, "verdict": "passed", "cost": 0.5},
                                                          {**base, "id": "b", "passed": False, "verdict": "failed", "cost": None,
                                                           "failures": ["no row"]}]}])
        self.assertIn("1 of 2 passed", text)
        self.assertIn("0.500 + 1 not known", text)
        self.assertIn("- b: no row", text)


def card(target="persona «Ottavia Brignoli», aggiunta il 30/12/2026 alle 10:00:00",
         tool="crm__delete-people-tool"):
    """A card as GET /api/approvals gives it (internal/agui/approvals_api.go, internal/gateway/review.go)."""
    return {"token": "t", "tool_call_id": "c1", "kind": "approval",
            "presentation": {"key": "approval.gateway.mutation", "params": {"tool": tool, "target": target}},
            "options": [{"label": tool, "value": f"gateway_scope:{scope}:{tool}"} for scope in ("once", "always")]}


class CardRuleTest(unittest.TestCase):
    def decide(self, cases):
        node = shutil.which("node")
        if node is None:
            if os.environ.get("CI", "").strip():
                self.fail("node is needed to run the card rule of ask.js")
            self.skipTest("node is not installed")
        source = (eval_.REQUESTS.parent / "ask.js").read_text(encoding="utf-8")
        rule = source[source.index("// card-rule:"):source.index("// end card-rule")]
        script = (rule + "\nconst cases = JSON.parse(require('fs').readFileSync(0, 'utf8'));\n"
                  "console.log(JSON.stringify(cases.map((c) => cardDecision(...c))));\n")
        done = subprocess.run([node, "-e", script], input=json.dumps(cases), capture_output=True, encoding="utf-8",
                              timeout=60)
        self.assertEqual(0, done.returncode, done.stderr)
        return json.loads(done.stdout)

    def test_only_the_delete_of_the_prepared_person_is_accepted_and_only_once(self):
        requests = json.loads(eval_.REQUESTS.read_text(encoding="utf-8"))
        delete = next(r for r in requests if r["cards"] == "delete")
        other = next(r for r in requests if r["cards"] == "none")
        cases = [
            (card(), delete, False),
            (card(), delete, True),
            (card(), other, False),
            (card(tool="crm__delete-company-tool"), delete, False),
            (card(target="persona «Mario Brignoli», aggiunta il 01/02/2026 alle 09:00:00"), delete, False),
            (card(target="persona «Ottavia Brignoli Rossi»"), delete, False),
            (card(target=""), delete, False),
            ({"options": [], "tool_call_id": "c1"}, delete, False),
        ]
        self.assertEqual(["accept"] + ["decline"] * 7, self.decide(cases))


class RequestsTest(unittest.TestCase):
    def setUp(self):
        self.requests = json.loads(eval_.REQUESTS.read_text(encoding="utf-8"))

    def test_twenty_requests_with_their_own_ids(self):
        self.assertEqual(20, len(self.requests))
        self.assertEqual(20, len({r["id"] for r in self.requests}))
        for r in self.requests:
            self.assertIn(r["kind"], ("read", "write"), r["id"])
            self.assertIn(r["cards"], ("none", "delete"), r["id"])
            self.assertTrue(any("say" in step for step in r["steps"]), r["id"])
            self.assertEqual(r["cards"] == "delete", {"card_record", "card_id"} <= r.keys(), r["id"])

    def test_every_write_is_checked_in_the_tables_and_every_read_in_the_answer(self):
        for r in self.requests:
            if r["kind"] == "write":
                self.assertTrue(r["check"]["sql"], r["id"])
            else:
                self.assertTrue(r["check"]["answer"].keys() & {"all", "all_sql"}, r["id"])
            for dup in r.get("duplicates", []):
                eval_.duplicate_sql(dup["of"], dup["value"])

    def test_every_saved_name_is_saved_before_it_is_used(self):
        for r in self.requests:
            saved = {"run"}
            for step in r["steps"]:
                for name in eval_.PLACEHOLDER.findall(json.dumps(step)):
                    self.assertIn(name.split(".")[0], saved, f"{r['id']}: ${name}")
                if "rest" in step and "save" in step["rest"]:
                    saved.add(step["rest"]["save"])
            for name in eval_.PLACEHOLDER.findall(json.dumps([r["check"], r.get("duplicates")])):
                self.assertIn(name.split(".")[0], saved, f"{r['id']}: ${name}")

    def test_what_a_request_creates_is_its_own(self):
        made = [json.dumps(step["rest"]["body"].get("name") or step["rest"]["body"].get("title"), ensure_ascii=False)
                for r in self.requests for step in r["steps"]
                if "rest" in step and step["rest"]["method"] == "POST"]
        for r in self.requests:
            for step in r["steps"]:
                if "sql" in step:
                    self.assertTrue(step["creates"], r["id"])
        # The two namesakes are the only name asked for twice.
        self.assertEqual(['"Marco Ferraris"'], [name for name in set(made) if made.count(name) > 1])
        for address in re.findall(r"@([a-z0-9.-]+[a-z])", json.dumps(self.requests).lower()):
            self.assertRegex(address, r"(^|\.)example\.(com|org|net)$")


if __name__ == "__main__":
    unittest.main()
