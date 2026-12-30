package display

// Status values of a swarm worker (mirror of swarm.Status*, report.go). Redeclared here because
// swarm imports internal/agent, which imports this package.
const (
	StatusOK             = "ok"
	StatusFailed         = "failed"
	StatusNeedsUserInput = "needs_user_input"
	StatusRunning        = "running"
	StatusStalled        = "stalled"
	StatusDeadLetter     = "dead_letter"
	StatusCanceled       = "canceled"
)
