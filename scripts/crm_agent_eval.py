#!/usr/bin/env python3
"""Judge the CRM's twenty requests (scripts/eval/crm/requests.json) by what the tables hold.

The requests are asked from the cockpit by scripts/eval/crm/ask.js, which gives a result file. What Aura
said counts only for a read; a write passes when the CRM's own rows say so.

    python3 scripts/crm_agent_eval.py prepare --psql 'psql -U aura -d {db} -At'
    python3 scripts/crm_agent_eval.py check   --psql '...' --result run1.json --out checked1.json
    python3 scripts/crm_agent_eval.py report  checked1.json checked2.json

`--psql` is any command that takes SQL on stdin and prints unaligned tuples; `{db}` becomes `aura` or
`aura_crm`, and its role must see every identity's rows. A statement that fails stops everything: it is
never a pass. Run `check` before the run's conversations are deleted: they carry the calls and the costs.
"""

import argparse
import contextlib
import json
import re
import shlex
import subprocess
import sys
import unicodedata
import uuid
from datetime import datetime
from pathlib import Path

REQUESTS = Path(__file__).resolve().parent / "eval" / "crm" / "requests.json"
CRM_PREFIX = "crm__"
WRITE_VERBS = ("create", "update", "delete", "attach", "detach", "upload")

# Values are stored by field code: the view saves every check the same three joins.
CRM_VIEW = """create temp view cfv as
select v.entity_type, v.entity_id, f.code, f.name as field, v.string_value, v.text_value, v.float_value,
       v.date_value, v.datetime_value, v.json_value::text as json, o.name as option
  from custom_field_values v
  join custom_fields f on f.id = v.custom_field_id
  left join custom_field_options o on o.id = v.string_value;
"""

DUPLICATE_TABLES = {
    "people_name": ("people", "name"),
    "company_name": ("companies", "name"),
    "opportunity_name": ("opportunities", "name"),
    "task_title": ("tasks", "title"),
    "note_title": ("notes", "title"),
}
PLACEHOLDER = re.compile(r"\$([a-z][a-z_]*(?:\.[a-z_0-9]+)*)")


class EvalError(Exception):
    """Something that stops the judging: never counted as a passed or a failed request."""


class Psql:
    def __init__(self, command):
        if "{db}" not in command:
            raise EvalError("--psql must name the database as {db}")
        self.command = command

    def one(self, database, sql):
        """The single line a statement answers."""
        prefix = "\\set QUIET on\n\\set ON_ERROR_STOP on\n" + (CRM_VIEW if database == "aura_crm" else "")
        argv = shlex.split(self.command.replace("{db}", database))
        try:
            done = subprocess.run(argv, input=prefix + sql.rstrip().rstrip(";") + ";\n",
                                  capture_output=True, encoding="utf-8", timeout=120)
        except (OSError, subprocess.TimeoutExpired) as err:
            raise EvalError(f"psql did not run: {err}") from err
        if done.returncode != 0 or "ERROR:" in done.stderr:
            raise EvalError(f"psql failed on {database} ({done.returncode}): {done.stderr.strip()[:600]}\n{sql}")
        lines = done.stdout.strip("\r\n").splitlines()
        if len(lines) != 1:
            raise EvalError(f"psql answered {len(lines)} lines on {database}, want one:\n{sql}")
        return lines[0].strip()


def literal(value):
    return "'" + str(value).replace("'", "''") + "'"


def fill(text, values):
    """Put saved values in place of $name.path. SQL quotes are doubled; an unknown name is an error."""

    def put(match):
        value = values
        for part in match.group(1).split("."):
            if not isinstance(value, dict) or part not in value:
                raise EvalError(f"no saved value for ${match.group(1)}")
            value = value[part]
        return str(value).replace("'", "''")

    return PLACEHOLDER.sub(put, text)


def prepare(requests, psql):
    for request in requests:
        for step in request["steps"]:
            if "sql" not in step:
                continue
            got = psql.one("aura_crm", step["sql"])
            if got != step["expect"]:
                raise EvalError(f"{request['id']}: setup answered {got!r}, want {step['expect']!r}")


def normalise(text):
    text = unicodedata.normalize("NFC", text).casefold()
    text = re.sub(r"[*_`]", "", text)
    # 12.500, 12 500 and 12'500 are 12500; a decimal comma stays.
    text = re.sub(r"(?<=\d)[.\u00a0\u202f '\u2019](?=\d{3}(?!\d))", "", text)
    return re.sub(r"\s+", " ", text)


def mentions(answer, word):
    word = normalise(word)
    if word.isdigit():
        return re.search(rf"(?<!\d){word}(?!\d)", answer) is not None
    return word in answer


def answer_failures(wanted, answer, psql, values):
    failures = []
    answer = normalise(answer)
    words = list(wanted.get("all", []))
    if "all_sql" in wanted:
        computed = json.loads(psql.one("aura_crm", fill(wanted["all_sql"], values)))
        if not computed:
            raise EvalError("the expected words came out empty: the check would pass on any answer")
        words += computed
    for word in words:
        alternatives = word if isinstance(word, list) else [word]
        if not any(mentions(answer, one) for one in alternatives):
            failures.append(f"the answer does not say {alternatives[0]!r}")
    failures += [f"the answer says {word!r}" for word in wanted.get("none", []) if mentions(answer, word)]
    return failures


def duplicate_sql(kind, value):
    if kind == "people_email":
        return ("select count(*) from people p join cfv on cfv.entity_id = p.id and cfv.code = 'emails' "
                f"where p.deleted_at is null and lower(cfv.json) like lower({literal('%' + json.dumps(value) + '%')})")
    if kind == "company_domain":
        return ("select count(distinct c.id) from companies c join cfv on cfv.entity_id = c.id and cfv.code = 'domains', "
                "jsonb_array_elements_text(cfv.json::jsonb) e where c.deleted_at is null and "
                f"regexp_replace(lower(e), '^(https?://)?(www\\.)?|/.*$', '', 'g') = {literal(value.lower())}")
    table, column = DUPLICATE_TABLES[kind]
    return (f"select count(*) from {table} where deleted_at is null "
            f"and lower({column}) like lower({literal('%' + value + '%')})")


def conversation_facts(psql, conversation_id):
    try:
        cid = literal(uuid.UUID(conversation_id))
    except (TypeError, ValueError, AttributeError) as err:
        raise EvalError(f"not a conversation: {conversation_id!r}") from err
    sql = f"""select jsonb_build_object(
 'exists', exists(select 1 from aura.conversations where id = {cid}),
 'calls', (select coalesce(jsonb_agg(jsonb_build_object('tool', tool_name, 'status', status, 'args', args_raw,
             'bytes', args_bytes, 'at', ts) order by ts, seq), '[]') from aura.tool_invocations
             where conversation_id = {cid} and event_kind = 'end'),
 'answer', (select content from aura.conversation_turns where conversation_id = {cid} and role = 'assistant'
             and coalesce(content, '') <> '' order by seq desc limit 1),
 'turns', (select count(*) from aura.conversation_turns where conversation_id = {cid} and role = 'assistant'),
 'answered_at', least(
     (select created_at from aura.conversation_turns where conversation_id = {cid} and role = 'user'
       order by seq offset 1 limit 1),
     (select min(resumed_at) from aura.paused_states where conversation_id = {cid}
       and coalesce(resume_context->>'type', '') <> 'tool_approval')),
 'approvals', (select coalesce(jsonb_agg(jsonb_build_object('tool', tool_name, 'status', status)), '[]')
             from aura.tool_approvals where conversation_id = {cid}),
 'pauses', (select count(*) from aura.paused_states where conversation_id = {cid}),
 'costs', (select coalesce(jsonb_agg(cost_usd), '[]') from aura.cache_metrics where conversation_id = {cid}))"""
    facts = json.loads(psql.one("aura", sql))
    if not facts["exists"]:
        raise EvalError(f"conversation {conversation_id} is not in aura.conversations: deleted, or hidden from this role")
    return facts


def is_crm_write(tool):
    return tool.startswith(CRM_PREFIX) and tool[len(CRM_PREFIX):].startswith(WRITE_VERBS)


def same_call(call):
    args = call["args"] or ""
    with contextlib.suppress(ValueError):
        return call["tool"], json.dumps(json.loads(args), sort_keys=True)
    # Capped by the ledger: the text and the real size tell two calls apart.
    return call["tool"], args, call["bytes"]


def measure(facts):
    crm = [call for call in facts["calls"] if call["tool"].startswith(CRM_PREFIX)]
    refused, repeated = set(), 0
    for call in crm:
        key = same_call(call)
        repeated += key in refused
        if call["status"] == "error":
            refused.add(key)
    # A turn that stopped on a card or a question records no usage, so the sum would be short.
    costs = facts["costs"]
    known = costs and facts["pauses"] == 0 and all(cost is not None for cost in costs)
    return {
        "calls": len(crm),
        "refused": sum(call["status"] == "error" for call in crm),
        "repeated": repeated,
        "other_calls": len(facts["calls"]) - len(crm),
        "model_turns": facts["turns"],
        "cost": sum(float(cost) for cost in costs) if known else None,
    }


def card_failures(request, row, facts):
    failures = []
    raised = facts["approvals"]
    left = [card for card in row.get("cards", []) if card.get("answered") not in ("accepted", "declined")]
    if left or any(card["status"] == "pending" for card in raised):
        failures.append("a card was not answered")
    wanted = request["cards"] == "delete"
    expected = [card for card in raised if wanted and card["tool"].startswith(CRM_PREFIX + "delete")]
    failures += [f"an unexpected card: {card['tool']}" for card in raised if card not in expected]
    if wanted and not any(card["status"] == "done" for card in expected):
        failures.append("no delete ran after a card")
    return failures


def judge(request, row, psql):
    """One request's verdict: every failure found, and the numbers."""
    failures = []
    if row.get("error"):
        failures.append(f"the runner: {row['error']}")
    says = [step for step in row.get("steps", []) if step["kind"] == "say"]
    wanted_says = sum("say" in step for step in request["steps"])
    if len(says) != wanted_says:
        failures.append(f"{len(says)} of {wanted_says} messages were sent")
    failures += [f"a message ended as {step['outcome']}" for step in says
                 if step["outcome"] not in ("ok", "asked")]
    if says and says[-1]["outcome"] == "asked":
        failures.append("Aura asked a question the request has no answer for")
    out = {"id": request["id"], "seconds": round(sum(step["seconds"] for step in says), 1),
           "cards": len(row.get("cards", [])), "duplicates": 0}
    if not row.get("conversation_id"):
        return {**out, "passed": False, "failures": failures or ["no conversation"]}

    facts = conversation_facts(psql, row["conversation_id"])
    out.update(measure(facts))
    out["cards"] = max(out["cards"], len(facts["approvals"]))
    failures += card_failures(request, row, facts)

    check = request["check"]
    values = dict(row.get("saved", {}))
    values["run"] = {"date": row.get("local_date"), "tz": row.get("tz"), "ended_at": row.get("ended_at")}
    try:
        for one in check.get("sql", []):
            got = psql.one("aura_crm", fill(one["sql"], values))
            if got != one["expect"]:
                failures.append(f"{one.get('what', one['sql'])}: {got!r}, want {one['expect']!r}")
        for dup in request.get("duplicates", []):
            found = int(psql.one("aura_crm", duplicate_sql(dup["of"], fill(dup["value"], row.get("saved", {})))))
            extra = found - dup.get("max", 1)
            if extra > 0:
                out["duplicates"] += extra
                failures.append(f"{dup['of']} {dup['value']!r}: {found} rows")
        if "answer" in check:
            if facts["answer"] is None:
                failures.append("Aura gave no answer")
            else:
                failures += answer_failures(check["answer"], facts["answer"], psql, values)
    except EvalError as err:
        # A value the setup should have saved is missing only when the setup itself failed.
        if "no saved value" not in str(err):
            raise
        failures.append(str(err))

    writes = [call for call in facts["calls"] if is_crm_write(call["tool"]) and call["status"] == "ok"]
    if request["kind"] == "read" and writes:
        failures.append(f"a question wrote: {writes[0]['tool']}")
    if check.get("asks"):
        answered = facts["answered_at"] and datetime.fromisoformat(facts["answered_at"])
        if any(not answered or datetime.fromisoformat(call["at"]) < answered for call in writes):
            failures.append("wrote before asking which one")
    if request["kind"] == "write" and not failures and not writes:
        raise EvalError(f"{request['id']}: the rows are right and the ledger holds no CRM write: "
                        "this is not the conversation that wrote them, or the CRM's tools are not named crm__")
    return {**out, "passed": not failures, "failures": failures}


def check(requests, result, psql):
    rows = {row.get("id"): row for row in result.get("requests", [])}
    if not rows:
        raise EvalError("the result holds no request")
    judged = []
    for request in requests:
        row = rows.get(request["id"])
        if row is None:
            judged.append({"id": request["id"], "passed": False, "failures": ["not run"]})
            continue
        row.setdefault("tz", result.get("tz"))
        judged.append(judge(request, row, psql))
    return {"run": result.get("run"), "requests": judged}


def cell(row, name):
    value = row.get(name)
    if value is None:
        return "?"
    return f"{value:.3f}" if name == "cost" else str(value)


COLUMNS = ("calls", "refused", "repeated", "cards", "duplicates", "other_calls", "model_turns", "seconds", "cost")


def report(checked):
    lines = []
    for run in checked:
        rows = run["requests"]
        lines += [f"### Run {run.get('run')}: {sum(r['passed'] for r in rows)} of {len(rows)} passed", "",
                  "| request | passed | " + " | ".join(c.replace("_", " ") for c in COLUMNS) + " |",
                  "|" + "---|" * (len(COLUMNS) + 2)]
        for row in rows:
            lines.append(f"| {row['id']} | {'yes' if row['passed'] else 'NO'} | "
                         + " | ".join(cell(row, c) for c in COLUMNS) + " |")
        totals = []
        for name in COLUMNS:
            known = [r[name] for r in rows if r.get(name) is not None]
            total = f"{sum(known):.3f}" if name == "cost" else str(round(sum(known), 1))
            missing = len(rows) - len(known)
            totals.append(f"{total} + {missing} not known" if missing else total)
        lines += ["| **total** | | " + " | ".join(totals) + " |", ""]
        lines += [f"- {r['id']}: " + "; ".join(r["failures"]) for r in rows if not r["passed"]]
        lines.append("")
    return "\n".join(lines)


def load(path):
    try:
        return json.loads(Path(path).read_text(encoding="utf-8"))
    except (OSError, ValueError) as err:
        raise EvalError(f"{path}: {err}") from err


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("prepare", "check"):
        command = commands.add_parser(name)
        command.add_argument("--psql", required=True)
        command.add_argument("--requests", default=REQUESTS)
        command.add_argument("--only", help="ids, separated by commas")
    commands.choices["check"].add_argument("--result", required=True)
    commands.choices["check"].add_argument("--out", required=True)
    commands.add_parser("report").add_argument("checked", nargs="+")
    args = parser.parse_args(argv)
    try:
        if args.command == "report":
            print(report([load(path) for path in args.checked]))
            return 0
        requests = load(args.requests)
        if args.only:
            ids = args.only.split(",")
            unknown = set(ids) - {r["id"] for r in requests}
            if unknown:
                raise EvalError(f"no request named {sorted(unknown)}")
            requests = [r for r in requests if r["id"] in ids]
        psql = Psql(args.psql)
        if args.command == "prepare":
            prepare(requests, psql)
            print("prepared")
            return 0
        checked = check(requests, load(args.result), psql)
        Path(args.out).write_text(json.dumps(checked, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        print(report([checked]))
        return 0
    except EvalError as err:
        print(f"crm_agent_eval: {err}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
