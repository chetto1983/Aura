package tools

import "errors"

// UnconfirmedError is the failure of a call that may have acted all the same: a message whose send
// nothing confirmed, or a write stopped while it ran. It reads as its cause and then as what to do
// about it, wherever the model meets it: in its turn, or from tool_poll.
type UnconfirmedError struct {
	Err error
	// Message is a call that sends one.
	Message bool
}

// UnconfirmedMessage is what the model reads of a message that may have gone out.
const UnconfirmedMessage = "Aura cannot tell whether this message went out. Do not send it again: tell the person, who can check. " +
	"Aura refuses another send to the same recipient until the person you work for writes again."

const unconfirmedCall = "It was stopped while it ran and may have acted. Check its effect before calling it again."

func (e *UnconfirmedError) Error() string {
	if e.Message {
		return e.Err.Error() + "\n" + UnconfirmedMessage
	}
	return e.Err.Error() + "\n" + unconfirmedCall
}

func (e *UnconfirmedError) Unwrap() error { return e.Err }

// IsUnconfirmed reports a failure that may have acted.
func IsUnconfirmed(err error) bool {
	_, ok := errors.AsType[*UnconfirmedError](err)
	return ok
}
