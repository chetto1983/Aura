package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestTheCleaningRunsAfterAMinuteAndThenEveryHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var said bytes.Buffer
		answers := []struct {
			removed int
			err     error
		}{{3, nil}, {0, nil}, {0, errors.New("the bucket is away")}, {2, errors.New("then it went")}}
		var ran []time.Duration
		began := time.Now()
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			cleanEvery(ctx, slog.New(slog.NewTextHandler(&said, nil)), func(context.Context) (int, error) {
				answer := answers[len(ran)%len(answers)]
				ran = append(ran, time.Since(began))
				return answer.removed, answer.err
			})
		}()
		time.Sleep(3*time.Hour + 2*time.Minute)
		stop()
		<-done
		want := []time.Duration{time.Minute, time.Hour + time.Minute, 2*time.Hour + time.Minute, 3*time.Hour + time.Minute}
		if len(ran) != len(want) || ran[0] != want[0] || ran[1] != want[1] || ran[2] != want[2] || ran[3] != want[3] {
			t.Errorf("ran after %v, want %v", ran, want)
		}
		log := said.String()
		if strings.Count(log, "level=INFO") != 2 || !strings.Contains(log, "files=3") || !strings.Contains(log, "files=2") ||
			strings.Count(log, "level=WARN") != 2 {
			t.Errorf("the log:\n%s", log)
		}
	})
}

func TestAStopCutsACleaningUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var said bytes.Buffer
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			cleanEvery(ctx, slog.New(slog.NewTextHandler(&said, nil)), func(ctx context.Context) (int, error) {
				<-ctx.Done()
				return 0, ctx.Err()
			})
		}()
		time.Sleep(2 * time.Minute)
		stop()
		<-done
		if said.Len() != 0 {
			t.Errorf("a stop is logged: %s", said.String())
		}
	})
}
