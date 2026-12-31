package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"zhex/internal/lang"
	"zhex/internal/pkgmod"
)

// checkCommand implements `zhex check <path>... [-r|--recursive]
// [--report=text|json] [--strict] [--needs=<service>,...]`: it checks files
// and folders' .zhex files without running anything. Errors read as `zhex run` prints them;
// warnings print in the same form with `warning:` before the message.
// Status is 0 with no error (warnings or not), 1 with an error — or with a
// warning under --strict — and 2 for wrong usage.
func checkCommand(args []string, diagnostics io.Writer) int {
	var paths []string
	recursive, strict := false, false
	report := "text"
	var allowed []string // nil without --needs
	for _, arg := range args {
		switch {
		case strings.HasPrefix(arg, "--needs="):
			var problem error
			if allowed, problem = lang.ParseServices(strings.TrimPrefix(arg, "--needs=")); problem != nil {
				fmt.Fprintln(diagnostics, problem)
				return 2
			}
		case arg == "--report=text" || arg == "--report=json":
			report = strings.TrimPrefix(arg, "--report=")
		case arg == "-r" || arg == "--recursive":
			recursive = true
		case arg == "--strict":
			strict = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		default:
			paths = append(paths, arg)
		}
	}
	if len(paths) == 0 {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}

	var files []string
	seen := map[string]bool{}
	addFile := func(file string) {
		if !seen[file] {
			seen[file] = true
			files = append(files, file)
		}
	}
	status := 0
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			if reportPathFailure(report, diagnostics, lang.SourceUnreadable(path, err), err) != 0 {
				status = 1
			}
			continue
		}
		if !info.IsDir() {
			if !strings.HasSuffix(path, ".zhex") {
				fmt.Fprintf(diagnostics, "%s is not a .zhex file\n", path)
				status = 1
				continue
			}
			addFile(path)
			continue
		}
		found, err := discoverCheckFiles(path, recursive)
		if err != nil {
			if reportPathFailure(report, diagnostics, lang.SourceUnreadable(path, err), err) != 0 {
				status = 1
			}
			continue
		}
		for _, file := range found {
			addFile(file)
		}
	}
	sort.Strings(files)

	session := pkgmod.NewSession()
	session.EnableFileCache()
	printed := map[string]bool{}
	for _, file := range files {
		source, err := session.ReadFile(file)
		if err != nil {
			if reportPathFailure(report, diagnostics, lang.SourceUnreadable(file, err), err) != 0 {
				status = 1
			}
			continue
		}
		p, err := lang.CompileModules(file, string(source), session.Resolver(filepath.Dir(file)))
		if err == nil && allowed != nil {
			err = lang.WithinNeeds(p, allowed)
		}
		if err != nil {
			status = 1
			printCheckDiagnostic(report, diagnostics, err)
			continue
		}
		for _, warning := range lang.UnreadWarnings(p) {
			info, ok := lang.UnwrapDiagnostic(warning)
			if !ok {
				continue
			}
			key := fmt.Sprintf("%s:%d:%d:%s", info.File, info.Line, info.Column, info.Message)
			if printed[key] {
				continue
			}
			printed[key] = true
			printCheckDiagnostic(report, diagnostics, warning)
			if strict {
				status = 1
			}
		}
	}
	return status
}

// printCheckDiagnostic prints one diagnostic as `zhex run` does, or as one
// JSON line under --report=json.
func printCheckDiagnostic(report string, diagnostics io.Writer, err error) {
	if report == "json" {
		if line, ok := lang.Report(err); ok {
			fmt.Fprintln(diagnostics, line)
			return
		}
	}
	fmt.Fprintln(diagnostics, err)
}

// discoverCheckFiles collects the .zhex files under root, skipping the
// folders `zhex test` skips; without recursive only files directly inside
// root are collected.
func discoverCheckFiles(root string, recursive bool) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && (!recursive || skippedFolders[entry.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".zhex") {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}
