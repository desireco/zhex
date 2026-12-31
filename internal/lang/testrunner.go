package lang

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"zhex/internal/zhexrt"
)

// PublicWord is one public word of a compiled file, with whether its doc
// carries a doctest — the zhex test --gaps sweep maps these onto test-file
// references.
type PublicWord struct {
	Name      string
	Doctested bool
}

// PublicWords compiles the file like RunDoctests and lists its public words
// (bare names; leading-underscore words stay private) with their doctest
// presence. A module's words are listed by sweeping the module file itself.
func PublicWords(file, source string, resolve func(name string) (ModuleSource, bool)) ([]PublicWord, error) {
	p, err := CompileModules(file, source, resolve)
	if err != nil {
		return nil, err
	}
	var words []PublicWord
	for _, w := range p.words {
		if strings.HasPrefix(w.name, "_") {
			continue
		}
		words = append(words, PublicWord{Name: w.name, Doctested: len(doctests(w)) != 0})
	}
	return words, nil
}

// TestFailure is the diagnostic a failed .test.zhex file reports through
// --report=json when its own output carries no diagnostic: a plain-program
// failure has no position, so line and column stay 0.
func TestFailure(file, message, hint string) error {
	return &diagnostic{pos: position{file: file}, code: CodeTestFailed, severity: "error", message: message, hint: hint}
}

// TestSuite holds a compiled .test.zhex file ready for per-test execution.
// When Discovered is false, the file has no word test-*() declarations and
// runs as a legacy script-style test file.
type TestSuite struct {
	Program    *Program
	Discovered bool
	tests      []*word
	byName     map[string]*word
}

// TestCaseResult is the outcome of one isolated word test-*() execution.
type TestCaseResult struct {
	Name     string
	Duration time.Duration
	Output   string
	Err      error
}

// CompileTestFile compiles a .test.zhex file and discovers every top-level
// word test-*() in source order. A file with no word test-*() words returns
// Discovered=false so script-style test files stay backwards compatible.
func CompileTestFile(file, source string, resolve func(name string) (ModuleSource, bool)) (*TestSuite, error) {
	p, err := CompileModules(file, source, resolve)
	if err != nil {
		return nil, err
	}
	var discovered []*word
	for _, w := range p.words {
		if w.module == "" && strings.HasPrefix(w.name, "test-") {
			discovered = append(discovered, w)
		}
	}
	if len(discovered) == 0 {
		return &TestSuite{Program: p, Discovered: false}, nil
	}
	if len(p.body) > 0 {
		return nil, annotateSource(withHint(
			errorAt(p.body[0].pos, CodeTestFailed, "test file mixes word test-*() declarations with top-level statements"),
			"move top-level statements into a word test-*() or helper word",
		), p.sources)
	}
	byName := make(map[string]*word, len(discovered))
	for _, w := range discovered {
		if len(w.params) > 0 {
			return nil, annotateSource(withHint(
				errorAt(w.pos, CodeTestFailed, "test word %q cannot take parameters", w.name),
				"test words take no parameters; drop the test- prefix or prefix with _ for helpers",
			), p.sources)
		}
		ret := w.result
		if inner, ok := resultInner(ret); ok {
			ret = inner
		}
		if ret != unitType && ret != neverType {
			return nil, annotateSource(withHint(
				errorAt(w.pos, CodeTestFailed, "test word %q must return Unit, found %s", w.name, w.result),
				"end the test word with a check.* assertion, or drop the test- prefix for a helper",
			), p.sources)
		}
		byName[w.name] = w
	}
	return &TestSuite{Program: p, Discovered: true, tests: discovered, byName: byName}, nil
}

// Names returns the discovered word test-*() names in source order.
func (s *TestSuite) Names() []string {
	out := make([]string, len(s.tests))
	for i, w := range s.tests {
		out[i] = w.name
	}
	return out
}

// runTestHook, when non-nil, runs inside RunTest just before the test word;
// package tests use it to inject an interpreter panic, which no real Zhex
// program can produce on purpose. nil in production.
var runTestHook func(name string)

// RunTest executes one discovered test word in isolation with fresh runtime
// state (captured stdout, optional trace writer).
func (s *TestSuite) RunTest(name string, input io.Reader, trace io.Writer) TestCaseResult {
	w := s.byName[name]
	if w == nil {
		return TestCaseResult{Name: name, Err: TestFailure("", "unknown test "+name, "")}
	}
	reader, ok := input.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(input)
	}
	// A test word that entered raw mode restores cooked mode at the end of
	// the run, normal or error.
	defer zhexrt.RestoreTerminalBestEffort()
	var outBuf, diagBuf bytes.Buffer
	r := runtime{
		input:       reader,
		output:      &outBuf,
		diagnostics: &diagBuf,
		trace:       trace,
		records:     programRecords(s.Program),
	}
	if r.trace != nil {
		r.traceStart = time.Now()
	}
	start := time.Now()
	err := func() (err error) {
		// One test's internal panic must fail that test, not abort the
		// whole `zhex test` run: recover it and report it like any other
		// failure so the remaining tests still execute.
		defer func() {
			if rec := recover(); rec != nil {
				err = TestFailure(w.pos.file, fmt.Sprintf("internal panic in test word %s: %v", w.name, rec), "")
			}
		}()
		if runTestHook != nil {
			runTestHook(name)
		}
		v, callErr := r.call(&expression{kind: "call", text: w.name, word: w, pos: w.pos}, nil)
		if callErr == nil && v.asResult() != nil && v.asResult().err != nil {
			callErr = &propagation{cause: v.asResult().err, boundary: w.pos}
		}
		return unwrapPropagation(callErr)
	}()
	if err != nil {
		var exit *ExitError
		if errors.As(err, &exit) {
			msg := strings.TrimSpace(diagBuf.String())
			if msg == "" {
				msg = fmt.Sprintf("test exited with status %d", exit.Status)
			}
			err = TestFailure(w.pos.file, msg, "")
		} else {
			err = annotateSource(err, s.Program.sources)
		}
	}
	return TestCaseResult{
		Name:     name,
		Duration: time.Since(start),
		Output:   outBuf.String(),
		Err:      err,
	}
}

// WithTestHint appends a runner rerun hint to a diagnostic when it doesn't
// already contain one, returning a shallow copy so the original error stays
// intact.
func WithTestHint(err error, hint string) error {
	d, ok := err.(*diagnostic)
	if !ok || hint == "" {
		return err
	}
	clone := *d
	if clone.hint == "" {
		clone.hint = hint
	} else {
		clone.hint = clone.hint + "\n  hint: " + hint
	}
	return &clone
}
