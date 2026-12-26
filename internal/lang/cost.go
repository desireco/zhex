package lang

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"zhex/internal/zhexrt"
)

// CostNote is a static structural cost observation emitted under --cost
// (docs/performance-plan.md Phase 8). Cost notes are informational only: they
// carry no error code, no learn URL, and never fail compilation or execution.
type CostNote struct {
	Kind    string `json:"kind"`
	Word    string `json:"word,omitempty"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

type costReport struct {
	Event string     `json:"event"`
	Notes []CostNote `json:"notes"`
}

var linearBuiltins = map[string]bool{
	"list.contains": true,
	"list.find":     true,
	"list.any":      true,
	"list.all":      true,
	"text.index-of": true,
	"text.contains": true,
}

var higherOrderListBuiltins = map[string]bool{
	"list.map":         true,
	"list.filter":      true,
	"list.fold":        true,
	"list.find":        true,
	"list.any":         true,
	"list.all":         true,
	"list.sort-by":     true,
	"list.try-map":     true,
	"list.map-indexed": true,
	"list.zip-with":    true,
	"list.sort-with":   true,
}

// CostNotes inspects a checked program and returns static structural cost
// observations. Never alters program state or fails a run.
func (p *Program) CostNotes() []CostNote {
	a := &costAnalyzer{}
	for _, w := range p.words {
		if w.host != nil {
			continue
		}
		a.word = wordProfileName(w)
		a.walkBlock(w.body, 0)
	}
	a.word = ""
	a.walkBlock(p.body, 0)
	return a.notes
}

// FormatCostNotes writes static cost notes to w in text or JSON form.
func FormatCostNotes(w io.Writer, notes []CostNote, asJSON bool) {
	if w == nil {
		return
	}
	func() {
		defer func() { _ = recover() }()
		if asJSON {
			if notes == nil {
				notes = []CostNote{}
			}
			data, err := json.Marshal(costReport{Event: "cost", Notes: notes})
			if err != nil {
				return
			}
			_, _ = w.Write(append(data, '\n'))
			return
		}
		for _, n := range notes {
			fmt.Fprintf(w, "cost %s:%d:%d: %s\n", n.File, n.Line, n.Column, n.Message)
		}
	}()
}

type costAnalyzer struct {
	word  string
	notes []CostNote
}

func (a *costAnalyzer) add(kind string, pos position, msg string) {
	a.notes = append(a.notes, CostNote{
		Kind:    kind,
		Word:    a.word,
		File:    pos.file,
		Line:    pos.line,
		Column:  pos.column,
		Message: msg,
	})
}

func (a *costAnalyzer) walkBlock(stmts []*statement, loopDepth int) {
	for _, s := range stmts {
		a.walkStmt(s, loopDepth)
	}
}

func (a *costAnalyzer) walkStmt(s *statement, loopDepth int) {
	if s == nil {
		return
	}
	// A loop's header runs once, except a while condition.
	headerDepth := loopDepth
	if s.kind == "while" {
		headerDepth++
	}
	a.walkExpr(s.expr, headerDepth)
	a.walkExpr(s.end, loopDepth)
	a.walkExpr(s.step, loopDepth)
	if slices.Contains(loopKinds, s.kind) {
		if blockHasCall(s.body) {
			a.noteDepth(s.pos, loopDepth+1)
		}
		a.walkBlock(s.body, loopDepth+1)
		return
	}
	switch s.kind {
	case "if":
		a.walkBlock(s.body, loopDepth)
		a.walkBlock(s.otherwise, loopDepth)
	case "flow":
		for _, step := range s.steps {
			a.walkExpr(step, loopDepth)
		}
	default:
		a.walkBlock(s.body, loopDepth)
		a.walkBlock(s.otherwise, loopDepth)
	}
}

// noteDepth reports a loop with calls in its body three or more deep.
func (a *costAnalyzer) noteDepth(pos position, depth int) {
	if depth < 3 {
		return
	}
	scope := a.word
	if scope == "" {
		scope = "top-level"
	}
	a.add("loop-depth", pos, fmt.Sprintf("loop-depth %d: %s — nested loops with calls in the innermost body", depth, scope))
}

func (a *costAnalyzer) walkExpr(x *expression, loopDepth int) {
	if x == nil {
		return
	}
	a.walkExpr(x.left, loopDepth)
	a.walkExpr(x.right, loopDepth)
	for _, arg := range x.args {
		a.walkExpr(arg, loopDepth)
	}
	if x.statement != nil {
		a.walkStmt(x.statement, loopDepth)
	}
	for _, arm := range x.arms {
		a.walkBlock(arm.body, loopDepth)
	}
	if x.handler != nil {
		a.walkBlock(x.handler, loopDepth)
	}
	a.walkCollectEntries(x.entries, loopDepth)
	if x.kind != "call" {
		return
	}
	if loopDepth >= 1 && linearBuiltins[x.text] {
		a.add("linear-in-loop", x.pos, fmt.Sprintf("%s inside a loop is a linear scan per iteration", x.text))
	}
	if x.text == "text.slice" && isSingleCharSlice(x) {
		a.add("single-char-slice", x.pos, "text.slice(x, i, i + 1) allocates a string per read; text.code-at reads a code point without allocating")
	}
	if loopDepth >= 1 && x.text == "list.slice" {
		a.add("alloc-in-loop", x.pos, "list.slice inside a loop allocates a new list per iteration")
	}
	if higherOrderListBuiltins[x.text] {
		for _, arg := range x.args {
			if arg != nil && arg.partial {
				a.add("partial-per-element", arg.pos, fmt.Sprintf("partial passed to %s is invoked once per element", x.text))
				break
			}
		}
	}
}

func (a *costAnalyzer) walkCollectEntries(entries []*collectEntry, loopDepth int) {
	for _, e := range entries {
		a.walkExpr(e.expr, loopDepth)
		a.walkExpr(e.rangeEnd, loopDepth)
		a.walkExpr(e.rangeStep, loopDepth)
		switch e.kind {
		case "if":
			a.walkCollectEntries(e.body, loopDepth)
			a.walkCollectEntries(e.otherwise, loopDepth)
		case "for":
			if collectHasCall(e.body) {
				a.noteDepth(e.pos, loopDepth+1)
			}
			a.walkCollectEntries(e.body, loopDepth+1)
		}
	}
}

func isSingleCharSlice(x *expression) bool {
	if len(x.args) != 3 {
		return false
	}
	start, end := x.args[1], x.args[2]
	if start == nil || end == nil {
		return false
	}
	if end.kind == "binary" && end.text == "+" {
		if exprIdentical(end.left, start) && isIntOne(end.right) {
			return true
		}
		if exprIdentical(end.right, start) && isIntOne(end.left) {
			return true
		}
	}
	return false
}

func isIntOne(x *expression) bool {
	return x != nil && x.kind == "int" && zhexrt.Cmp(x.number, zhexrt.I64(1)) == 0
}

func exprIdentical(a, b *expression) bool {
	if a == nil || b == nil || a.kind != b.kind || a.text != b.text {
		return false
	}
	if a.kind == "name" {
		return a.binding == b.binding
	}
	if a.kind == "int" {
		return zhexrt.Cmp(a.number, b.number) == 0
	}
	return false
}

func blockHasCall(stmts []*statement) bool {
	for _, s := range stmts {
		if stmtHasCall(s) {
			return true
		}
	}
	return false
}

func stmtHasCall(s *statement) bool {
	if s == nil {
		return false
	}
	if exprHasCall(s.expr) || exprHasCall(s.end) || exprHasCall(s.step) {
		return true
	}
	for _, step := range s.steps {
		if exprHasCall(step) {
			return true
		}
	}
	return blockHasCall(s.body) || blockHasCall(s.otherwise)
}

func exprHasCall(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "call" {
		return true
	}
	if exprHasCall(x.left) || exprHasCall(x.right) {
		return true
	}
	for _, arg := range x.args {
		if exprHasCall(arg) {
			return true
		}
	}
	if stmtHasCall(x.statement) {
		return true
	}
	for _, arm := range x.arms {
		if blockHasCall(arm.body) {
			return true
		}
	}
	return blockHasCall(x.handler) || collectHasCall(x.entries)
}

func collectHasCall(entries []*collectEntry) bool {
	for _, e := range entries {
		if exprHasCall(e.expr) || exprHasCall(e.rangeEnd) || exprHasCall(e.rangeStep) || collectHasCall(e.body) || collectHasCall(e.otherwise) {
			return true
		}
	}
	return false
}
