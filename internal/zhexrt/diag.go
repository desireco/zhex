package zhexrt

import (
	"fmt"
	"os"
	"strings"
)

// Pos is a source position inside the compiled program; the generated
// code carries one at every operation that can fail at runtime so errors
// render exactly as zhex run's do.
type Pos struct {
	File string
	Line int
	Col  int
}

// At constructs a Pos concisely at generated call sites.
func At(file string, line, col int) Pos { return Pos{File: file, Line: line, Col: col} }

// Sources holds every compiled file's text, keyed by path, so Error can
// print the excerpt and caret the interpreter's diagnostics print. The
// generated program assigns it in init.
var Sources = map[string]string{}

// StdFiles marks the paths of Sources that are shipped standard modules.
var StdFiles = map[string]bool{}

// Called names at as the caller of an error leaving a standard module: a
// copy, set once, so the first caller stays. Any other error, nil included,
// passes through unchanged.
func Called(at Pos, err *Error) *Error {
	if err == nil || err.Caller.Line != 0 || !StdFiles[err.Pos.File] {
		return err
	}
	named := *err
	named.Caller = at
	return &named
}

// CalledResult is Called over a Result's failure.
func CalledResult[T any](at Pos, result Result[T]) Result[T] {
	result.Err = Called(at, result.Err)
	return result
}

// boundary is the caller of the innermost standard-module call still open.
// Compiled programs run Zhex code on one goroutine, so a variable is enough.
var boundary Pos

// EnterStd and LeaveStd bracket a call into a standard module from outside
// one. There is no defer: a hard diagnostic unwinds past LeaveStd, so Run
// still reads the caller, and a successful call costs two stores.
func EnterStd(at Pos) (outer Pos) {
	outer, boundary = boundary, at
	return outer
}

// LeaveStd restores the caller EnterStd replaced.
func LeaveStd(outer Pos) { boundary = outer }

// invokedAt is where the running function value was invoked.
var invokedAt Pos

// InvokeFrom records at as the invocation position of the function value
// about to run, and returns the one it replaces so the caller can restore it.
func InvokeFrom(at Pos) (outer Pos) {
	outer, invokedAt = invokedAt, at
	return outer
}

// InvokedAt is the position a partial's closure reports its failures at. It
// is read once, as the closure starts.
func InvokedAt() Pos { return invokedAt }

// DocsBaseURL anchors every diagnostic code to its errors-page section;
// the site renders one id={code} section per catalog entry. The one place
// the catalog's address is spelled.
const DocsBaseURL = "https://desireco.github.io/zhex/errors.html"

// LearnURL returns the errors-page anchor for a built-in code.
func LearnURL(code string) string { return DocsBaseURL + "#" + code }

// Error is a Zhex diagnostic at runtime: the same first line, excerpt,
// caret, and hint shape zhex run prints, rendered by Run at the boundary.
type Error struct {
	Pos       Pos
	Code      string
	Message   string
	Hint      string
	Operation string
	Details   map[string]string
	Cause     *Error
	// Caller is the call, outside the standard modules, that an error from
	// inside one of them came back to (#401). Line 0 means none.
	Caller      Pos
	uncataloged bool // the code owns no catalog section: no learn line
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s:%d:%d: %s", e.Pos.File, e.Pos.Line, e.Pos.Col, e.Message)
}

// RenderCalled formats the block naming the caller of a standard module:
// its position, then the same excerpt and caret a diagnostic's own line has.
func RenderCalled(file string, line, column int, sourceLine string) string {
	return fmt.Sprintf("\ncalled from %s:%d:%d", file, line, column) + excerpt(sourceLine, column, 0, 0)
}

// SourceLine returns one line of source, without its line ending; "" when the
// source has no such line.
func SourceLine(source string, line int) string {
	lines := strings.Split(source, "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	return strings.TrimSuffix(lines[line-1], "\r")
}

func excerpt(sourceLine string, column, spanStart, spanEnd int) string {
	if sourceLine == "" {
		return ""
	}
	indent, width := column-1, 1
	if spanStart > 0 && spanEnd > spanStart+1 {
		indent, width = spanStart-1, spanEnd-spanStart
	}
	if indent < 0 {
		indent = 0
	}
	if width < 1 {
		width = 1
	}
	return "\n    " + sourceLine + "\n    " + strings.Repeat(" ", indent) + strings.Repeat("^", width)
}

// RenderDiag formats the stable diagnostic text — first line, optional
// excerpt with caret line, optional hint, optional caller block (see
// RenderCalled), optional learn URL — shared by
// the interpreter's checker errors and this runtime's failures so the two
// never diverge.
func RenderDiag(file string, line, column int, message, hint, sourceLine string, spanStart, spanEnd int, called, learn string) string {
	out := fmt.Sprintf("%s:%d:%d: %s", file, line, column, message)
	out += excerpt(sourceLine, column, spanStart, spanEnd)
	if hint != "" {
		out += "\nhint: " + hint
	}
	out += called
	if learn != "" {
		out += "\nlearn: " + learn
	}
	return out
}

func (e *Error) render() string {
	line := SourceLine(Sources[e.Pos.File], e.Pos.Line)
	called := ""
	if e.Caller.Line != 0 {
		called = RenderCalled(e.Caller.File, e.Caller.Line, e.Caller.Col, SourceLine(Sources[e.Caller.File], e.Caller.Line))
	}
	learn := ""
	if e.Code != "" && !e.uncataloged {
		learn = LearnURL(e.Code)
	}
	return RenderDiag(e.Pos.File, e.Pos.Line, e.Pos.Col, e.Message, e.Hint, line, 0, 0, called, learn)
}

// Fail raises a runtime diagnostic as a panic; Run recovers it, renders
// it, and exits 1. Panics keep hard errors unwinding past every Zhex
// construct (they are never catchable), while Go still runs deferred
// cleanup along the way.
//
//go:noinline
func Fail(pos Pos, code, format string, args ...any) {
	panic(&Error{Pos: pos, Code: code, Message: fmt.Sprintf(format, args...)})
}

// FailOp is Fail with the operation a diagnostic narrates (the word the
// error passed through, e.g. "/" or "list.append").
//
//go:noinline
func FailOp(pos Pos, code, operation, format string, args ...any) {
	panic(&Error{Pos: pos, Code: code, Message: fmt.Sprintf(format, args...), Operation: operation})
}

// Exit requests a deliberate program exit (console.exit / console.fail).
type Exit struct{ Status int }

// Do exits with status, mirroring console.exit.
func Do(status int) { panic(&Exit{Status: status}) }

// Run executes a compiled program's entry and turns its outcome into the
// process contract zhex run honors: a nil error exits 0, a diagnostic
// renders to stderr and exits 1, a deliberate exit takes its status, and
// no Go panic ever leaks raw — an unexpected panic becomes a
// native-internal diagnostic instead. Run owns the cancellation runtime:
// it installs signal handling before entry, clears the active cancellation
// and stops signal handling before rendering or exiting, and lets Go defers
// (Zhex defer) run during normal returns and panic unwinding.
func Run(entry func() *Error) {
	// The terminal safety net: restore cooked mode on every exit path —
	// normal return, recovered panic — and, before the os.Exit calls below,
	// explicitly (Go defers do not run past os.Exit).
	defer RestoreTerminalBestEffort()
	var stop func()
	if signalsSupported {
		cancel := NewCancel()
		activeCancel = cancel
		stop = InstallSignals(cancel)
	}
	var result *Error
	var exit *Exit
	func() {
		defer func() {
			depth = 0
			if r := recover(); r != nil {
				switch v := r.(type) {
				case *Error:
					// a hard diagnostic that unwound out of a standard module
					result = Called(boundary, v)
				case *Exit:
					exit = v
				default:
					result = &Error{Code: "native-internal", Message: fmt.Sprintf("internal error: %v", r), uncataloged: true}
				}
			}
		}()
		result = entry()
	}()
	activeCancel = nil
	if stop != nil {
		stop()
	}
	if stdinPump != nil {
		stdinPump.Close()
	}
	if exit != nil {
		RestoreTerminalBestEffort()
		os.Exit(exit.Status)
	}
	if result != nil {
		RestoreTerminalBestEffort()
		fmt.Fprintln(os.Stderr, result.render())
		os.Exit(1)
	}
}
