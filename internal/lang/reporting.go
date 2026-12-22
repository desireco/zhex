package lang

import (
	"io"
	"time"

	"zhex/internal/zhexrt"
)

// TraceMode selects how trace events are filtered or aggregated.
type TraceMode string

const (
	TraceAll   TraceMode = ""      // full event stream (default when Trace != nil)
	TraceWords TraceMode = "words" // drop binding events
	TraceCount TraceMode = "count" // aggregate counts only; emit summary at exit
)

// RunOptions configures optional tracing, profiling, and arguments for one run.
type RunOptions struct {
	Trace             io.Writer
	TraceMode         TraceMode
	TraceReportJSON   bool // when true with TraceCount, emit JSON summary instead of text table
	Profile           io.Writer
	ProfileMode       ProfileMode
	Heartbeat         io.Writer     // nil disables periodic progress heartbeats (zero cost)
	HeartbeatInterval time.Duration // interval between heartbeats; <= 0 disables
	Cost              io.Writer     // nil disables static cost notes
	CostJSON          bool          // emit cost notes as JSON when true
	Diagnostics       io.Writer     // console.fail output; nil discards it
	Args              []string
	Cancel            *zhexrt.Cancel // nil keeps the original blocking host calls
}
