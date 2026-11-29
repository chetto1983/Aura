package llm

import "context"

// streamBuffer is how many chunks a provider stream holds for a reader that is behind.
const streamBuffer = 16

// Pipe runs produce on its own goroutine and returns the channel it feeds. produce hands
// each chunk to emit, which returns ctx's error once ctx is done, and returns the error that
// ends the stream short of its finish reason, or nil once the finish reason went out. That
// error is the channel's last chunk, so a stream closes only after a finish reason or an
// error: the agent takes a clean close with text and no finish reason as a complete answer.
// emit may be called only from produce itself, before it returns: Pipe closes the channel
// once produce returns, and a send from another goroutine after that would panic.
func Pipe(ctx context.Context, produce func(emit func(Chunk) error) error) <-chan Chunk {
	out := make(chan Chunk, streamBuffer)
	go func() {
		defer close(out)
		emit := func(chunk Chunk) error {
			select {
			case out <- chunk:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err := produce(emit); err != nil {
			endWith(ctx, out, err)
		}
	}()
	return out
}

// endWith sends err as the stream's last chunk without waiting on a reader that stopped
// reading. The reader gets the first chance; once ctx is done, Pipe's goroutine, out's only
// sender, makes room by dropping the oldest unread chunk, which a failed stream's reader may
// not keep anyway. A send that finds the buffer full is followed by a receive that frees a
// slot or finds the reader already did, so the second send always succeeds.
func endWith(ctx context.Context, out chan Chunk, err error) {
	chunk := Chunk{Err: err}
	select {
	case out <- chunk:
		return
	case <-ctx.Done():
	}
	for {
		select {
		case out <- chunk:
			return
		default:
		}
		select {
		case <-out:
		default:
		}
	}
}
