package db

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// listenRetry is how long Listen waits before it opens its connection again.
const listenRetry = 5 * time.Second

// Listen calls wake with the channel and payload of each notification on channels until ctx
// ends, and then returns ctx's error. A notification is a hint, not a delivery: while the
// connection is down the ones sent are lost, so every caller also polls, and listening, when
// set, is called each time the channels are listened to again, so the caller can poll at once.
// A dropped connection is opened again after listenRetry, and each change of failure is logged
// once.
func Listen(ctx context.Context, pool *pgxpool.Pool, channels []string, listening func(), wake func(channel, payload string)) error {
	var logged string
	for {
		err := listenOnce(ctx, pool, channels, wake, func() {
			logged = ""
			if listening != nil {
				listening()
			}
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err.Error() != logged {
			slog.Warn("notification listener dropped; polling until it is back", "channels", channels, "err", err)
			logged = err.Error()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(listenRetry):
		}
	}
}

func listenOnce(ctx context.Context, pool *pgxpool.Pool, channels []string, wake func(string, string), listening func()) error {
	pooled, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire listener connection: %w", err)
	}
	// A connection that has run LISTEN keeps it for its whole life, so it never goes back.
	conn := pooled.Hijack()
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), listenRetry)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	for _, channel := range channels {
		if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
			return fmt.Errorf("listen on %s: %w", channel, err)
		}
	}
	listening()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait for notifications: %w", err)
		}
		wake(n.Channel, n.Payload)
	}
}
