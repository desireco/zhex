package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"zhex/internal/lang"
	"zhex/internal/native"
	"zhex/internal/wasm"
	"zhex/internal/zhexrt"
)

func runCmd(args []string, input io.Reader, output, diagnostics io.Writer, signals bool) int {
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
	p, compileErr := lang.CompileModules(file, string(source), newModuleResolver(dir))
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
	resolve := newModuleResolver(filepath.Dir(file))
	if target == "native" {
		if err := native.Compile(file, string(source), outPath, resolve); err != nil {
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
	if err := wasm.Compile(file, string(source), outPath, resolve, skin); err != nil {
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
	failures := lang.RunDoctests(file, string(source), input, io.Discard, newModuleResolver(filepath.Dir(file)))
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
