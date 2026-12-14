---
name: briefing-aura
description: "The operator's daily briefing: today's calendar, the board's overdue and due cards, the CRM tasks due today or overdue, and the unread mail that asks them for something, read live and written as one short message. Load this BEFORE the first read whenever the goal or the operator asks for the briefing, the day's summary, 'what is on today' or 'buongiorno, cosa ho oggi'. It carries the rules that make the briefing trustworthy: every line comes from a tool result of this run, nothing is changed, and a source that fails is named, never filled in."
metadata:
  short-description: Write the daily briefing from calendar, board, CRM tasks and unread mail
---

# The daily briefing

One message the operator reads in under a minute. It is read-only: you look, you never change
anything. Every item in it comes from a tool result of this run; what you did not read, you do
not write.

## Today

"Today" is the date in your clock hint (the current-time line), in that line's zone. Board due
dates are in UTC: convert each one to that zone before you compare it with today.

## The four reads

The tools are deferred: load them first with `tool_search`. Load `board` by name, and find the
others by asking for them in plain words: a tool that lists today's calendar events, a tool that
lists the unread mail in the inbox, and a tool that lists the CRM's tasks. Then make the four
reads in parallel, because none depends on another:

1. `board` with `{"action":"list"}`. Its first section lists what is due within 24 hours,
   overdue first; the columns follow.
2. Today's calendar events, from the start to the end of today in your clock's zone.
3. The unread mail in the inbox, the most recent twenty at most.
4. The CRM tasks assigned to the operator that are not done and are due before tomorrow, sorted
   by due date: `filter` `{"assigned_to_me": {"$eq": true}, "custom_fields": {"status":
   {"$not_in": ["Completata"]}, "due_date": {"$lt": "<tomorrow, YYYY-MM-DD>"}}}`, `sort`
   `due_date`. The done status is the workspace's own label; if the filter is refused, the error
   lists the valid ones.

When `tool_search` finds no mail or calendar tool, no mailbox is connected: skip reads 2 and 3
and say so in one line. When it finds no CRM tool, skip read 4 without a word. When a read fails, name it in one line ("calendar unavailable") and go
on with the others. Never retry a failed read more than once.

## What you write, in this order

Omit a section that has nothing in it. Never write an empty heading.

1. **The day**, at most three lines: how full it is and the one thing that matters most.
2. **Events**, in time order: start time, label, and an overlap named when two events overlap.
3. **Cards**: overdue first, then due today, then what sits in the `doing` column. Name a card by
   its label, never by its id. When the board says more cards are not shown, write that, and do
   not guess what they are.
4. **CRM tasks**: overdue first, then due today. One line each: title, due date when overdue,
   and the client it belongs to when the result names one.
5. **Unread mail**: the count, then at most five messages that ask the operator for something,
   judged from sender and subject only. One line each: sender, subject.

A quiet day is one line, for example "Nothing on the calendar, nothing due, no unread mail."
Keep the whole message under 1,500 characters: short lines, no tables, no ids.

Write in the operator's language: the language of the goal, or of the conversation that
scheduled you.

## Forbidden

- Any write: `board` add, update, move or delete; creating, changing or answering a calendar
  event; changing, moving or deleting mail; anything that marks mail read; creating, changing,
  completing or deleting anything in the CRM.
- Sending anything: no mail, no reply, no invitation.
- Opening a message or searching the mailbox: the briefing works from the list it read.
- Memory, the web, files: the briefing has four sources and no others.
- Scheduling: you are the scheduled run. Do not create, change or cancel a scheduled task.
- Inventing: an event, a card, a CRM task or a message you did not read in this run does not
  exist.
