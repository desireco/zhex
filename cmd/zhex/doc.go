package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"zhex/internal/lang"
)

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
	render := lang.DocMarkdown
	if report == "json" {
		render = lang.DocJSON
	}
	rendered, gaps, err := render(file, source, newModuleResolver(filepath.Dir(file)))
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
