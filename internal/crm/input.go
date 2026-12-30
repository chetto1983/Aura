package crm

import "errors"

// InputError is what the person or the agent can correct. Its text is Italian, the cockpit shows it
// to people. Anything that is not one is logged and answered without its text.
type InputError struct{ Text string }

func (e *InputError) Error() string { return e.Text }

// ErrNotFound means the workspace has no such record: it never had it, it was deleted, or the id is
// of another kind of record.
var ErrNotFound = errors.New("no such record")

// ErrNotAdmin means that only an administrator may do what was asked.
var ErrNotAdmin = errors.New("only an administrator may")
