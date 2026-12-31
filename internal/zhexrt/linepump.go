package zhexrt

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
)

// ErrPumpClosed is returned by ReadLine when the pump has been closed.
var ErrPumpClosed = errors.New("zhexrt: line pump closed")

// ErrInputCancelled is returned by synchronous terminal readers (such as the
// interactive REPL editor in raw mode) when the user cancels a read-line
// prompt with Ctrl-C.
var ErrInputCancelled = errors.New("zhexrt: input cancelled")

type pumpResult struct {
	line string
	data []byte
	b    byte
	ok   bool
	err  error
}

type pumpRequest struct {
	ch        chan pumpResult
	abandoned bool // protected by LinePump.mu
	isByte    bool
	isAll     bool
	deadline  time.Time // byte requests only
}

// LinePump is the sole reader of one input stream. Each ReadLine hands the
// worker a request and selects between its result and the cancellation wait
// channel; an abandoned read is never raced by a second reader. Bytes read
// ahead of a request stay in the pump's stream buffer, so an abandoned
// read-line's line — or a raw key read's bytes — is delivered to the next
// live request in stream order.
//
// A pump built over the pollable standard input (NewStdinLinePump) waits for
// the descriptor between reads, so an abandoned cancelled read-line returns
// to idle instead of blocking inside a line read; a pump over a synthetic
// reader keeps the blocking ReadString path.
type LinePump struct {
	reader    *bufio.Reader
	fd        int // pollable descriptor, or -1 for blocking reads
	mu        sync.Mutex
	queue     []*pumpRequest
	serving   *pumpRequest // request currently being served by worker, nil when idle
	buf       []byte
	scanned   int // prefix of buf known to hold no LF; reset when its front moves
	readErr   error
	scratch   []byte // worker-owned reusable read buffer
	wake      chan struct{}
	startOnce sync.Once
	closeOnce sync.Once
	closeCh   chan struct{}
	done      chan struct{}
}

// NewLinePump wraps r as a single-reader line pump. An already buffered
// reader is shared directly so no input is prefetched away from its owner.
func NewLinePump(r io.Reader) *LinePump { return newLinePump(r, -1) }

// NewStdinLinePump wraps the shared standard-input reader with poll-driven
// reads, so an abandoned read-line and a raw key read share one owner.
func NewStdinLinePump(r io.Reader) *LinePump { return newLinePump(r, terminalStdinFD) }

func newLinePump(r io.Reader, fd int) *LinePump {
	reader, ok := r.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(r)
	}
	if fd >= 0 && !stdinPollSupported() {
		fd = -1
	}
	return &LinePump{
		reader:  reader,
		fd:      fd,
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
	// Fast path: when no earlier live request is queued or in flight, serve a
	// buffered line (or sticky terminal error) directly on the caller goroutine
	// with zero channel/request allocations and zero goroutine switches.
	p.mu.Lock()
	if len(p.queue) == 0 && (p.serving == nil || p.serving.abandoned) {
		if res, done := p.serveLineLocked(); done {
			p.mu.Unlock()
			return res.line, res.err, false
		}
	}
	p.mu.Unlock()
	p.startOnce.Do(func() { go p.run() })
	req := &pumpRequest{ch: make(chan pumpResult, 1)}
	p.enqueue(req)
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

// ReadAll reads all remaining bytes through the pump, including any bytes
// buffered ahead of the request. A pending cancellation returns cancelled=true
// without issuing a read; while waiting, the cancellation's wait channel is
// selected against the read and an abandoned read's bytes are retained for the
// next live request. ReadAll does not consume the cancellation.
func (p *LinePump) ReadAll(cancel *Cancel) (data []byte, err error, cancelled bool) {
	select {
	case <-p.closeCh:
		return nil, ErrPumpClosed, false
	default:
	}
	if cancel != nil && cancel.Pending() {
		return nil, nil, true
	}
	p.startOnce.Do(func() { go p.run() })
	req := &pumpRequest{ch: make(chan pumpResult, 1), isAll: true}
	p.enqueue(req)
	var wait <-chan struct{}
	if cancel != nil {
		wait = cancel.Wait()
	}
	select {
	case res := <-req.ch:
		return res.data, res.err, false
	case <-wait:
		p.abandon(req)
		return nil, nil, true
	case <-p.closeCh:
		p.abandon(req)
		return nil, ErrPumpClosed, false
	}
}

// ReadByteTimeout waits up to timeout for one byte from the stream. ok=false
// reports the timeout with no byte ready; a closed pump reports
// ErrPumpClosed.
func (p *LinePump) ReadByteTimeout(timeout time.Duration) (byte, bool, error) {
	select {
	case <-p.closeCh:
		return 0, false, ErrPumpClosed
	default:
	}
	p.startOnce.Do(func() { go p.run() })
	req := &pumpRequest{ch: make(chan pumpResult, 1), isByte: true, deadline: time.Now().Add(timeout)}
	p.enqueue(req)
	select {
	case res := <-req.ch:
		return res.b, res.ok, res.err
	case <-p.closeCh:
		p.abandon(req)
		return 0, false, ErrPumpClosed
	}
}

func (p *LinePump) enqueue(req *pumpRequest) {
	p.mu.Lock()
	p.queue = append(p.queue, req)
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// abandon marks a request abandoned. Holding p.mu across marking and draining
// req.ch prevents a race with deliver; any already-delivered result is put
// back at the front of the stream buffer so stream order is preserved.
func (p *LinePump) abandon(req *pumpRequest) {
	p.mu.Lock()
	req.abandoned = true
	select {
	case res := <-req.ch:
		p.requeueLocked(req, res)
	default:
	}
	p.mu.Unlock()
}

// requeueLocked prepends a delivered result's bytes to the stream buffer.
func (p *LinePump) requeueLocked(req *pumpRequest, res pumpResult) {
	p.scanned = 0
	if req.isAll {
		if len(res.data) > 0 {
			p.buf = append(append([]byte{}, res.data...), p.buf...)
		}
		if res.err != nil {
			p.readErr = res.err
		}
		return
	}
	if req.isByte {
		if res.ok {
			p.buf = append([]byte{res.b}, p.buf...)
		}
		return
	}
	if res.line != "" {
		p.buf = append([]byte(res.line), p.buf...)
	}
	if res.err != nil && !strings.HasSuffix(res.line, "\n") {
		p.readErr = res.err
	}
}

// deliver hands a result to a live request, or returns it to the stream
// buffer when the request was abandoned while its read was in flight.
func (p *LinePump) deliver(req *pumpRequest, res pumpResult) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req.abandoned {
		p.requeueLocked(req, res)
		return
	}
	req.ch <- res
}

// pumpPollSlice bounds each idle wait of a polling pump so Close and an
// abandoned read are observed promptly.
const pumpPollSlice = 50 * time.Millisecond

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
			var req *pumpRequest
			for len(p.queue) > 0 {
				cand := p.queue[0]
				p.queue[0] = nil
				p.queue = p.queue[1:]
				if !cand.abandoned {
					req = cand
					break
				}
			}
			if len(p.queue) == 0 {
				p.queue = nil
			}
			p.serving = req
			p.mu.Unlock()
			if req == nil {
				break
			}
			p.serve(req)
			p.mu.Lock()
			p.serving = nil
			p.mu.Unlock()
		}
	}
}

// serve drives one request until it is satisfied, abandoned, or closed.
func (p *LinePump) serve(req *pumpRequest) {
	for {
		select {
		case <-p.closeCh:
			return
		default:
		}
		p.mu.Lock()
		if req.abandoned {
			p.mu.Unlock()
			return
		}
		if res, done := p.serveLocked(req); done {
			p.mu.Unlock()
			p.deliver(req, res)
			return
		}
		if p.fd < 0 {
			if req.isByte {
				p.mu.Unlock()
				p.deliver(req, pumpResult{ok: false})
				return
			}
			if req.isAll {
				prefix := append([]byte(nil), p.buf...)
				p.buf = nil
				p.scanned = 0
				p.mu.Unlock()
				rest, err := io.ReadAll(p.reader)
				p.deliver(req, pumpResult{data: append(prefix, rest...), err: err})
				return
			}
			prefix := append([]byte(nil), p.buf...)
			p.buf = nil
			p.scanned = 0
			p.mu.Unlock()
			line, err := p.reader.ReadString('\n')
			if len(prefix) > 0 {
				line = string(prefix) + line
			}
			p.deliver(req, pumpResult{line: line, err: err})
			return
		}
		p.mu.Unlock()
		timeout := pumpPollSlice
		if req.isByte {
			remaining := time.Until(req.deadline)
			if remaining < 0 {
				remaining = 0
			}
			if remaining < timeout {
				timeout = remaining
			}
		}
		if p.reader.Buffered() > 0 || waitReadable(p.fd, timeout) {
			p.readMore()
		}
	}
}

// serveLocked reports whether the stream buffer can satisfy req now.
func (p *LinePump) serveLocked(req *pumpRequest) (pumpResult, bool) {
	if req.isAll {
		if p.readErr != nil {
			data := append([]byte(nil), p.buf...)
			p.buf = nil
			p.scanned = 0
			err := p.readErr
			if errors.Is(err, io.EOF) {
				err = nil
			}
			return pumpResult{data: data, err: err}, true
		}
		return pumpResult{}, false
	}
	if req.isByte {
		if len(p.buf) > 0 {
			b := p.buf[0]
			if len(p.buf) == 1 {
				p.buf = nil
			} else {
				p.buf = p.buf[1:]
			}
			p.scanned = 0
			return pumpResult{b: b, ok: true}, true
		}
		if p.readErr != nil {
			return pumpResult{err: p.readErr}, true
		}
		if !time.Now().Before(req.deadline) {
			return pumpResult{ok: false}, true
		}
		return pumpResult{}, false
	}
	return p.serveLineLocked()
}

// serveLineLocked satisfies a line request from p.buf (or p.readErr) under p.mu.
func (p *LinePump) serveLineLocked() (pumpResult, bool) {
	if i := bytes.IndexByte(p.buf[p.scanned:], '\n'); i >= 0 {
		end := p.scanned + i + 1
		line := string(p.buf[:end])
		if end == len(p.buf) {
			p.buf = nil
		} else {
			p.buf = p.buf[end:]
		}
		p.scanned = 0
		return pumpResult{line: line}, true
	}
	p.scanned = len(p.buf)
	if p.readErr != nil {
		line := string(p.buf)
		p.buf = nil
		p.scanned = 0
		return pumpResult{line: line, err: p.readErr}, true
	}
	return pumpResult{}, false
}

const pumpReadChunk = 32 * 1024

// readMore reads one chunk from the shared reader into the stream buffer,
// reusing the worker's persistent 32 KiB scratch buffer.
func (p *LinePump) readMore() {
	if p.scratch == nil {
		p.scratch = make([]byte, pumpReadChunk)
	}
	n, err := p.reader.Read(p.scratch)
	p.mu.Lock()
	if n > 0 {
		p.buf = append(p.buf, p.scratch[:n]...)
	}
	if err != nil {
		p.readErr = err
	}
	p.mu.Unlock()
}
