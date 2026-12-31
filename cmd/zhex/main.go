package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"zhex/internal/lang"
	"zhex/internal/laws"
	"zhex/internal/lsp"
	"zhex/internal/pkgmod"
)

const usage = "usage: zhex run <file.zhex|-> [--report=text|json] [--trace[=all|words|count]] [--profile[=text|json|pprof[=<path>]]] [--heartbeat=<duration>] [--cost] [--needs=<service>,...] [args...] [-- [args...]] (- reads the program from standard input) | zhex bench <file.zhex> [--stdin <file>]... [-n <runs>] [--report=text|json] | zhex compile <file.zhex> [-o <out>] [--target=native|browser|wasi] | zhex get [<source>[@<version>] [as <name>]] | zhex mod init <module-path> | zhex repl [--trace] | zhex doctests <file.zhex> [--report=text|json] | zhex doc <file.zhex|std/<name>> [--report=text|json] | zhex check <path>... [-r|--recursive] [--report=text|json] [--strict] [--needs=<service>,...] | zhex test [path] [--report=text|json] [-k <pattern>] [--trace] [--gaps] [-w|--watch] [-r|--recursive] [-wr|-rw] | zhex laws [-project <laws.json> | -word <w> -requires <r> -expects <e> [-proof <p.lean>] <file.zhex>] [-library <dir>] [-keep-artifacts] [-report=text|json] (bare `zhex laws` reads ./laws.json if present) | zhex errors [code] [--json] | zhex fmt [-w|--write] [--check] [path...] | zhex lsp"

// newModuleResolver builds one pkgmod.Resolver per command invocation so
// zhex.mod discovery and parsing happen once instead of on every import.
func newModuleResolver(dir string) func(string) (lang.ModuleSource, bool) {
	return pkgmod.Resolver(dir)
}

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
	return runCmd(args, input, output, diagnostics, signals)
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

func lspCmd(args []string, input io.Reader, output, diagnostics io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	srv := lsp.NewServer(input, output)
	srv.SetDebounceDelay(40 * time.Millisecond)
	exitWithoutShutdown, err := srv.Serve()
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
