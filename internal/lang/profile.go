package lang

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"
)

// ProfileMode selects the profiler output format.
type ProfileMode string

const (
	ProfileNone ProfileMode = ""     // profiling off (zero cost)
	ProfileText ProfileMode = "text" // human-readable per-word table
	ProfileJSON ProfileMode = "json" // JSON array of per-word rows
)

type profileKey struct {
	word string
	file string
	line int
}

// profileRow is one word's aggregated timing record in --profile / --profile=json.
type profileRow struct {
	Word    string `json:"word"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Calls   int64  `json:"calls"`
	SelfNs  int64  `json:"self_ns"`
	TotalNs int64  `json:"total_ns"`
}

type profileFrame struct {
	key     profileKey
	start   time.Time
	childNs int64
}

type profiler struct {
	out    io.Writer
	mode   ProfileMode
	stack  []profileFrame
	rows   map[profileKey]*profileRow
	active map[profileKey]int
}

func newProfiler(out io.Writer, mode ProfileMode) *profiler {
	if out == nil || mode == ProfileNone {
		return nil
	}
	return &profiler{
		out:    out,
		mode:   mode,
		rows:   make(map[profileKey]*profileRow),
		active: make(map[profileKey]int),
	}
}

func (p *profiler) push(word, file string, line int) {
	key := profileKey{word: word, file: file, line: line}
	p.active[key]++
	p.stack = append(p.stack, profileFrame{
		key:   key,
		start: time.Now(),
	})
}

func (p *profiler) pop() {
	n := len(p.stack)
	if n == 0 {
		return
	}
	frame := p.stack[n-1]
	p.stack = p.stack[:n-1]

	elapsed := time.Since(frame.start).Nanoseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	self := elapsed - frame.childNs
	if self < 0 {
		self = 0
	}

	row := p.rows[frame.key]
	if row == nil {
		row = &profileRow{
			Word: frame.key.word,
			File: frame.key.file,
			Line: frame.key.line,
		}
		p.rows[frame.key] = row
	}
	row.Calls++
	row.SelfNs += self

	p.active[frame.key]--
	if p.active[frame.key] == 0 {
		row.TotalNs += elapsed
	}
	if len(p.stack) > 0 {
		p.stack[len(p.stack)-1].childNs += elapsed
	}
}

func (p *profiler) finish() {
	if p == nil || p.out == nil {
		return
	}
	for len(p.stack) > 0 {
		p.pop()
	}
	rows := make([]profileRow, 0, len(p.rows))
	for _, row := range p.rows {
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].SelfNs != rows[j].SelfNs {
			return rows[i].SelfNs > rows[j].SelfNs
		}
		if rows[i].TotalNs != rows[j].TotalNs {
			return rows[i].TotalNs > rows[j].TotalNs
		}
		if rows[i].Calls != rows[j].Calls {
			return rows[i].Calls > rows[j].Calls
		}
		return rows[i].Word < rows[j].Word
	})

	// A profiling sink is observational: write errors or panics never fail a run.
	func() {
		defer func() { _ = recover() }()
		if p.mode == ProfileJSON {
			data, err := json.Marshal(rows)
			if err != nil {
				return
			}
			_, _ = p.out.Write(append(data, '\n'))
			return
		}
		fmt.Fprintf(p.out, "%8s %10s %10s  %s\n", "calls", "self µs", "total µs", "word")
		for _, row := range rows {
			fmt.Fprintf(p.out, "%8d %10d %10d  %s\n", row.Calls, row.SelfNs/1000, row.TotalNs/1000, row.Word)
		}
	}()
}

func wordProfileName(w *word) string {
	if w.module != "" {
		return w.module + "." + w.name
	}
	return w.name
}
