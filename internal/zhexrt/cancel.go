package zhexrt

import "sync"

// Cancel is the cooperative cancellation state shared by the interpreter and
// compiled native programs. The first signal marks a cancellation pending and
// closes the current wait channel so an active blocking host call wakes; the
// blocking word consumes the pending flag and arms a fresh channel so a catch
// handler can clean up and a later turn can be cancelled again. A second
// signal while the flag is still pending requests a force-exit.
type Cancel struct {
	mu      sync.Mutex
	pending bool
	wait    chan struct{}
}

// NewCancel returns a ready cancellation state with an open wait channel.
func NewCancel() *Cancel {
	return &Cancel{wait: make(chan struct{})}
}

// Signal records a cancellation. The first signal while none is pending marks
// it pending, closes the current wait channel, and reports force=false. A
// signal while one is already pending reports force=true.
func (c *Cancel) Signal() (force bool) {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending {
		return true
	}
	c.pending = true
	close(c.wait)
	return false
}

// Pending reports whether a cancellation is waiting to be consumed.
func (c *Cancel) Pending() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pending
}

// Consume clears a pending cancellation and arms a fresh wait channel. It
// reports whether a pending cancellation was consumed; when nothing is
// pending it is a no-op and the current channel stays in place.
func (c *Cancel) Consume() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.pending {
		return false
	}
	c.pending = false
	c.wait = make(chan struct{})
	return true
}

// Wait returns the channel closed when the current cancellation becomes
// pending. Consume replaces it with a fresh open channel.
func (c *Cancel) Wait() <-chan struct{} {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wait
}

// activeCancel is the cancellation state installed by Run for compiled native
// programs (and by tests). Library embedders leave it nil, keeping ReadLine's
// original blocking path with no pump goroutine.
var activeCancel *Cancel

// CodeCancelled is the cataloged diagnostic code for an interrupted
// blocking host operation.
const CodeCancelled = "cancelled"

// CancelledError builds the cataloged cancelled diagnostic for the
// interrupted operation.
func CancelledError(pos Pos, operation string) *Error {
	return &Error{
		Pos:       pos,
		Code:      CodeCancelled,
		Operation: operation,
		Message:   operation + " was cancelled",
	}
}

// CancelledResult wraps CancelledError in a failed Result.
func CancelledResult[T any](pos Pos, operation string) Result[T] {
	return Result[T]{Err: CancelledError(pos, operation)}
}

// CancelChan returns the active cancellation wait channel, or nil when no
// cancellation state is installed.
func CancelChan() <-chan struct{} {
	if activeCancel == nil {
		return nil
	}
	return activeCancel.Wait()
}

// ConsumeCancelledError consumes the active cancellation, if any, and returns
// the cancelled diagnostic for operation. Reusable cancellation seams call
// this when their wait wakes.
func ConsumeCancelledError(pos Pos, operation string) *Error {
	if activeCancel != nil {
		activeCancel.Consume()
	}
	return CancelledError(pos, operation)
}

// ConsumeCancelledResult is ConsumeCancelledError wrapped in a failed Result.
func ConsumeCancelledResult[T any](pos Pos, operation string) Result[T] {
	return Result[T]{Err: ConsumeCancelledError(pos, operation)}
}
