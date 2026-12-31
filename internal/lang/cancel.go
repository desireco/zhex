package lang

import (
	"errors"
	"io"

	"zhex/internal/zhexrt"
)

// pumpSlot holds the session's shared line pump lazily: a runtime with a nil
// cancel never creates one, keeping the ordinary blocking read-line path
// untouched. A slot pointer shared by a Session and nested Enters guarantees
// one reader owns the input stream.
type pumpSlot struct {
	pump *zhexrt.LinePump
}

// ensurePump returns the runtime's single-reader pump, creating it on first
// interruptible read-line use.
func (r *runtime) ensurePump() *zhexrt.LinePump {
	if r.pump == nil {
		r.pump = &pumpSlot{}
	}
	if r.pump.pump == nil {
		// The process's own stdin gets the poll-driven pump so an abandoned
		// cancelled read-line returns to idle beside raw key reads; a
		// synthetic input keeps blocking reads.
		if r.inputIsStdin && zhexrt.StdinPollSupported() {
			r.pump.pump = zhexrt.NewStdinLinePump(r.input)
		} else {
			r.pump.pump = zhexrt.NewLinePump(r.input)
		}
	}
	return r.pump.pump
}

// currentPump returns the runtime's existing pump without creating one. A
// session that ever created a pump keeps routing reads through it even when
// cancellation is turned off, so one goroutine remains the sole reader.
func (r *runtime) currentPump() *zhexrt.LinePump {
	if r.pump == nil {
		return nil
	}
	return r.pump.pump
}

// readInput reads one raw line from the program's standard input, the one
// reader read-line and console.lines share. A pump carries the read once one
// exists or a cancellation is installed. cancelled reports a signal that
// arrived before or during the read, which the caller consumes.
func (r *runtime) readInput(wait *expression) (line string, err error, cancelled bool) {
	if r.heartbeat != nil {
		r.heartbeat.beginWait(wait)
		defer r.heartbeat.endWait()
	}
	pump := r.currentPump()
	if pump == nil && r.cancel != nil && !r.syncInput {
		pump = r.ensurePump()
	}
	if pump != nil {
		return pump.ReadLine(r.cancel)
	}
	line, err = r.input.ReadString('\n')
	return line, err, errors.Is(err, zhexrt.ErrInputCancelled)
}

// readAllInput reads all remaining standard input through the same reader
// read-line and console.lines share. A pump carries the read once one exists
// or a cancellation is installed. cancelled reports a signal that arrived
// before or during the read, which the caller consumes.
func (r *runtime) readAllInput(wait *expression) (data []byte, err error, cancelled bool) {
	if r.heartbeat != nil {
		r.heartbeat.beginWait(wait)
		defer r.heartbeat.endWait()
	}
	pump := r.currentPump()
	if pump == nil && r.cancel != nil && !r.syncInput {
		pump = r.ensurePump()
	}
	if pump != nil {
		return pump.ReadAll(r.cancel)
	}
	data, err = io.ReadAll(r.input)
	return data, err, errors.Is(err, zhexrt.ErrInputCancelled)
}

// cancelChan returns the active cancellation wait channel, or nil when no
// cancellation is installed (reusable by Wave 3 blocking host seams).
func (r *runtime) cancelChan() <-chan struct{} {
	if r.cancel == nil {
		return nil
	}
	return r.cancel.Wait()
}

// cancelledResult consumes the pending cancellation and builds the
// interpreter's Result error for the interrupted host word x.
func (r *runtime) cancelledResult(x *expression) value {
	if r.cancel != nil {
		r.cancel.Consume()
	}
	return value{result: &inputResult{err: fromRT(zhexrt.CancelledError(rtPos(x.pos), x.text))}}
}
