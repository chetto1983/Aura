package tools

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/chetto1983/aura/internal/approvaltext"
)

// call_files.go ties an approval to the files its call sends: the call names them by path, and what a
// path leads to can change while the card waits.

// FileBinder is a tool whose calls may send files they name by path. The host asks it when a call is
// parked, for its card, and again before the accepted call runs.
type FileBinder interface {
	// BindFiles reads the files the call names. An error refuses the call: one of them cannot be sent.
	BindFiles(ctx context.Context, raw json.RawMessage) (CallFiles, error)
	// ReadCallFile reads the n-th of them alone, for the card's picture, and waits for no send.
	ReadCallFile(ctx context.Context, raw json.RawMessage, n int) ([]byte, error)
}

// CallFiles is what a call's files were when they were read. Its zero value is a call that names none.
type CallFiles struct {
	Files []approvaltext.CardFile
	// Places is where each path stands in the arguments, as the keys and indexes that lead to it.
	Places [][]any
	// Binding tells these files, in these places, from any others.
	Binding string
}

// WrongFileError refuses a path for what it leads to, and not for a fault of the box.
type WrongFileError string

func (e WrongFileError) Error() string { return string(e) }

// ApprovedFilesError refuses an accepted call whose files are not known to be the approved ones.
// Nothing of the call was sent.
type ApprovedFilesError struct{ cause error }

func (e *ApprovedFilesError) Error() string {
	if e.cause == nil {
		return "the file changed after it was approved; nothing was sent. First write the person one plain sentence that says so, with no digests or byte counts. " +
			"Then, if the file as it is now should still go, make the call again in the same turn: its new card shows the file and asks, so do not ask in words"
	}
	return "the file could not be checked against the approved one; nothing was sent: " + e.cause.Error()
}

func (e *ApprovedFilesError) Unwrap() error { return e.cause }

// CheckApprovedFiles compares the files an accepted call names now with the ones its card showed:
// binding and err are what reading them gave. A call nobody accepted one by one has no card to compare
// with, and keeps err.
func CheckApprovedFiles(ctx context.Context, binding string, err error) error {
	call, accepted := ApprovedCallFor(ctx)
	if !accepted {
		return err
	}
	_, wrong := errors.AsType[WrongFileError](err)
	switch {
	case wrong, err == nil && call.Binding != binding:
		return &ApprovedFilesError{}
	case err != nil:
		return &ApprovedFilesError{cause: err}
	}
	return nil
}
