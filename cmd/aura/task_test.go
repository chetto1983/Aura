package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/cron"
)

// TestTaskScheduleRefusesAnAgentJob drives `aura task schedule --kind agent_job` in a
// subprocess under every schedule flag combination. Postgres points at a closed port: a
// refusal that reached the pool would exit as an infrastructure fault (71), so the usage
// exit also proves no row could have been written.
func TestTaskScheduleRefusesAnAgentJob(t *testing.T) {
	if args := os.Getenv("AURA_TEST_TASK_SCHEDULE_ARGS"); args != "" {
		runTask(append([]string{"schedule"}, strings.Split(args, "|")...))
		return
	}
	const refusal = "aura task schedule: kind=agent_job is scheduled from a conversation, where the operator approves its card\n"
	closed := "postgres://aura:x@127.0.0.1:1/aura?sslmode=disable&connect_timeout=1"
	for name, tc := range map[string]struct {
		args, stderr string
		exit         int
	}{
		"every":       {`--kind|agent_job|--every|60|--args|{"goal":"x"}`, refusal, exitUsage},
		"cron":        {`--kind|agent_job|--cron|30 9 * * 1-5|--args|{"goal":"x"}`, refusal, exitUsage},
		"at":          {`--kind|agent_job|--at|2099-01-01T09:00:00Z|--args|{"goal":"x"}`, refusal, exitUsage},
		"no schedule": {`--kind|agent_job|--args|{"goal":"x"}`, refusal, exitUsage},
		"bad notify":  {`--kind|agent_job|--every|60|--notify|pigeon`, refusal, exitUsage},
		// --max-steps went with the agent_job: a stale script stops at flag parsing (exit 2).
		"stale max-steps": {`--kind|agent_job|--every|60|--max-steps|5`, "flag provided but not defined: -max-steps\n", 2},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run", "^TestTaskScheduleRefusesAnAgentJob$") //nolint:gosec // re-exec self
			cmd.Env = append(os.Environ(), "AURA_TEST_TASK_SCHEDULE_ARGS="+tc.args,
				"AURA_DB_URL="+closed, "POSTGRES_HOST=127.0.0.1", "POSTGRES_PORT=1", "POSTGRES_PASSWORD=x")
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != tc.exit {
				t.Fatalf("exit = %v, want %d\nstderr: %s", err, tc.exit, stderr.String())
			}
			if !strings.HasPrefix(stderr.String(), tc.stderr) || stdout.String() != "" {
				t.Fatalf("stderr = %q, stdout = %q; want only %q", stderr.String(), stdout.String(), tc.stderr)
			}
			if tc.stderr == refusal && stderr.String() != refusal {
				t.Fatalf("stderr = %q, want exactly %q", stderr.String(), refusal)
			}
		})
	}
}

func TestTriadToSpecCron(t *testing.T) {
	kind, runAt := triadToSpec("30 9 * * 1-5", "", 0)
	if kind != "cron" {
		t.Errorf("schedule_kind = %q, want cron", kind)
	}
	if !runAt.IsZero() {
		t.Errorf("cron must not carry a run_at, got %v", runAt)
	}
}

func TestTriadToSpecAt(t *testing.T) {
	kind, runAt := triadToSpec("", "2030-01-01T09:30:00Z", 0)
	if kind != "at" {
		t.Errorf("schedule_kind = %q, want at", kind)
	}
	want := time.Date(2030, 1, 1, 9, 30, 0, 0, time.UTC)
	if !runAt.Equal(want) {
		t.Errorf("run_at = %v, want %v", runAt, want)
	}
}

func TestTriadToSpecEvery(t *testing.T) {
	kind, runAt := triadToSpec("", "", 15)
	if kind != "every" {
		t.Errorf("schedule_kind = %q, want every", kind)
	}
	if !runAt.IsZero() {
		t.Errorf("every must not carry a run_at, got %v", runAt)
	}
}

func TestPayloadOrEmptyDefault(t *testing.T) {
	if got := string(payloadOrEmpty("")); got != "{}" {
		t.Errorf("empty payload = %q, want {}", got)
	}
	if got := string(payloadOrEmpty(`{"text":"hi"}`)); got != `{"text":"hi"}` {
		t.Errorf("valid payload not passed through: %q", got)
	}
}

func TestDefaultSchedulerTZ(t *testing.T) {
	t.Setenv("AURA_SCHEDULER_TZ", "")
	if got := defaultSchedulerTZ(); got != "Europe/Rome" {
		t.Errorf("default tz = %q, want Europe/Rome", got)
	}
	t.Setenv("AURA_SCHEDULER_TZ", "UTC")
	if got := defaultSchedulerTZ(); got != "UTC" {
		t.Errorf("env tz = %q, want UTC", got)
	}
}

func TestNullableHelpers(t *testing.T) {
	if nullableText("") != nil {
		t.Error("empty string must be NULL")
	}
	if got := nullableText("x"); got == nil || *got != "x" {
		t.Error("non-empty string must round-trip")
	}
	if nullableInt(0) != nil || nullableInt(-1) != nil {
		t.Error("non-positive int must be NULL")
	}
	if got := nullableInt(5); got == nil || *got != 5 {
		t.Error("positive int must round-trip")
	}
	if nullableTime(time.Time{}) != nil {
		t.Error("zero time must be NULL")
	}
	now := time.Now()
	if got := nullableTime(now); got == nil || !got.Equal(now.UTC()) {
		t.Error("non-zero time must round-trip as UTC")
	}
}

func TestFmtTimePtr(t *testing.T) {
	if got := fmtTimePtr(nil); got != "—" {
		t.Errorf("nil time = %q, want em-dash", got)
	}
	zero := time.Time{}
	if got := fmtTimePtr(&zero); got != "—" {
		t.Errorf("zero time = %q, want em-dash", got)
	}
	at := time.Date(2030, 1, 1, 9, 30, 0, 0, time.UTC)
	if got := fmtTimePtr(&at); got != "2030-01-01T09:30:00Z" {
		t.Errorf("time = %q, want RFC-3339", got)
	}
}

// A resume the task's state refuses is the caller's usage, a consent pause included: only a
// re-approval lifts it, so the CLI says so and exits as for any other state miss.
func TestATaskStateMissIsAUsageExit(t *testing.T) {
	t.Parallel()
	for _, err := range []error{cron.ErrTaskNotFound, cron.ErrResumePastOneShot, cron.ErrResumeNeedsReapproval} {
		if got := exitCodeFor(fmt.Errorf("resume task x: %w", err)); got != exitUsage {
			t.Errorf("exitCodeFor(%v) = %d, want usage", err, got)
		}
	}
	if got := exitCodeFor(errors.New("connection refused")); got != exitInfra {
		t.Errorf("an infrastructure fault exits %d, want infra", got)
	}
}
