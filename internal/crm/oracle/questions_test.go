//go:build crm_oracle

package oracle

import (
	"strings"
	"testing"
)

// outcome is what a question has to get, so that a question that was put wrong is not recorded as if
// Relaticle had answered it.
type outcome int

const (
	some    outcome = iota // an answer, and records in it if it is a list
	none                   // a list with nothing in it
	refused                // an error
)

func (o outcome) String() string { return [...]string{"some", "none", "refused"}[o] }

// question is one call, saved as answers/<folder>/<name>.json. A call is a tool's name, or
// `GET /api/v1/…`.
type question struct {
	folder, name, call string
	args               m
	by                 person
	want               outcome
	// fewerThan is how many records there are, when an answer with all of them says nothing; 0 when it may.
	fewerThan int
}

// questions gathers them. One that names nobody goes to the next of the five in turn.
type questions struct {
	d      *dataset
	folder string
	list   []question
}

func (q *questions) add(want outcome, name, call string, args m, by []person) {
	asker := askers[len(q.list)%len(askers)]
	if len(by) > 0 {
		asker = by[0]
	}
	if args == nil {
		args = m{}
	}
	q.list = append(q.list, question{folder: q.folder, name: name, call: call, args: args, by: asker, want: want})
}

func (q *questions) ask(name, call string, args m, by ...person) { q.add(some, name, call, args, by) }

func (q *questions) none(name, call string, args m, by ...person) { q.add(none, name, call, args, by) }

func (q *questions) refuse(name, call string, args m, by ...person) {
	q.add(refused, name, call, args, by)
}

func allQuestions(d *dataset) []question {
	q := &questions{d: d}
	for _, part := range []struct {
		folder string
		put    func()
	}{{"account", q.account}, {"records", q.records}, {"filters", q.filters}, {"filters", q.everyFilter}, {"overview", q.overview}} {
		q.folder = part.folder
		part.put()
	}
	return q.list
}

func (q *questions) account() {
	q.ask("administrator-in-rome", "who-ami-tool", nil, anna)
	q.ask("member-in-rome", "who-ami-tool", nil, bruno)
	q.ask("member-without-time-zone", "who-ami-tool", nil, carla)
	q.ask("administrator-in-the-far-east", "who-ami-tool", nil, dario)
	q.ask("argument-nobody-declared", "who-ami-tool", m{"verbose": true}, elena)
}

// outcomeOf reads what an answer turned out to be. An answer with no list in it is `some`.
func outcomeOf(answered reply) outcome {
	if answered.IsError {
		return refused
	}
	for _, list := range []string{"structuredContent.items", "structuredContent.results", "structuredContent.rows"} {
		if records, ok := at(answered.Answer, list).(l); ok && len(records) == 0 {
			return none
		}
	}
	return some
}

func (q question) put(t *testing.T, c *client) reply {
	t.Helper()
	if route, ok := strings.CutPrefix(q.call, "GET /api/v1/"); ok {
		return c.rest(t, q.by, "GET", route, nil)
	}
	return c.tool(t, q.by, q.call, q.args, nil)
}
