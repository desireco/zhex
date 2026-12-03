package lang

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// heartbeat emits periodic stderr progress lines while a program runs
// (docs/performance-plan.md Phase 6). It uses lock-free atomics over immutable
// checked expressions so active heartbeats allocate nothing per word call, and
// a nil *heartbeat keeps the default path untouched.
type heartbeat struct {
	out      io.Writer
	interval time.Duration
	start    time.Time
	calls    atomic.Uint64
	current  atomic.Pointer[expression]
	waiting  atomic.Pointer[expression]
	stopCh   chan struct{}
	doneCh   chan struct{}
}

func newHeartbeat(out io.Writer, interval time.Duration) *heartbeat {
	if out == nil || interval <= 0 {
		return nil
	}
	h := &heartbeat{
		out:      out,
		interval: interval,
		start:    time.Now(),
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
	go h.loop()
	return h
}

func (h *heartbeat) enter(x *expression) {
	h.calls.Add(1)
	h.current.Store(x)
}

func (h *heartbeat) beginWait(x *expression) {
	h.waiting.Store(x)
}

func (h *heartbeat) endWait() {
	h.waiting.Store(nil)
}

func (h *heartbeat) stop() {
	if h == nil {
		return
	}
	close(h.stopCh)
	<-h.doneCh
}

func (h *heartbeat) loop() {
	defer close(h.doneCh)
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()
	for {
		select {
		case <-h.stopCh:
			return
		case <-ticker.C:
			h.emit()
		}
	}
}

func (h *heartbeat) emit() {
	elapsed := formatHeartbeatElapsed(time.Since(h.start))
	var line string
	if w := h.waiting.Load(); w != nil {
		if w.pos.file != "" {
			line = fmt.Sprintf("heartbeat %s: waiting on %s at %s:%d\n", elapsed, w.text, w.pos.file, w.pos.line)
		} else {
			line = fmt.Sprintf("heartbeat %s: waiting on %s at line %d\n", elapsed, w.text, w.pos.line)
		}
	} else {
		calls := formatUintCommas(h.calls.Load())
		if c := h.current.Load(); c != nil {
			loc := fmt.Sprintf("%s:%d", c.pos.file, c.pos.line)
			if c.pos.file == "" {
				loc = fmt.Sprintf("line %d", c.pos.line)
			}
			line = fmt.Sprintf("heartbeat %s: %s %s, %s word calls\n", elapsed, loc, qualifiedName(c), calls)
		} else {
			line = fmt.Sprintf("heartbeat %s: %s word calls\n", elapsed, calls)
		}
	}
	// Observational sink: write errors or panics never affect program outcome.
	func() {
		defer func() { _ = recover() }()
		_, _ = io.WriteString(h.out, line)
	}()
}

func formatHeartbeatElapsed(d time.Duration) string {
	if d < time.Second {
		ms := d.Milliseconds()
		if ms < 1 {
			ms = 1
		}
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%ds", int(d.Round(time.Second)/time.Second))
}

func formatUintCommas(n uint64) string {
	s := strconv.FormatUint(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
