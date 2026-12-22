package zhexrt

import (
	"bufio"
	"io"
	"sync"
)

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
// abandoned read eventually completes, its line is kept in a one-line pending
// slot and delivered to the next live request, so no input is lost across
// turns.
type LinePump struct {
	reader     *bufio.Reader
	mu         sync.Mutex
	queue      []*lineRequest
	wake       chan struct{}
	pending    lineResult
	hasPending bool
	startOnce  sync.Once
}

// NewLinePump wraps r as a single-reader line pump. An already buffered reader
// is shared directly so no input is prefetched away from its owner.
func NewLinePump(r io.Reader) *LinePump {
	reader, ok := r.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(r)
	}
	return &LinePump{reader: reader, wake: make(chan struct{}, 1)}
}

// ReadLine reads one line through the pump. A pending cancellation returns
// cancelled=true without issuing a read. While waiting, the cancellation's
// wait channel is selected against the read; an abandoned read's eventual line
// is retained for the next live request. ReadLine does not consume the
// cancellation — the caller consumes it when building the Result error.
func (p *LinePump) ReadLine(cancel *Cancel) (line string, err error, cancelled bool) {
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
	}
}

// abandon marks a request abandoned. If its result already reached the
// buffered result channel, that result moves to the pending slot so the next
// live request receives it; otherwise the worker will retain it when its read
// completes.
func (p *LinePump) abandon(req *lineRequest) {
	p.mu.Lock()
	req.abandoned = true
	p.mu.Unlock()
	select {
	case res := <-req.ch:
		p.mu.Lock()
		if !p.hasPending {
			p.pending = res
			p.hasPending = true
		}
		p.mu.Unlock()
	default:
	}
}

func (p *LinePump) run() {
	for {
		<-p.wake
		for {
			p.mu.Lock()
			if len(p.queue) == 0 {
				p.mu.Unlock()
				break
			}
			req := p.queue[0]
			p.queue = p.queue[1:]
			abandoned := req.abandoned
			hasPending := p.hasPending
			var pending lineResult
			if hasPending {
				pending = p.pending
				p.pending = lineResult{}
				p.hasPending = false
			}
			p.mu.Unlock()
			if abandoned {
				if hasPending {
					p.mu.Lock()
					if !p.hasPending {
						p.pending = pending
						p.hasPending = true
					}
					p.mu.Unlock()
				}
				continue
			}
			if hasPending {
				p.deliver(req, pending)
				continue
			}
			line, err := p.reader.ReadString('\n')
			p.deliver(req, lineResult{line: line, err: err})
		}
	}
}

// deliver hands a result to a live request, or keeps it in the pending slot
// when the request was abandoned while its read was in flight.
func (p *LinePump) deliver(req *lineRequest, res lineResult) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req.abandoned {
		if !p.hasPending {
			p.pending = res
			p.hasPending = true
		}
		return
	}
	req.ch <- res
}
