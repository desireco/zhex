package zhexrt

import (
	"bufio"
	"errors"
	"io"
	"sync"
)

// ErrPumpClosed is returned by ReadLine when the pump has been closed.
var ErrPumpClosed = errors.New("zhexrt: line pump closed")

// ErrInputCancelled is returned by synchronous terminal readers (such as the
// interactive REPL editor in raw mode) when the user cancels a read-line
// prompt with Ctrl-C.
var ErrInputCancelled = errors.New("zhexrt: input cancelled")

type lineResult struct {
	line string
	err  error
}

type lineRequest struct {
	ch        chan lineResult
	abandoned bool // protected by LinePump.mu
}

// LinePump is the sole reader of one input stream. Each ReadLine hands the
// worker a request and selects between its result and the cancellation wait
// channel; an abandoned read is never raced by a second reader. When an
// abandoned read eventually completes, its line is kept in FIFO order and
// delivered to the next live request, so no input is lost across turns.
type LinePump struct {
	reader    *bufio.Reader
	mu        sync.Mutex
	queue     []*lineRequest
	wake      chan struct{}
	pending   []lineResult
	startOnce sync.Once
	closeOnce sync.Once
	closeCh   chan struct{}
	done      chan struct{}
}

// NewLinePump wraps r as a single-reader line pump. An already buffered reader
// is shared directly so no input is prefetched away from its owner.
func NewLinePump(r io.Reader) *LinePump {
	reader, ok := r.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(r)
	}
	return &LinePump{
		reader:  reader,
		wake:    make(chan struct{}, 1),
		closeCh: make(chan struct{}),
		done:    make(chan struct{}),
	}
}

// Close stops the pump's worker once it is idle or its in-flight read
// finishes. It is idempotent and never blocks; a read already in flight keeps
// the worker until that read completes, so callers that need prompt cleanup
// close the input stream as well.
func (p *LinePump) Close() {
	p.closeOnce.Do(func() { close(p.closeCh) })
}

// ReadLine reads one line through the pump. A pending cancellation returns
// cancelled=true without issuing a read. While waiting, the cancellation's
// wait channel is selected against the read; an abandoned read's eventual line
// is retained for the next live request. ReadLine does not consume the
// cancellation — the caller consumes it when building the Result error.
func (p *LinePump) ReadLine(cancel *Cancel) (line string, err error, cancelled bool) {
	select {
	case <-p.closeCh:
		return "", ErrPumpClosed, false
	default:
	}
	if cancel != nil && cancel.Pending() {
		return "", nil, true
	}
	p.startOnce.Do(func() { go p.run() })
	req := &lineRequest{ch: make(chan lineResult, 1)}
	p.mu.Lock()
	p.queue = append(p.queue, req)
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
	var wait <-chan struct{}
	if cancel != nil {
		wait = cancel.Wait()
	}
	select {
	case res := <-req.ch:
		return res.line, res.err, false
	case <-wait:
		p.abandon(req)
		return "", nil, true
	case <-p.closeCh:
		p.abandon(req)
		return "", ErrPumpClosed, false
	}
}

// abandon marks a request abandoned. Holding p.mu across marking and draining
// req.ch prevents a race with deliver; any already-delivered result is
// prepended to the FIFO pending queue so stream order is preserved.
func (p *LinePump) abandon(req *lineRequest) {
	p.mu.Lock()
	req.abandoned = true
	select {
	case res := <-req.ch:
		p.pending = append([]lineResult{res}, p.pending...)
	default:
	}
	p.mu.Unlock()
}

func (p *LinePump) run() {
	defer close(p.done)
	for {
		select {
		case <-p.closeCh:
			return
		case <-p.wake:
		}
		for {
			select {
			case <-p.closeCh:
				return
			default:
			}
			p.mu.Lock()
			var req *lineRequest
			for len(p.queue) > 0 {
				cand := p.queue[0]
				p.queue = p.queue[1:]
				if !cand.abandoned {
					req = cand
					break
				}
			}
			if req == nil {
				p.mu.Unlock()
				break
			}
			if len(p.pending) > 0 {
				res := p.pending[0]
				p.pending = p.pending[1:]
				req.ch <- res
				p.mu.Unlock()
				continue
			}
			p.mu.Unlock()
			line, err := p.reader.ReadString('\n')
			p.deliver(req, lineResult{line: line, err: err})
		}
	}
}

// deliver hands a result to a live request, or appends it to the pending queue
// when the request was abandoned while its read was in flight.
func (p *LinePump) deliver(req *lineRequest, res lineResult) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req.abandoned {
		p.pending = append(p.pending, res)
		return
	}
	req.ch <- res
}
