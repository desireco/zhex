package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"zhex/internal/lang"
	"zhex/internal/pkgmod"
)

// testBinary supplies the executable the runner re-executes for legacy
// script-style .test.zhex files; tests point it at a built binary.
var testBinary = os.Executable

// testIsTTY reports whether output should use interactive color/symbol styling.
// Overridable in tests to verify both TTY and non-TTY/NO_COLOR output.
var testIsTTY = isTTYWriter

// watchPollInterval is the polling cadence for `zhex test --watch`.
// Overridable in tests for fast, deterministic watch runs.
var watchPollInterval = 150 * time.Millisecond

// watchSignalContext returns a context cancelled when watch mode should stop.
// Overridable in tests to stop the watch loop cleanly.
var watchSignalContext = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func isTTYWriter(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// skippedFolders never hold tests: version control, dependencies, site output, editor syntax data, tools.
var skippedFolders = map[string]bool{".git": true, "node_modules": true, "_site": true, "editors": true, "tools": true}

type recordedFailure struct {
	header string
	detail string
	output string
}

type testReporter struct {
	pretty      bool
	report      string
	output      io.Writer
	diagnostics io.Writer
	failures    []recordedFailure
	warnings    []error
	warningSeen map[string]bool
}

func newTestReporter(report string, output, diagnostics io.Writer) *testReporter {
	return &testReporter{
		pretty:      report == "text" && testIsTTY(output),
		report:      report,
		output:      output,
		diagnostics: diagnostics,
		warningSeen: map[string]bool{},
	}
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%dµs", d.Microseconds())
	case d < time.Second:
		return fmt.Sprintf("%.1fms", float64(d.Microseconds())/1000.0)
	default:
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
}

func (r *testReporter) fileHeader(file string) {
	if r.pretty {
		fmt.Fprintf(r.output, "\x1b[1m%s\x1b[0m\n", file)
	}
}

func (r *testReporter) passTest(file, name string, d time.Duration) {
	if r.report == "json" {
		return
	}
	if r.pretty {
		fmt.Fprintf(r.output, "  \x1b[32m✓\x1b[0m %s \x1b[2m(%s)\x1b[0m\n", name, formatDuration(d))
		return
	}
	fmt.Fprintf(r.output, "PASS %s :: %s\n", file, name)
}

func (r *testReporter) failTest(file, name string, d time.Duration, err error, capturedOut string) {
	hint := fmt.Sprintf("run `zhex test %s -k %s --trace` to trace this test", file, name)
	err = lang.WithTestHint(err, hint)
	if r.report == "json" {
		if jsonReport, ok := lang.Report(err); ok {
			fmt.Fprintln(r.diagnostics, jsonReport)
		} else {
			failure := lang.TestFailure(file, err.Error(), hint)
			if jsonReport, ok := lang.Report(failure); ok {
				fmt.Fprintln(r.diagnostics, jsonReport)
			}
		}
		return
	}
	if r.pretty {
		fmt.Fprintf(r.output, "  \x1b[31m✗\x1b[0m %s \x1b[2m(%s)\x1b[0m\n", name, formatDuration(d))
		r.failures = append(r.failures, recordedFailure{
			header: file + " :: " + name,
			detail: err.Error(),
			output: capturedOut,
		})
		return
	}
	fmt.Fprintf(r.output, "FAIL %s :: %s: %s\n", file, name, firstLine(err.Error()))
	fmt.Fprintln(r.diagnostics, err)
	if capturedOut != "" {
		fmt.Fprintf(r.diagnostics, "captured output (%s :: %s):\n%s", file, name, capturedOut)
		if !strings.HasSuffix(capturedOut, "\n") {
			fmt.Fprintln(r.diagnostics)
		}
	}
}

func (r *testReporter) passFile(file string, d time.Duration) {
	if r.report == "json" {
		return
	}
	if r.pretty {
		fmt.Fprintf(r.output, "\x1b[32m✓\x1b[0m %s \x1b[2m(%s)\x1b[0m\n", file, formatDuration(d))
		return
	}
	fmt.Fprintf(r.output, "PASS %s\n", file)
}

// addWarnings collects a file's unread-name warnings; printWarnings shows
// them before the summary, so the counts stay last. A warning never changes
// the run's status.
func (r *testReporter) addWarnings(errs []error) {
	for _, err := range errs {
		if info, ok := lang.UnwrapDiagnostic(err); ok {
			key := fmt.Sprintf("%s:%d:%d:%s", info.File, info.Line, info.Column, info.Message)
			if r.warningSeen[key] {
				continue
			}
			r.warningSeen[key] = true
		}
		r.warnings = append(r.warnings, err)
	}
}

func (r *testReporter) printWarnings() {
	for _, warning := range r.warnings {
		if r.report == "json" {
			if jsonReport, ok := lang.Report(warning); ok {
				fmt.Fprintln(r.diagnostics, jsonReport)
				continue
			}
		}
		fmt.Fprintln(r.diagnostics, warning)
	}
}

func (r *testReporter) failFile(file, detail string, d time.Duration, fullDiag string) {
	if r.report == "json" {
		return
	}
	if r.pretty {
		fmt.Fprintf(r.output, "\x1b[31m✗\x1b[0m %s \x1b[2m(%s)\x1b[0m\n", file, formatDuration(d))
		r.failures = append(r.failures, recordedFailure{header: file, detail: fullDiag})
		return
	}
	fmt.Fprintf(r.output, "FAIL %s: %s\n", file, detail)
}

// pathFailure reports a file the runner could not read: the envelope under
// --report=json, the operating system's line otherwise (the live report
// shows that line in its failure recap instead).
func (r *testReporter) pathFailure(path string, err error) {
	if r.report == "json" {
		if jsonReport, ok := lang.Report(lang.SourceUnreadable(path, err)); ok {
			fmt.Fprintln(r.diagnostics, jsonReport)
			return
		}
	}
	if !r.pretty {
		fmt.Fprintln(r.diagnostics, err)
	}
}

func (r *testReporter) finish(passedFiles, failedFiles, passedTests, failedTests int, total time.Duration) {
	if r.report == "json" {
		return
	}
	totalFiles := passedFiles + failedFiles
	totalTests := passedTests + failedTests
	if r.pretty {
		if len(r.failures) > 0 {
			fmt.Fprintf(r.diagnostics, "\n\x1b[1;31mFailures (%d):\x1b[0m\n", len(r.failures))
			for _, f := range r.failures {
				fmt.Fprintf(r.diagnostics, "\n\x1b[1;31mFAIL %s\x1b[0m\n", f.header)
				if f.detail != "" {
					fmt.Fprintln(r.diagnostics, strings.TrimRight(f.detail, "\n"))
				}
				if f.output != "" {
					fmt.Fprintf(r.diagnostics, "\x1b[2mcaptured output:\x1b[0m\n%s", f.output)
					if !strings.HasSuffix(f.output, "\n") {
						fmt.Fprintln(r.diagnostics)
					}
				}
			}
		}
		passed := passedFiles + passedTests
		failed := failedFiles + failedTests
		passColor := "\x1b[32m"
		failColor := "\x1b[2m"
		if failed > 0 {
			failColor = "\x1b[31m"
		}
		switch {
		case totalTests > 0 && totalFiles > 0:
			fmt.Fprintf(r.output, "\n\x1b[1mSummary:\x1b[0m %d files, %d tests (%s%d passed\x1b[0m, %s%d failed\x1b[0m) in %s\n",
				totalFiles, totalTests, passColor, passed, failColor, failed, formatDuration(total))
		case totalTests > 0:
			fmt.Fprintf(r.output, "\n\x1b[1mSummary:\x1b[0m %d tests (%s%d passed\x1b[0m, %s%d failed\x1b[0m) in %s\n",
				totalTests, passColor, passedTests, failColor, failedTests, formatDuration(total))
		default:
			fmt.Fprintf(r.output, "\n\x1b[1mSummary:\x1b[0m %d files (%s%d passed\x1b[0m, %s%d failed\x1b[0m) in %s\n",
				totalFiles, passColor, passedFiles, failColor, failedFiles, formatDuration(total))
		}
		return
	}
	switch {
	case totalTests > 0 && totalFiles > 0:
		fmt.Fprintf(r.output, "%d files, %d tests: %d passed, %d failed\n",
			totalFiles, totalTests, passedFiles+passedTests, failedFiles+failedTests)
	case totalTests > 0:
		fmt.Fprintf(r.output, "%d tests: %d passed, %d failed\n", totalTests, passedTests, failedTests)
	default:
		fmt.Fprintf(r.output, "%d files: %d passed, %d failed\n", totalFiles, passedFiles, failedFiles)
	}
}

// testCommand runs a project's tests under one scope: every *.test.zhex file
// (discovering and isolating zero-arg word test-*() words, or falling back to
// subprocess script execution for legacy files) and every other .zhex file's
// ## > doctests, then a summary and exit 1 on any failure.
func testCommand(args []string, input io.Reader, output, diagnostics io.Writer) int {
	path, report, filter := "", "text", ""
	trace, gaps, watch, recursive := false, false, false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--report=text" || arg == "--report=json":
			report = strings.TrimPrefix(arg, "--report=")
		case arg == "--trace":
			trace = true
		case arg == "--gaps":
			gaps = true
		case arg == "-w" || arg == "--watch":
			watch = true
		case arg == "-r" || arg == "--recursive":
			recursive = true
		case arg == "-wr" || arg == "-rw":
			watch = true
			recursive = true
		case arg == "-k":
			if i+1 >= len(args) || args[i+1] == "" {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			i++
			filter = args[i]
		case strings.HasPrefix(arg, "-k="):
			filter = strings.TrimPrefix(arg, "-k=")
			if filter == "" {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case path == "":
			path = arg
		default:
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
	}
	if gaps && (report == "json" || filter != "" || trace || watch) {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	root := "."
	if path != "" {
		root = resolveTestPath(path)
	}
	info, err := os.Stat(root)
	if err != nil {
		return reportPathFailure(report, diagnostics, lang.SourceUnreadable(root, err), err)
	}
	if !info.IsDir() && !strings.HasSuffix(root, ".zhex") {
		fmt.Fprintf(diagnostics, "%s is not a .zhex file\n", root)
		return 1
	}
	if watch {
		return watchTests(root, info.IsDir(), recursive, report, filter, trace, input, output, diagnostics)
	}
	if gaps {
		var testFiles, doctestFiles []string
		if info.IsDir() {
			if testFiles, doctestFiles, err = discoverTestFiles(root, true); err != nil {
				fmt.Fprintln(diagnostics, err)
				return 1
			}
		} else if strings.HasSuffix(root, ".test.zhex") {
			testFiles = []string{root}
		} else {
			doctestFiles = []string{root}
		}
		return testGaps(doctestFiles, testFiles, output, diagnostics)
	}
	// Non-watch keeps default signal handling: a plain `zhex test` dies on
	// the first SIGINT, so a context that is never cancelled changes nothing.
	return runTestsOnce(context.Background(), root, true, report, filter, trace, input, output, diagnostics)
}

func runTestsOnce(ctx context.Context, root string, recursive bool, report, filter string, trace bool, input io.Reader, output, diagnostics io.Writer) int {
	info, err := os.Stat(root)
	if err != nil {
		return reportPathFailure(report, diagnostics, lang.SourceUnreadable(root, err), err)
	}
	var testFiles, doctestFiles []string
	if info.IsDir() {
		if testFiles, doctestFiles, err = discoverTestFiles(root, recursive); err != nil {
			return reportPathFailure(report, diagnostics, lang.SourceUnreadable(root, err), err)
		}
	} else if strings.HasSuffix(root, ".test.zhex") {
		testFiles = []string{root}
	} else if strings.HasSuffix(root, ".zhex") {
		doctestFiles = []string{root}
	} else {
		fmt.Fprintf(diagnostics, "%s is not a .zhex file\n", root)
		return 1
	}

	// One shared buffered reader hands each test and doctest what earlier
	// ones left unread: wrapping stdin fresh per test would drop the bytes a
	// previous test's buffer had already pulled.
	reader, ok := input.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(input)
	}
	session := pkgmod.NewSession()
	session.EnableFileCache()
	lowerFilter := strings.ToLower(filter)
	rep := newTestReporter(report, output, diagnostics)
	startAll := time.Now()
	passedFiles, failedFiles := 0, 0
	passedTests, failedTests := 0, 0

	for _, file := range doctestFiles {
		if lowerFilter != "" && !strings.Contains(strings.ToLower(file), lowerFilter) {
			continue
		}
		if ctx.Err() != nil {
			// A cancelled watch stops between files; its partial counts
			// no longer matter to the caller, which ignores them.
			return 1
		}
		if testDoctests(file, reader, rep, session) {
			passedFiles++
		} else {
			failedFiles++
		}
	}
	for _, file := range testFiles {
		if ctx.Err() != nil {
			return 1
		}
		pf, ff, pt, ft := testFile(ctx, file, reader, lowerFilter, trace, rep, session)
		passedFiles += pf
		failedFiles += ff
		passedTests += pt
		failedTests += ft
	}
	if lowerFilter != "" && passedFiles+failedFiles+passedTests+failedTests == 0 {
		msg := fmt.Sprintf("no tests matched -k %q", filter)
		if report == "json" {
			failure := lang.TestFailure(root, msg, "adjust or omit -k to run matching tests")
			if jsonReport, ok := lang.Report(failure); ok {
				fmt.Fprintln(diagnostics, jsonReport)
				return 1
			}
		}
		fmt.Fprintln(diagnostics, msg)
		return 1
	}
	rep.printWarnings()
	rep.finish(passedFiles, failedFiles, passedTests, failedTests, time.Since(startAll))
	if failedFiles+failedTests != 0 {
		return 1
	}
	return 0
}

type fileStamp struct {
	modTime time.Time
	size    int64
}

func watchTests(root string, isDir, recursive bool, report, filter string, trace bool, input io.Reader, output, diagnostics io.Writer) int {
	ctx, stop := watchSignalContext()
	defer stop()
	// The first signal cancels the context; calling stop() as soon as that
	// happens restores default signal handling, so the very next SIGINT or
	// SIGTERM terminates the process — the only way out while a hung test
	// word (an in-process `while true` the runner cannot interrupt) keeps
	// the loop busy inside a batch.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			stop()
		case <-done:
		}
	}()

	pretty := report == "text" && testIsTTY(output)
	printHeader := func(changed []string) {
		if report == "json" {
			return
		}
		scope := root
		if isDir && recursive {
			scope += " (recursive)"
		}
		if pretty {
			fmt.Fprint(output, "\x1b[2J\x1b[H")
			if len(changed) == 0 {
				fmt.Fprintf(output, "\x1b[2mWatching %s — Ctrl+C to stop\x1b[0m\n\n", scope)
			} else {
				fmt.Fprintf(output, "\x1b[2mWatching %s — changed: %s (%s) — Ctrl+C to stop\x1b[0m\n\n",
					scope, strings.Join(changed, ", "), time.Now().Format("15:04:05"))
			}
			return
		}
		if len(changed) == 0 {
			fmt.Fprintf(output, "Watching %s\n", scope)
		} else {
			fmt.Fprintf(output, "Changed: %s\n", strings.Join(changed, ", "))
		}
	}

	prev := make(map[string]fileStamp)
	curr := make(map[string]fileStamp)
	snapshotWatchedFilesInto(prev, root, isDir, recursive)
	printHeader(nil)
	runTestsOnce(ctx, root, recursive, report, filter, trace, input, output, diagnostics)

	baseInterval := watchPollInterval
	maxInterval := watchMaxInterval(baseInterval)
	interval := baseInterval
	idlePolls := 0
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-timer.C:
			snapshotWatchedFilesInto(curr, root, isDir, recursive)
			if changed := diffSnapshots(prev, curr); len(changed) > 0 {
				prev, curr = curr, prev
				clear(curr)
				interval = baseInterval
				idlePolls = 0
				printHeader(changed)
				runTestsOnce(ctx, root, recursive, report, filter, trace, input, output, diagnostics)
			} else {
				clear(curr)
				idlePolls++
				interval = nextWatchInterval(interval, baseInterval, maxInterval, idlePolls)
			}
			timer.Reset(interval)
		}
	}
}

const watchIdleBackoffThreshold = 5

func watchMaxInterval(base time.Duration) time.Duration {
	if base <= 0 {
		return time.Second
	}
	max := base * 5
	if max > time.Second {
		max = time.Second
	}
	if max < base {
		return base
	}
	return max
}

func nextWatchInterval(curr, base, max time.Duration, idlePolls int) time.Duration {
	if idlePolls < watchIdleBackoffThreshold || curr >= max {
		return curr
	}
	next := curr * 2
	if next > max {
		return max
	}
	if next < base {
		return base
	}
	return next
}

func snapshotWatchedFiles(root string, isDir, recursive bool) map[string]fileStamp {
	snaps := map[string]fileStamp{}
	snapshotWatchedFilesInto(snaps, root, isDir, recursive)
	return snaps
}

func snapshotWatchedFilesInto(snaps map[string]fileStamp, root string, isDir, recursive bool) {
	clear(snaps)
	watchRoot := root
	watchRecursive := recursive
	if !isDir {
		// Watching a single file also watches its sibling .zhex modules so
		// edits to the module under test re-run the test file.
		watchRoot = filepath.Dir(root)
		watchRecursive = false
	}
	_ = filepath.WalkDir(watchRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != watchRoot && (!watchRecursive || skippedFolders[entry.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".zhex") {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			snaps[path] = fileStamp{modTime: info.ModTime(), size: info.Size()}
		}
		return nil
	})
}

func diffSnapshots(prev, curr map[string]fileStamp) []string {
	var changed []string
	for path, stamp := range curr {
		if old, ok := prev[path]; !ok || !old.modTime.Equal(stamp.modTime) || old.size != stamp.size {
			changed = append(changed, path)
		}
	}
	if len(prev) != len(curr) || len(changed) > 0 {
		for path := range prev {
			if _, ok := curr[path]; !ok {
				changed = append(changed, path)
			}
		}
	}
	if len(changed) == 0 {
		return nil
	}
	sort.Strings(changed)
	return changed
}

// resolveTestPath infers .test.zhex (or .zhex for doctest files / *.test
// stems) when the user omits the extension and no exact file or folder exists.
func resolveTestPath(path string) string {
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if strings.HasSuffix(path, ".zhex") {
		return path
	}
	if strings.HasSuffix(path, ".test") {
		if info, err := os.Stat(path + ".zhex"); err == nil && !info.IsDir() {
			return path + ".zhex"
		}
		return path
	}
	for _, suffix := range []string{".test.zhex", ".zhex"} {
		if info, err := os.Stat(path + suffix); err == nil && !info.IsDir() {
			return path + suffix
		}
	}
	return path
}

// discoverTestFiles collects the *.test.zhex files under root and the plain
// .zhex files whose doctests join them, skipping the skippedFolders. When
// recursive is false, only files directly inside root are collected.
func discoverTestFiles(root string, recursive bool) (testFiles, doctestFiles []string, err error) {
	walk := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && (!recursive || skippedFolders[entry.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case strings.HasSuffix(path, ".test.zhex"):
			testFiles = append(testFiles, path)
		case strings.HasSuffix(path, ".zhex"):
			doctestFiles = append(doctestFiles, path)
		}
		return nil
	})
	return testFiles, doctestFiles, walk
}

// testDoctests runs one file's ## > doctests; a file with none passes the
// same way a passing one does, and failures keep their full diagnostics.
func testDoctests(file string, input io.Reader, rep *testReporter, session *pkgmod.Session) bool {
	start := time.Now()
	source, err := session.ReadFile(file)
	if err != nil {
		rep.pathFailure(file, err)
		rep.failFile(file, err.Error(), time.Since(start), err.Error())
		return false
	}
	failures, program := guardedDoctestsChecked(file, func() ([]error, *lang.Program) {
		return lang.RunDoctestsChecked(file, string(source), input, io.Discard, session.Resolver(filepath.Dir(file)))
	})
	if program != nil {
		rep.addWarnings(lang.UnreadWarnings(program))
	}
	if len(failures) == 0 {
		rep.passFile(file, time.Since(start))
		return true
	}
	var full strings.Builder
	for _, failure := range failures {
		if rep.report == "json" {
			if jsonReport, ok := lang.Report(failure); ok {
				fmt.Fprintln(rep.diagnostics, jsonReport)
				continue
			}
		}
		if rep.pretty {
			full.WriteString(failure.Error())
			full.WriteByte('\n')
		} else {
			fmt.Fprintln(rep.diagnostics, failure)
		}
	}
	rep.failFile(file, firstLine(failures[0].Error()), time.Since(start), full.String())
	return false
}

// guardedDoctestsChecked runs one file's in-process doctest pass with a
// recover: an internal panic in the interpreter fails that file instead of
// aborting the whole `zhex test` run (the recovered program is nil, since the
// panic cut the pass short).
func guardedDoctestsChecked(file string, run func() ([]error, *lang.Program)) (failures []error, program *lang.Program) {
	defer func() {
		if rec := recover(); rec != nil {
			failures = []error{lang.TestFailure(file, fmt.Sprintf("internal panic in doctests: %v", rec), "")}
			program = nil
		}
	}()
	return run()
}

// testFile compiles one .test.zhex file: if it declares word test-*() words,
// each matching test runs in isolation; otherwise it falls back to running the
// script-style file as its own process.
func testFile(ctx context.Context, file string, input io.Reader, lowerFilter string, trace bool, rep *testReporter, session *pkgmod.Session) (passedFiles, failedFiles, passedTests, failedTests int) {
	start := time.Now()
	source, err := session.ReadFile(file)
	if err != nil {
		rep.pathFailure(file, err)
		rep.failFile(file, err.Error(), time.Since(start), err.Error())
		return 0, 1, 0, 0
	}
	suite, err := lang.CompileTestFile(file, string(source), session.Resolver(filepath.Dir(file)))
	if err != nil {
		if lowerFilter != "" && !strings.Contains(strings.ToLower(file), lowerFilter) {
			return 0, 0, 0, 0
		}
		if rep.report == "json" {
			if jsonReport, ok := lang.Report(err); ok {
				fmt.Fprintln(rep.diagnostics, jsonReport)
			}
		} else if !rep.pretty {
			fmt.Fprintln(rep.diagnostics, err)
		}
		rep.failFile(file, firstLine(err.Error()), time.Since(start), err.Error())
		return 0, 1, 0, 0
	}
	if suite.Program != nil {
		rep.addWarnings(lang.UnreadWarnings(suite.Program))
	}
	if !suite.Discovered {
		if lowerFilter != "" && !strings.Contains(strings.ToLower(file), lowerFilter) {
			return 0, 0, 0, 0
		}
		if runLegacyTestFile(ctx, file, trace, rep) {
			return 1, 0, 0, 0
		}
		return 0, 1, 0, 0
	}

	var matched []string
	for _, name := range suite.Names() {
		if lowerFilter == "" || strings.Contains(strings.ToLower(file+" :: "+name), lowerFilter) {
			matched = append(matched, name)
		}
	}
	if len(matched) == 0 {
		return 0, 0, 0, 0
	}
	rep.fileHeader(file)
	var traceWriter io.Writer
	if trace {
		traceWriter = rep.diagnostics
	}
	for _, name := range matched {
		res := suite.RunTest(name, input, traceWriter)
		if res.Err == nil {
			rep.passTest(file, name, res.Duration)
			passedTests++
		} else {
			rep.failTest(file, name, res.Duration, res.Err, res.Output)
			failedTests++
		}
	}
	return 0, 0, passedTests, failedTests
}

// legacyTestTimeout bounds one legacy script-style test child process: real
// suites finish in seconds, but a hung child (a plain program in `while true`)
// would otherwise wedge `zhex test` forever, so a generous ten-minute ceiling
// ends it as a failure of that file.
const legacyTestTimeout = 10 * time.Minute

// runLegacyTestFile runs one script-style .test.zhex file as its own process:
// its exit code is the whole contract, and a crash cannot take the runner with it.
func runLegacyTestFile(ctx context.Context, file string, trace bool, rep *testReporter) bool {
	start := time.Now()
	bin, err := testBinary()
	if err != nil {
		if !rep.pretty {
			fmt.Fprintln(rep.diagnostics, err)
		}
		rep.failFile(file, err.Error(), time.Since(start), err.Error())
		return false
	}
	args := []string{"run", file}
	if rep.report == "json" {
		args = append(args, "--report=json")
	}
	if trace {
		args = append(args, "--trace")
	}
	var outBuf, errBuf bytes.Buffer
	ctx, cancel := context.WithTimeout(ctx, legacyTestTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "ZHEX_INTERNAL_LEGACY_TEST=1")
	cmd.Stdout, cmd.Stderr = &outBuf, &errBuf
	runErr := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		// The child was killed at the limit; name the limit, not the signal.
		runErr = fmt.Errorf("test exceeded the %s limit", legacyTestTimeout)
	}
	var exit *exec.ExitError
	if runErr != nil {
		if !errors.As(runErr, &exit) {
			if !rep.pretty {
				fmt.Fprintln(rep.diagnostics, runErr)
			}
			rep.failFile(file, runErr.Error(), time.Since(start), runErr.Error())
			return false
		}
	} else {
		rep.passFile(file, time.Since(start))
		return true
	}
	line := firstLine(errBuf.String())
	if line == "" {
		line = firstLine(outBuf.String())
	}
	if line == "" {
		line = fmt.Sprintf("exit status %d", exit.ExitCode())
	}
	rep.failFile(file, line, time.Since(start), errBuf.String())
	if rep.report == "json" {
		if relayEnvelopes(errBuf.String(), rep.diagnostics) {
			return false
		}
		failure := lang.TestFailure(file, fmt.Sprintf("test file failed with exit status %d: %s", exit.ExitCode(), line), "run zhex test "+file+" to see the failing check")
		if jsonReport, ok := lang.Report(failure); ok {
			fmt.Fprintln(rep.diagnostics, jsonReport)
		}
		return false
	}
	if !rep.pretty {
		fmt.Fprint(rep.diagnostics, errBuf.String())
	}
	return false
}

// relayEnvelopes passes the child's own JSON diagnostic lines through; a
// plain failed check prints none, so false means the runner synthesizes the
// test-failed envelope itself.
func relayEnvelopes(stderrText string, diagnostics io.Writer) bool {
	relayed := false
	for _, line := range strings.Split(stderrText, "\n") {
		if !isDiagnosticEnvelope(line) {
			continue
		}
		fmt.Fprintln(diagnostics, line)
		relayed = true
	}
	return relayed
}

func isDiagnosticEnvelope(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	var env struct {
		Code string `json:"code"`
	}
	return json.Unmarshal([]byte(trimmed), &env) == nil && env.Code != ""
}

// firstLine returns the first non-empty line — the stable first line of a
// diagnostic, or the label a failed check printed.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line != "" {
			return line
		}
	}
	return ""
}

// testGaps lists every public word referenced by no doctest and no test
// file: a word's own doc doctests it, and a test file references it by its
// qualified module name. The list is advisory, but a file that fails to
// compile is reported and fails the run.
func testGaps(doctestFiles, testFiles []string, output, diagnostics io.Writer) int {
	var references strings.Builder
	for _, file := range testFiles {
		source, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		references.Write(source)
	}
	session := pkgmod.NewSession()
	session.EnableFileCache()
	refs := collectWordReferences(references.String())
	failed := 0
	for _, file := range doctestFiles {
		source, err := session.ReadFile(file)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			failed++
			continue
		}
		words, err := lang.PublicWords(file, string(source), session.Resolver(filepath.Dir(file)))
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			failed++
			continue
		}
		module := strings.TrimSuffix(filepath.Base(file), ".zhex")
		for _, w := range words {
			// shortcut: a comment mentioning module.word counts as a reference; match on text when gaps lie
			if w.Doctested || refs[module+"."+w.Name] {
				continue
			}
			fmt.Fprintf(output, "%s: word %s has no doctest and no test file\n", file, w.Name)
		}
	}
	if failed != 0 {
		return 1
	}
	return 0
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

// collectWordReferences indexes every qualified `module.word` token bounded by
// non-identifier bytes in a single linear pass.
func collectWordReferences(text string) map[string]bool {
	refs := make(map[string]bool)
	for i := 0; i < len(text); {
		if !isIdentChar(text[i]) {
			i++
			continue
		}
		modStart := i
		for i < len(text) && isIdentChar(text[i]) {
			i++
		}
		modEnd := i
		if modStart > 0 && text[modStart-1] == '.' {
			continue
		}
		if i < len(text) && text[i] == '.' && i+1 < len(text) && isIdentChar(text[i+1]) {
			j := i + 1
			for j < len(text) && isIdentChar(text[j]) {
				j++
			}
			refs[text[modStart:j]] = true
			i = modEnd
		}
	}
	return refs
}
