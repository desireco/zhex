package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"zhex/internal/lang"
	"zhex/internal/laws"
	"zhex/internal/lsp"
	"zhex/internal/native"
	"zhex/internal/pkgmod"
	"zhex/internal/wasm"
	"zhex/internal/zhexrt"
)

// readModule loads a sibling, subfolder, or zhex.mod package module file.
func readModule(dir, name string) (lang.ModuleSource, bool) {
	return pkgmod.Resolver(dir)(name)
}

const usage = "usage: zhex run <file.zhex|-> [--report=text|json] [--trace[=words|count]] [--profile[=json|pprof[=<path>]]] [--heartbeat=<duration>] [--cost] [--needs=<service>,...] [args...] [-- [args...]] (- reads the program from standard input) | zhex bench <file.zhex> [--stdin <file>]... [-n <runs>] [--report=text|json] | zhex compile <file.zhex> [-o <out>] [--target=native|browser|wasi] | zhex get [<source>[@<version>] [as <name>]] | zhex mod init <module-path> | zhex repl [--trace] | zhex doctests <file.zhex> [--report=text|json] | zhex doc <file.zhex|std/<name>> [--report=text|json] | zhex check <path>... [-r|--recursive] [--report=text|json] [--strict] [--needs=<service>,...] | zhex test [path] [--report=text|json] [-k <pattern>] [--trace] [--gaps] [-w|--watch] [-r|--recursive] | zhex laws [-project <laws.json> | -word <w> -requires <r> -expects <e> [-proof <p.lean>] <file.zhex>] [-report=text|json] | zhex errors [code] [--json] | zhex fmt [-w|--write] [--check] [path...] | zhex lsp"

func main() { os.Exit(runWithSignals(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

// run stays signal-free for in-process tests and library-style callers; the
// real CLI entry routes SIGINT/SIGTERM through the cancellation runtime for
// the commands that run user programs.
func run(args []string, input io.Reader, output, diagnostics io.Writer) int {
	return dispatch(args, input, output, diagnostics, false)
}

func runWithSignals(args []string, input io.Reader, output, diagnostics io.Writer) int {
	return dispatch(args, input, output, diagnostics, true)
}

func dispatch(args []string, input io.Reader, output, diagnostics io.Writer, signals bool) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		fmt.Fprintln(output, usage)
		return 0
	}
	if len(args) >= 1 && args[0] == "repl" {
		return replWithSignals(args[1:], input, output, diagnostics, signals)
	}
	if len(args) >= 1 && args[0] == "bench" {
		return benchCmd(args[1:], output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "compile" {
		return compileCmd(args[1:], diagnostics)
	}
	if len(args) >= 1 && args[0] == "get" {
		return getCmd(args[1:], output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "mod" {
		return modCmd(args[1:], output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "doctests" {
		return doctests(args[1:], input, output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "doc" {
		return docCmd(args[1:], output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "check" {
		return checkCommand(args[1:], diagnostics)
	}
	if len(args) >= 1 && args[0] == "test" {
		return testCommand(args[1:], input, output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "errors" {
		return errorsCmd(args[1:], output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "fmt" {
		return fmtCmd(args[1:], input, output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "lsp" {
		return lspCmd(args[1:], input, output, diagnostics)
	}
	if len(args) >= 1 && args[0] == "laws" {
		return lawsCmd(args[1:], output, diagnostics)
	}
	if len(args) < 2 || args[0] != "run" {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	file, report := "", "text"
	var trace, profile, heartbeat, cost io.Writer
	var traceMode lang.TraceMode
	var profileMode lang.ProfileMode
	var pprofOutPath string
	var heartbeatInterval time.Duration
	var programArgs []string
	var allowed []string // nil without --needs
	literal := false
	for _, arg := range args[1:] {
		if literal {
			programArgs = append(programArgs, arg)
			continue
		}
		switch {
		case arg == "--":
			literal = true
		case arg == "--report=text" || arg == "--report=json":
			report = strings.TrimPrefix(arg, "--report=")
		case strings.HasPrefix(arg, "--report="):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case arg == "--trace" || arg == "--trace=all":
			trace = diagnostics
			traceMode = lang.TraceAll
		case arg == "--trace=words":
			trace = diagnostics
			traceMode = lang.TraceWords
		case arg == "--trace=count":
			trace = diagnostics
			traceMode = lang.TraceCount
		case strings.HasPrefix(arg, "--trace="):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case arg == "--profile" || arg == "--profile=text":
			profile = diagnostics
			profileMode = lang.ProfileText
		case arg == "--profile=json":
			profile = diagnostics
			profileMode = lang.ProfileJSON
		case arg == "--profile=pprof":
			profile = diagnostics
			profileMode = lang.ProfilePprof
		case strings.HasPrefix(arg, "--profile=pprof="):
			pprofOutPath = strings.TrimPrefix(arg, "--profile=pprof=")
			if pprofOutPath == "" {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			profileMode = lang.ProfilePprof
		case strings.HasPrefix(arg, "--profile="):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case strings.HasPrefix(arg, "--heartbeat="):
			d, ok := parseHeartbeatDuration(strings.TrimPrefix(arg, "--heartbeat="))
			if !ok {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			heartbeat = diagnostics
			heartbeatInterval = d
		case strings.HasPrefix(arg, "--needs="):
			var problem error
			if allowed, problem = lang.ParseServices(strings.TrimPrefix(arg, "--needs=")); problem != nil {
				fmt.Fprintln(diagnostics, problem)
				return 2
			}
		case arg == "--cost":
			cost = diagnostics
		case strings.HasPrefix(arg, "--"):
			fmt.Fprintln(diagnostics, usage)
			if file != "" {
				fmt.Fprintf(diagnostics, "hint: to pass %s to the program, put it after --\n", arg)
			}
			return 2
		case file == "":
			file = arg
		default:
			programArgs = append(programArgs, arg)
		}
	}
	if file == "" {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	stdinProgram := file == "-"
	if !stdinProgram {
		file = resolveRunFile(file)
		if strings.HasSuffix(file, ".test.zhex") && os.Getenv("ZHEX_INTERNAL_LEGACY_TEST") != "1" {
			fmt.Fprintf(diagnostics, "%s is a test file; run it with:\n  zhex test %s\n", file, file)
			return 2
		}
	}
	var pprofFile *os.File
	if pprofOutPath != "" {
		var perr error
		pprofFile, perr = os.Create(pprofOutPath)
		if perr != nil {
			return reportPathFailure(report, diagnostics, lang.OutputUnwritable(pprofOutPath, perr), perr)
		}
		defer pprofFile.Close()
		profile = pprofFile
	}
	var source []byte
	var err error
	if stdinProgram {
		source, err = io.ReadAll(input)
	} else {
		source, err = os.ReadFile(file)
	}
	if err != nil {
		return reportPathFailure(report, diagnostics, lang.SourceUnreadable(file, err), err)
	}
	dir := filepath.Dir(file)
	var cancel *zhexrt.Cancel
	var stopSignals func()
	if signals && os.Getenv("ZHEX_INTERNAL_LEGACY_TEST") != "1" {
		cancel = zhexrt.NewCancel()
		stopSignals = zhexrt.InstallSignals(cancel)
		defer func() {
			if stopSignals != nil {
				stopSignals()
			}
		}()
	}
	// The run checks the whole program first. A plain run stays quiet: its
	// user cannot change a warning a script wrote, so only --report=json
	// carries the unread-name warnings, as JSON lines before the run.
	resolve := func(name string) (lang.ModuleSource, bool) {
		return readModule(dir, name)
	}
	p, compileErr := lang.CompileModules(file, string(source), resolve)
	if compileErr == nil && allowed != nil {
		compileErr = lang.WithinNeeds(p, allowed)
	}
	if compileErr != nil {
		err = compileErr
	} else {
		if report == "json" {
			for _, warning := range lang.UnreadWarnings(p) {
				if line, ok := lang.Report(warning); ok {
					fmt.Fprintln(diagnostics, line)
				}
			}
		}
		err = p.RunWithOptions(input, output, lang.RunOptions{
			Trace:             trace,
			TraceMode:         traceMode,
			TraceReportJSON:   report == "json",
			Profile:           profile,
			ProfileMode:       profileMode,
			Heartbeat:         heartbeat,
			HeartbeatInterval: heartbeatInterval,
			Cost:              cost,
			CostJSON:          report == "json",
			Args:              programArgs,
			Diagnostics:       diagnostics,
			Cancel:            cancel,
		})
	}
	if stopSignals != nil {
		stopSignals()
		stopSignals = nil
	}
	if err != nil {
		var exit *lang.ExitError
		if errors.As(err, &exit) {
			return exit.Status
		}
		if report == "json" {
			if jsonReport, ok := lang.Report(err); ok {
				fmt.Fprintln(diagnostics, jsonReport)
				return 1
			}
		}
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}

// reportPathFailure prints a failure on a path the command names — a file
// it could not read or create. Under --report=json it is the envelope of
// the failure's code; otherwise the operating system's line, as before.
func reportPathFailure(report string, diagnostics io.Writer, failure, cause error) int {
	if report == "json" {
		if jsonReport, ok := lang.Report(failure); ok {
			fmt.Fprintln(diagnostics, jsonReport)
			return 1
		}
	}
	fmt.Fprintln(diagnostics, cause)
	return 1
}

func resolveRunFile(path string) string {
	if strings.HasSuffix(path, ".zhex") {
		return path
	}
	if _, err := os.Stat(path); err == nil {
		return path
	}
	candidate := path + ".zhex"
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate
	}
	return path
}

func parseHeartbeatDuration(raw string) (time.Duration, bool) {
	if raw == "" {
		return 0, false
	}
	if d, err := time.ParseDuration(raw); err == nil {
		return d, d > 0
	}
	if secs, err := strconv.ParseFloat(raw, 64); err == nil && secs > 0 {
		return time.Duration(secs * float64(time.Second)), true
	}
	return 0, false
}

// compileCmd implements `zhex compile <file.zhex> [-o <out>]
// [--target=native|browser|wasi]`: the native target, the default, emits a
// Go program directory (main.go, go.mod, zhexrt) and builds it with the
// Go toolchain, or writes the sources with a build instruction when go is
// absent; the wasm targets check, emit WAT, and assemble with wasm-tools
// into one artifact. An output named .wasm needs one of those two, or it
// would become a folder. Checker errors render exactly as run's; a missing wasm-tools
// prints the pinned missing-tool diagnostic; either way no artifact is
// written.
func compileCmd(args []string, diagnostics io.Writer) int {
	file, outPath := "", ""
	skin := lang.WatSkinBrowser
	target := ""
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "-o":
			if i+1 >= len(args) || outPath != "" {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			i++
			outPath = args[i]
		case arg == "--target=browser":
			target, skin = "browser", lang.WatSkinBrowser
		case arg == "--target=wasi":
			target, skin = "wasi", lang.WatSkinWASI
		case arg == "--target=native":
			target = "native"
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case file == "":
			file = arg
		default:
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
	}
	if file == "" {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	if target == "" {
		if strings.HasSuffix(outPath, ".wasm") {
			fmt.Fprintf(diagnostics, "%s names a WebAssembly module, and zhex compile makes a native program unless a target is given\n", outPath)
			fmt.Fprintln(diagnostics, "hint: add --target=browser or --target=wasi, or name a folder without .wasm")
			return 2
		}
		target = "native"
	}
	if outPath == "" {
		if target == "native" {
			outPath = strings.TrimSuffix(file, ".zhex")
		} else if strings.HasSuffix(file, ".zhex") {
			outPath = strings.TrimSuffix(file, ".zhex") + ".wasm"
		} else {
			outPath = file + ".wasm"
		}
	}
	source, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	dir := filepath.Dir(file)
	if target == "native" {
		if err := native.Compile(file, string(source), outPath, func(name string) (lang.ModuleSource, bool) {
			return readModule(dir, name)
		}); err != nil {
			var missing *native.MissingToolError
			if errors.As(err, &missing) {
				// the sources are written; the toolchain is the only thing missing
				fmt.Fprintln(diagnostics, err)
				return 0
			}
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		return 0
	}
	if err := wasm.Compile(file, string(source), outPath, func(name string) (lang.ModuleSource, bool) {
		return readModule(dir, name)
	}, skin); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}

// doctests runs the ## > examples in a file's word docs. Each failing
// doctest prints its diagnostic — one JSON line each with --report=json —
// and any failure exits 1; passing doctests print nothing.
func doctests(args []string, input io.Reader, output, diagnostics io.Writer) int {
	file, report := "", "text"
	for _, arg := range args {
		switch {
		case arg == "--report=text" || arg == "--report=json":
			report = strings.TrimPrefix(arg, "--report=")
		case strings.HasPrefix(arg, "--"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case file == "":
			file = arg
		default:
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
	}
	if file == "" {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	source, err := os.ReadFile(file)
	if err != nil {
		return reportPathFailure(report, diagnostics, lang.SourceUnreadable(file, err), err)
	}
	dir := filepath.Dir(file)
	failures := lang.RunDoctests(file, string(source), input, io.Discard, func(name string) (lang.ModuleSource, bool) {
		return readModule(dir, name)
	})
	for _, failure := range failures {
		if report == "json" {
			if jsonReport, ok := lang.Report(failure); ok {
				fmt.Fprintln(diagnostics, jsonReport)
				continue
			}
		}
		fmt.Fprintln(diagnostics, failure)
	}
	if len(failures) != 0 {
		return 1
	}
	return 0
}

// docCmd renders the public words and consts of a file, or of a shipped
// std/<name> module, as Markdown on stdout, or as JSON under --report=json.
// Undocumented public declarations are advisory report lines on stderr; the
// command still exits 0. Read and compile errors exit 1, bad usage exits 2.
func docCmd(args []string, output, diagnostics io.Writer) int {
	report := "text"
	var paths []string
	for _, arg := range args {
		switch {
		case arg == "--report=text" || arg == "--report=json":
			report = strings.TrimPrefix(arg, "--report=")
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		default:
			paths = append(paths, arg)
		}
	}
	if len(paths) != 1 {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	file, source, ok := docSource(paths[0], diagnostics)
	if !ok {
		return 1
	}
	dir := filepath.Dir(file)
	render := lang.DocMarkdown
	if report == "json" {
		render = lang.DocJSON
	}
	rendered, gaps, err := render(file, source, func(name string) (lang.ModuleSource, bool) {
		return readModule(dir, name)
	})
	if err != nil {
		printCheckDiagnostic(report, diagnostics, err)
		return 1
	}
	fmt.Fprint(output, rendered)
	for _, gap := range gaps {
		fmt.Fprintf(diagnostics, "%s: %s %s has no doc\n", file, gap.Kind, gap.Name)
	}
	return 0
}

// docSource loads what zhex doc was asked for. std/<name> is the embedded
// module, as in use std/<name>; anything else is a file. A failure is
// reported on diagnostics.
func docSource(arg string, diagnostics io.Writer) (path, source string, ok bool) {
	name, std := strings.CutPrefix(arg, "std/")
	std = std && !strings.HasSuffix(name, ".zhex")
	if std {
		if module, shipped := lang.StdModule(name); shipped {
			return module.Path, module.Source, true
		}
	}
	data, err := os.ReadFile(arg)
	switch {
	case err == nil:
		return arg, string(data), true
	case std && errors.Is(err, fs.ErrNotExist):
		message, hint := lang.StdModuleMissing(name)
		fmt.Fprintf(diagnostics, "%s\nhint: %s\n", message, hint)
	default:
		fmt.Fprintln(diagnostics, err)
	}
	return "", "", false
}

// errorDoc is one catalog entry in `zhex errors --json` output.
type errorDoc struct {
	Code string `json:"code"`
	Text string `json:"text"`
	URL  string `json:"url"`
}

// errorsCmd implements `zhex errors [code] [--json]`: the repair guide
// shipped inside the binary. It renders no content of its own — the
// entries come from the same go:embed catalog the diagnostics raise
// codes from, so the guide cannot drift from the tool. An unknown code
// exits 1 suggesting the closest catalog code; malformed invocations
// are usage errors.
func errorsCmd(args []string, output, diagnostics io.Writer) int {
	code, asJSON := "", false
	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case code == "":
			code = arg
		default:
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
	}
	entries := lang.CatalogEntries()
	if asJSON {
		if code != "" {
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
		docs := make([]errorDoc, len(entries))
		for i, entry := range entries {
			docs[i] = errorDoc{Code: entry.Code, Text: entry.Text, URL: lang.Code(entry.Code).DocsURL()}
		}
		out, err := json.Marshal(docs)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		fmt.Fprintln(output, string(out))
		return 0
	}
	if code == "" {
		fmt.Fprintf(output, "%d diagnostic codes — full entry: zhex errors <code> — %s\n", len(entries), zhexrt.DocsBaseURL)
		for _, entry := range entries {
			fmt.Fprintf(output, "%s  %s\n", entry.Code, entry.FirstSentence())
		}
		return 0
	}
	for _, entry := range entries {
		if entry.Code != code {
			continue
		}
		fmt.Fprintln(output, entry.Code)
		fmt.Fprintln(output, entry.Text)
		fmt.Fprintln(output, "learn: "+lang.Code(entry.Code).DocsURL())
		return 0
	}
	fmt.Fprintf(diagnostics, "unknown code %q\n", code)
	if hint := lang.CodeHint(code); hint != "" {
		fmt.Fprintln(diagnostics, "hint: "+hint)
	}
	return 1
}

// repl reads entries from input until EOF. A first line whose compile is
// incomplete (a block header without its indented body) collects lines until
// a blank one; the whole buffer is then one entry.
func repl(args []string, input io.Reader, output, diagnostics io.Writer) int {
	return replWithSignals(args, input, output, diagnostics, false)
}

func replWithSignals(args []string, input io.Reader, output, diagnostics io.Writer, signals bool) int {
	var trace io.Writer
	for _, arg := range args {
		if arg != "--trace" {
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
		trace = diagnostics
	}
	reader, ok := input.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(input)
	}
	editor := newReplEditor(input, reader, output)
	var programInput io.Reader = reader
	if editor != nil {
		programInput = &replProgramInput{editor: editor}
	}
	session := lang.NewSession(programInput, output, trace, func(name string) (lang.ModuleSource, bool) {
		return readModule(".", name)
	})
	session.SetRawInput(reader, input == os.Stdin)
	session.SetDiagnostics(diagnostics)
	defer session.Close()
	var cancel *zhexrt.Cancel
	if signals {
		cancel = zhexrt.NewCancel()
		// The interactive editor owns the terminal reader synchronously: keep
		// program read-line off the line pump so an abandoned read cannot race
		// the editor for the terminal, while still honoring pending
		// cancellations, Ctrl-C at raw-mode prompts, and waits that never touch
		// the terminal (duration.sleep), which wake on a signal. Piped sessions
		// share one interruptible pump across prompts and programs.
		session.SetCancel(cancel)
		if editor != nil {
			session.SetSynchronousInput()
			programInput.(*replProgramInput).cancel = cancel
		}
	}
	enterEntry := func(source string) (string, error) {
		if cancel == nil {
			return session.Enter(source)
		}
		stop := zhexrt.InstallSignals(cancel)
		defer func() {
			stop()
			// A signal arriving just as an entry finishes must not leak a
			// pending cancellation into the next entry.
			cancel.Consume()
		}()
		return session.Enter(source)
	}
	if _, err := enterEntry("word bye() -> Unit\n    console.exit(0)\n"); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	fmt.Fprintln(output, "Zhex REPL — end multi-line entries with a blank line; bye() or Ctrl-D exits.")
	buffer, pending := "", false
	blockPending, openDelimiter := false, false
	listWords := func() {
		if words := session.Words(); len(words) == 0 {
			fmt.Fprintln(output, "no words defined")
		} else {
			for _, word := range words {
				fmt.Fprintln(output, word)
			}
		}
	}
	enter := func() (int, bool) {
		if buffer == "bye\n" {
			buffer = "bye()\n" // like words, bye alone is a command of the REPL
		}
		echo, err := enterEntry(buffer)
		if err != nil {
			var exit *lang.ExitError
			if errors.As(err, &exit) {
				return exit.Status, true
			}
			fmt.Fprintln(diagnostics, err)
			return 0, false
		}
		if echo != "" {
			fmt.Fprintln(output, echo)
		}
		return 0, false
	}
	for {
		prompt := map[bool]string{true: "....> ", false: "zhex> "}[pending]
		var line string
		var err error
		if editor != nil {
			indent := 0
			if pending {
				indent = continuationIndent(buffer)
			}
			var cancelled bool
			line, cancelled, err = editor.readLine(prompt, indent, false)
			if cancelled {
				fmt.Fprintln(output, "^C")
				buffer, pending, blockPending, openDelimiter = "", false, false, false
				continue
			}
		} else {
			fmt.Fprint(output, prompt)
			line, err = session.ReadLine()
		}
		if err != nil {
			// Preserve the existing block-EOF behavior. Piped unclosed
			// delimiters receive a diagnostic, including a final partial line.
			line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			candidate := line + "\n"
			if pending {
				candidate = buffer + candidate
			}
			_, cerr := lang.Compile("repl", candidate)
			if editor == nil {
				if _, open := lang.DelimiterIndent(candidate, cerr); open {
					fmt.Fprintln(diagnostics, cerr)
					return 0
				}
				if pending && openDelimiter && !blockPending && !lang.IsIncomplete(cerr) {
					buffer = candidate
					if status, exited := enter(); exited {
						return status
					}
					return 0
				}
			}
			switch {
			case pending || line == "":
			case line == "words":
				listWords()
			case lang.IsIncomplete(cerr):
			default:
				buffer = line + "\n"
				if status, exited := enter(); exited {
					return status
				}
			}
			return 0
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if pending {
			blank := line == "" || (editor != nil && strings.Trim(line, " ") == "")
			if !blank && line == "words" && commentOnly(buffer) {
				// A held comment line must not swallow the words command.
				buffer, pending, blockPending = "", false, false
				listWords()
				continue
			}
			if !blank || openDelimiter {
				buffer += line + "\n"
				if commentOnly(buffer) {
					continue
				}
				_, cerr := lang.Compile("repl", buffer)
				_, openDelimiter = lang.DelimiterIndent(buffer, cerr)
				if openDelimiter || blockPending {
					continue
				}
				if lang.IsIncomplete(cerr) {
					blockPending = true
					continue
				}
				pending = false
			} else {
				// A blank line submits the pending entry; the extra newline
				// lets an empty collect header compile as the empty block.
				buffer += "\n"
				pending, blockPending = false, false
			}
		} else {
			if line == "" {
				continue
			}
			if line == "words" {
				listWords()
				continue
			}
			buffer = line + "\n"
			if commentOnly(buffer) {
				// A comment line cannot complete an entry; hold it so a ##
				// doc block shares its entry with the word it documents.
				pending, openDelimiter = true, false
				continue
			}
			if _, cerr := lang.Compile("repl", buffer); lang.IsIncomplete(cerr) {
				_, openDelimiter = lang.DelimiterIndent(buffer, cerr)
				blockPending = !openDelimiter
				pending = true
				continue
			}
		}
		if status, exited := enter(); exited {
			return status
		}
	}
}

// commentOnly reports whether source holds only comment lines; such an entry
// cannot stand alone, so the loop holds it pending for the line that follows.
func commentOnly(source string) bool {
	comments := false
	for _, line := range strings.Split(source, "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(strings.TrimLeft(line, " "), "#") {
			return false
		}
		comments = true
	}
	return comments
}

// fmtCmd implements `zhex fmt [-w|--write] [--check] [path...]`.
func fmtCmd(args []string, input io.Reader, output, diagnostics io.Writer) int {
	write := false
	check := false
	var paths []string
	for _, arg := range args {
		switch {
		case arg == "-w" || arg == "--write":
			write = true
		case arg == "--check":
			check = true
		case arg == "-":
			paths = append(paths, arg)
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		default:
			paths = append(paths, arg)
		}
	}
	if write && check {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}

	formatStdin := func() (changed bool, code int) {
		raw, err := io.ReadAll(input)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return false, 1
		}
		formatted, err := lang.Format("<stdin>", string(raw))
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return false, 1
		}
		if check {
			return formatted != string(raw), 0
		}
		fmt.Fprint(output, formatted)
		return false, 0
	}

	if len(paths) == 0 {
		changed, code := formatStdin()
		if code != 0 {
			return code
		}
		if check && changed {
			return 1
		}
		return 0
	}

	type target struct {
		path  string
		stdin bool
		mode  fs.FileMode
	}
	var targets []target
	for _, p := range paths {
		if p == "-" {
			targets = append(targets, target{path: "-", stdin: true})
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		if !info.IsDir() {
			targets = append(targets, target{path: p, mode: info.Mode().Perm()})
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(path, ".zhex") {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			targets = append(targets, target{path: path, mode: fi.Mode().Perm()})
			return nil
		})
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
	}

	changed := false
	for _, t := range targets {
		if t.stdin {
			c, code := formatStdin()
			if code != 0 {
				return code
			}
			if c {
				changed = true
			}
			continue
		}
		raw, err := os.ReadFile(t.path)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		formatted, err := lang.Format(t.path, string(raw))
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		differs := formatted != string(raw)
		if check {
			if differs {
				fmt.Fprintln(output, t.path)
				changed = true
			}
		} else if write {
			if differs {
				mode := t.mode
				if mode == 0 {
					mode = 0644
				}
				if err := os.WriteFile(t.path, []byte(formatted), mode); err != nil {
					fmt.Fprintln(diagnostics, err)
					return 1
				}
			}
		} else {
			fmt.Fprint(output, formatted)
		}
	}
	if check && changed {
		return 1
	}
	return 0
}

func lspCmd(args []string, input io.Reader, output, diagnostics io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	exitWithoutShutdown, err := lsp.NewServer(input, output).Serve()
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	if exitWithoutShutdown {
		return 1
	}
	return 0
}

func lawsCmd(args []string, output, diagnostics io.Writer) int {
	if err := laws.Run(args, output, diagnostics); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}
