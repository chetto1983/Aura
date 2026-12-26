package ingestsupervisor

import (
	"testing"

	"go.uber.org/goleak"
)

// Every run's result goroutine and Run's listener must be gone when a test ends.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
