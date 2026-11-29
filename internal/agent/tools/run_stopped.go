package tools

import "errors"

// RunStopped is how every surface names a run its caller stopped.
const RunStopped = "the run was stopped"

// ErrRunStopped answers a call that did not start because its run had ended: not a refusal and
// not a fault of the tool.
var ErrRunStopped = errors.New("not run: " + RunStopped)
