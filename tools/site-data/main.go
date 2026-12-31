package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"zhex/internal/lang"
)

type Example struct {
	ID, Title, Description string
	Group                  string
	Source, Input, Output  string
	Highlighted            string
	Command, SourceURL     string
	// Stdin is the raw manifest input, trailing newline included; Input is
	// the trimmed display value.
	Stdin string
	// InputKind names what the run panel's box expects — "none" (the
	// program reads nothing), "int" (InputLines integer lines), or "text"
	// (InputLines lines of text) — and InputHint is the short human
	// description rendered under the Program input label.
	InputKind  string
	InputLines int
	InputHint  string
	// Wasm is the compiled artifact's relative URL when the example is in
	// the compiled subset, and WasmNote the fence diagnostic message when it
	// is not; the -wasm pass sets them.
	Wasm, WasmNote string
	// File labels the entry source's code block; Modules stacks labeled
	// library files under it when the example spans several files.
	File    string
	Modules []ExampleModule
}

// ExampleModule is one labeled secondary source beside the entry file.
type ExampleModule struct {
	File, Source, URL string
	Highlighted       string
}

// Demo is one demos-page program: the demo is not an examples-page card, so
// it carries no source or run panel — the demos page replays Output's frames
// from the compiled artifact client-side. Title and Blurb head the player;
// Stdin is always empty today; the field travels with the data so a future
// demo can read input.
type Demo struct {
	ID     string
	Group  string
	Title  string
	Blurb  string
	Wasm   string
	Stdin  string
	Output string
}

// AocDay is one Advent of Code day on the AoC page (#126): a run panel
// mounts only on a part1 or solved day, backed by Wasm with the Go oracle's
// sample stdout in Output (#128) — or, for an out-of-subset solution, by the
// WasmNote fence diagnostic naming the construct.
type AocDay struct {
	Year            int
	Day             int
	Title           string
	Outline         string
	OfficialURL     string
	Status          string // empty | working | part1 | solved
	Sample          string // sample input path, relative to aoc/<year>/
	ExpectedAnswers []string
	// Stdin is the sample's raw contents — the run panel's prefill and the
	// oracle run's stdin — empty until the day has a sample.
	Stdin string
	// Output is the Go oracle's sample stdout for a part1 or solved day; the
	// build gate compares the browser run's bytes against it.
	Output string
	// Code is the day's source (dayNN.zhex, words plus the main entry word)
	// highlighted for the page; the "Show solution" reveal renders it after
	// the run panel (#171, one block per day since #176).
	Code string
	// TestFile, TestCode, and TestOutput carry the companion dayNN.test.zhex
	// file when present: loadAoc runs the suite at build time and highlights
	// its source beside the solution.
	TestFile   string `json:",omitempty"`
	TestCode   string `json:",omitempty"`
	TestOutput string `json:",omitempty"`
	// Wasm is the compiled artifact's relative URL and WasmNote the fence
	// diagnostic message, matching Example's fields; both stay empty until
	// a day compiles.
	Wasm, WasmNote string
	// InputKind names what the day's run panel input box expects, matching
	// Example's kind vocabulary.
	InputKind string
}

type pageData struct {
	Manifesto Manifesto
	Examples  []Example
	Demos     []Demo
	Aoc       []AocDay
	Roadmap   Roadmap
	Catalog   []CatalogEntry
}

// CatalogEntry is one stable diagnostic code with its catalog prose; the
// source of truth is the embedded catalog in internal/lang.
type CatalogEntry struct {
	Code, Text string
}

// loadCatalog splits the language's catalog markdown into one entry per
// "## code" section, skipping the intro that precedes the first section.
func loadCatalog() ([]CatalogEntry, error) {
	sections := strings.Split(strings.TrimSpace(lang.CatalogMarkdown()), "\n## ")
	var entries []CatalogEntry
	for i, section := range sections {
		if i == 0 {
			continue
		}
		code, text, _ := strings.Cut(section, "\n")
		entries = append(entries, CatalogEntry{strings.TrimSpace(code), strings.TrimSpace(text)})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("diagnostic catalog has no sections")
	}
	return entries, nil
}

func main() {
	wasmDir := flag.String("wasm", "", "compile each example's browser WebAssembly artifact into this directory")
	flag.Parse()
	data, err := loadExamples(".")
	if err == nil {
		data.Demos, err = loadDemos(".")
	}
	if err == nil {
		data.Aoc, err = loadAoc(".")
	}
	if err == nil {
		data.Roadmap, err = readRoadmap("ROADMAP.md")
	}
	if err == nil {
		var source []byte
		source, err = os.ReadFile("docs/manifesto.md")
		if err == nil {
			data.Manifesto, err = loadManifesto(source)
		}
	}
	if err == nil {
		data.Catalog, err = loadCatalog()
	}
	if err == nil && *wasmDir != "" {
		err = compileExamples(&data, *wasmDir)
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(data)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// validateSpec enforces the run-panel declaration: the kind must classify
// the row and agree with the stdin it pairs with; the page validates the
// box against it, so a wrong declaration would teach visitors the wrong
// entry.
func validateSpec(spec exampleSpec) error {
	if spec.kind != "none" && spec.kind != "int" && spec.kind != "text" {
		return fmt.Errorf("example %s: kind must be none, int, or text", spec.id)
	}
	if spec.kind != "none" && spec.hint == "" {
		return fmt.Errorf("example %s: kind %s needs a hint", spec.id, spec.kind)
	}
	if spec.kind != "none" && spec.lines < 1 {
		return fmt.Errorf("example %s: kind %s needs at least one line", spec.id, spec.kind)
	}
	if stdinLines := strings.Count(spec.input, "\n"); (spec.kind == "none" && stdinLines != 0) || (spec.kind != "none" && stdinLines != spec.lines) {
		return fmt.Errorf("example %s: stdin %q disagrees with kind %s of %d lines", spec.id, spec.input, spec.kind, spec.lines)
	}
	return nil
}

// runPool runs non-serial indices across a bounded worker pool
// (runtime.GOMAXPROCS(0)), waits for them, then runs serial indices one by
// one, returning the lowest-index error for deterministic failure reporting.
func runPool(n int, isSerial func(int) bool, run func(int) error) error {
	if n == 0 {
		return nil
	}
	errs := make([]error, n)
	var parallel []int
	var serial []int
	for i := range n {
		if isSerial(i) {
			serial = append(serial, i)
		} else {
			parallel = append(parallel, i)
		}
	}
	if len(parallel) > 0 {
		workers := runtime.GOMAXPROCS(0)
		if workers < 1 {
			workers = 1
		}
		if workers > len(parallel) {
			workers = len(parallel)
		}
		var next atomic.Int64
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					pos := int(next.Add(1) - 1)
					if pos >= len(parallel) {
						return
					}
					idx := parallel[pos]
					errs[idx] = run(idx)
				}
			}()
		}
		wg.Wait()
	}
	for _, idx := range serial {
		errs[idx] = run(idx)
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// usesEnvLoad conservatively reports whether a program or any of its sibling
// modules references env.load, the only builtin that mutates process env.
func usesEnvLoad(path, source string) bool {
	if strings.Contains(source, "env.load") {
		return true
	}
	deps := map[string]bool{path: true}
	if err := moduleDeps(path, source, deps); err != nil {
		return true
	}
	for dep := range deps {
		if dep == path {
			continue
		}
		b, err := os.ReadFile(dep)
		if err == nil && strings.Contains(string(b), "env.load") {
			return true
		}
	}
	return false
}

func loadExamples(root string) (pageData, error) {
	type preparedExample struct {
		spec     exampleSpec
		kind     string
		hint     string
		filename string
		path     string
		source   string
		serial   bool
	}
	prepared := make([]preparedExample, len(exampleSpecs))
	for i, spec := range exampleSpecs {
		if err := validateSpec(spec); err != nil {
			return pageData{}, err
		}
		kind, hint := spec.kind, spec.hint
		if kind == "none" {
			hint = "No input — this example is self-contained"
		}
		filename := spec.id + ".zhex"
		path := filepath.Join(root, "examples", filename)
		source, err := os.ReadFile(path)
		if err != nil {
			return pageData{}, fmt.Errorf("read example %s: %w", filename, err)
		}
		src := string(source)
		prepared[i] = preparedExample{
			spec:     spec,
			kind:     kind,
			hint:     hint,
			filename: filename,
			path:     path,
			source:   src,
			serial:   usesEnvLoad(path, src),
		}
	}
	examples := make([]Example, len(prepared))
	err := runPool(len(prepared), func(i int) bool {
		return prepared[i].serial
	}, func(i int) error {
		p := prepared[i]
		spec, filename, path := p.spec, p.filename, p.path
		bound := runBoundedNoEnv
		if p.serial {
			bound = runBounded
		}
		// Modules resolve as sibling files next to the entry, the rule the
		// interpreter applies; single-file examples never call the resolver.
		resolve := resolveSibling(path)
		var output bytes.Buffer
		runArgs := make([]string, len(spec.args))
		for j, arg := range spec.args {
			runArgs[j] = filepath.Join(root, arg)
		}
		command := "zhex run examples/" + filename
		for _, arg := range spec.args {
			command += " " + arg
		}
		if strings.HasSuffix(filename, ".test.zhex") {
			suite, err := lang.CompileTestFile(filename, p.source, resolve)
			if err != nil {
				return fmt.Errorf("compile website test example %s: %w", filename, err)
			}
			if suite.Discovered {
				command = "zhex test examples/" + filename
				passed := 0
				err := bound(command, func() error {
					for _, name := range suite.Names() {
						res := suite.RunTest(name, strings.NewReader(spec.input), nil)
						if res.Err != nil {
							return fmt.Errorf("run website test %s :: %s: %w", filename, name, res.Err)
						}
						fmt.Fprintf(&output, "PASS examples/%s :: %s\n", filename, name)
						passed++
					}
					return nil
				})
				if err != nil {
					return err
				}
				fmt.Fprintf(&output, "%d tests: %d passed, 0 failed\n", passed, passed)
			} else if err := bound(command, func() error {
				return lang.RunWithModules(filename, p.source, strings.NewReader(spec.input), &output, nil, runArgs, resolve)
			}); err != nil {
				var exit *lang.ExitError
				if !errors.As(err, &exit) || exit.Status != 0 {
					return fmt.Errorf("run website example %s: %w", filename, err)
				}
			}
		} else if err := bound(command, func() error {
			return lang.RunWithModules(filename, p.source, strings.NewReader(spec.input), &output, nil, runArgs, resolve)
		}); err != nil {
			var exit *lang.ExitError
			if !errors.As(err, &exit) || exit.Status != 0 {
				return fmt.Errorf("run website example %s: %w", filename, err)
			}
		}
		example := Example{
			ID: spec.id, Title: spec.title, Description: spec.description,
			Group:  spec.group,
			Source: p.source, Highlighted: string(highlight(p.source)), Input: strings.TrimSuffix(spec.input, "\n"), Stdin: spec.input, Output: output.String(),
			InputKind: p.kind, InputLines: spec.lines, InputHint: p.hint,
			Command:   command,
			SourceURL: "examples/" + filename,
			File:      filepath.Base(filename),
		}
		for _, file := range spec.files {
			moduleSource, err := os.ReadFile(filepath.Join(filepath.Dir(path), file))
			if err != nil {
				return fmt.Errorf("read example %s: %w", file, err)
			}
			url := filepath.ToSlash(filepath.Join("examples", filepath.Dir(filename), file))
			example.Modules = append(example.Modules, ExampleModule{File: file, Source: string(moduleSource), URL: url, Highlighted: string(highlight(string(moduleSource)))})
		}
		examples[i] = example
		return nil
	})
	if err != nil {
		return pageData{}, err
	}
	return pageData{Examples: examples}, nil
}

// loadDemos runs every demo for its oracle stdout; the -wasm pass compiles
// the same programs to browser artifacts beside the examples'.
func loadDemos(root string) ([]Demo, error) {
	type preparedDemo struct {
		spec   demoSpec
		path   string
		source string
		serial bool
	}
	prepared := make([]preparedDemo, len(demoSpecs))
	for i, spec := range demoSpecs {
		if spec.group == "" {
			return nil, fmt.Errorf("demo %s: missing group", spec.id)
		}
		path := filepath.Join(root, "examples", spec.file)
		source, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read demo %s: %w", spec.file, err)
		}
		src := string(source)
		prepared[i] = preparedDemo{
			spec:   spec,
			path:   path,
			source: src,
			serial: usesEnvLoad(path, src),
		}
	}
	demos := make([]Demo, len(prepared))
	err := runPool(len(prepared), func(i int) bool {
		return prepared[i].serial
	}, func(i int) error {
		p := prepared[i]
		bound := runBoundedNoEnv
		if p.serial {
			bound = runBounded
		}
		var output bytes.Buffer
		if err := bound("zhex run "+p.spec.file, func() error {
			return lang.RunWithModules(p.path, p.source, strings.NewReader(""), &output, nil, nil, resolveSibling(p.path))
		}); err != nil {
			return fmt.Errorf("run demo %s: %w", p.spec.file, err)
		}
		demos[i] = Demo{ID: p.spec.id, Group: p.spec.group, Title: p.spec.title, Blurb: p.spec.blurb, Stdin: "", Output: output.String()}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return demos, nil
}

// loadAoc turns the manifest into AocDay rows: statuses are validated now
// so a later flip cannot drift silently — a non-empty status must find the
// day's sample under aoc/<year>/samples, and a part1 or solved day must also
// find its solution, which runs once here for the Go oracle stdout the
// page's build gate compares the browser run against (#128).
func loadAoc(root string) ([]AocDay, error) {
	type preparedAoc struct {
		spec        aocSpec
		day         AocDay
		runPath     string
		runFullPath string
		source      string
		hasTest     bool
		testFile    string
		testRelPath string
		testFull    string
		testSrc     string
		serial      bool
	}
	prepared := make([]preparedAoc, len(aocSpecs))
	for i, spec := range aocSpecs {
		switch spec.status {
		case "empty", "working", "part1", "solved":
		default:
			return nil, fmt.Errorf("aoc %d day %d: status must be empty, working, part1, or solved", spec.year, spec.day)
		}
		if spec.kind != "none" && spec.kind != "int" && spec.kind != "text" {
			return nil, fmt.Errorf("aoc %d day %d: kind must be none, int, or text", spec.year, spec.day)
		}
		day := AocDay{
			Year:            spec.year,
			Day:             spec.day,
			Title:           spec.title,
			Outline:         spec.outline,
			OfficialURL:     fmt.Sprintf("https://adventofcode.com/%d/day/%d", spec.year, spec.day),
			Status:          spec.status,
			Sample:          spec.sample,
			ExpectedAnswers: spec.answers,
			InputKind:       spec.kind,
		}
		if spec.status != "empty" {
			if day.Sample == "" {
				day.Sample = aocSamplePath(spec.day)
			}
			sample, err := os.ReadFile(filepath.Join(root, "aoc", fmt.Sprintf("%d", spec.year), day.Sample))
			if err != nil {
				return nil, fmt.Errorf("read aoc %d day %d sample: %w", spec.year, spec.day, err)
			}
			day.Stdin = string(sample)
		}
		p := preparedAoc{spec: spec, day: day}
		if spec.status == "part1" || spec.status == "solved" {
			p.runPath = filepath.Join("aoc", fmt.Sprintf("%d", spec.year), aocSolutionPath(spec.day))
			p.runFullPath = filepath.Join(root, p.runPath)
			source, err := os.ReadFile(p.runFullPath)
			if err != nil {
				return nil, fmt.Errorf("read aoc %d day %d solution: %w", spec.year, spec.day, err)
			}
			p.source = string(source)
			p.serial = usesEnvLoad(p.runFullPath, p.source)
			p.testFile = aocTestPath(spec.day)
			p.testRelPath = filepath.ToSlash(filepath.Join("aoc", fmt.Sprintf("%d", spec.year), p.testFile))
			p.testFull = filepath.Join(root, "aoc", fmt.Sprintf("%d", spec.year), p.testFile)
			testSrc, err := os.ReadFile(p.testFull)
			if err != nil && !os.IsNotExist(err) {
				return nil, fmt.Errorf("read aoc %d day %d test: %w", spec.year, spec.day, err)
			}
			if err == nil {
				p.hasTest = true
				p.testSrc = string(testSrc)
				if !p.serial {
					p.serial = usesEnvLoad(p.testFull, p.testSrc)
				}
			}
		}
		prepared[i] = p
	}
	days := make([]AocDay, len(prepared))
	err := runPool(len(prepared), func(i int) bool {
		return prepared[i].serial
	}, func(i int) error {
		p := prepared[i]
		spec, day := p.spec, p.day
		if spec.status != "part1" && spec.status != "solved" {
			days[i] = day
			return nil
		}
		bound := runBoundedNoEnv
		if p.serial {
			bound = runBounded
		}
		var output bytes.Buffer
		if err := bound("zhex run "+filepath.ToSlash(p.runPath), func() error {
			return lang.RunWithModules(p.runPath, p.source, strings.NewReader(day.Stdin), &output, nil, nil, resolveSibling(p.runFullPath))
		}); err != nil {
			return fmt.Errorf("run aoc %d day %d solution: %w", spec.year, spec.day, err)
		}
		day.Output = output.String()
		// Fenced days escape the wasm verify loop, so the recorded
		// answers are pinned here against the oracle's stdout in part
		// order, including any lines within a part. Only a part1
		// row may record a pending answer.
		if len(spec.answers) == 0 {
			return fmt.Errorf("aoc %d day %d: %s day needs expected answers for the oracle check", spec.year, spec.day, spec.status)
		}
		lines := strings.Split(strings.TrimRight(day.Output, "\n"), "\n")
		nextLine := 0
		for at, answer := range spec.answers {
			part := at + 1
			expected := strings.TrimSpace(answer)
			end := nextLine + strings.Count(expected, "\n") + 1
			if end > len(lines) || strings.TrimSpace(strings.Join(lines[nextLine:end], "\n")) != expected {
				return fmt.Errorf("aoc %d day %d: expected answer for part %d is %q but the oracle printed %q", spec.year, spec.day, part, answer, strings.Join(lines, "\n"))
			}
			nextLine = end
			if answer == "pending" && spec.status != "part1" {
				return fmt.Errorf("aoc %d day %d: a %s day cannot record a pending answer for part %d; only a part1 day can", spec.year, spec.day, spec.status, part)
			}
		}
		day.Code = string(highlight(p.source))
		if p.hasTest {
			resolve := resolveSibling(p.testFull)
			suite, err := lang.CompileTestFile(p.testRelPath, p.testSrc, resolve)
			if err != nil {
				return fmt.Errorf("compile aoc %d day %d test: %w", spec.year, spec.day, err)
			}
			var testOut bytes.Buffer
			if suite.Discovered {
				passed := 0
				err := bound("zhex test "+p.testRelPath, func() error {
					for _, name := range suite.Names() {
						res := suite.RunTest(name, strings.NewReader(""), nil)
						if res.Err != nil {
							return fmt.Errorf("run aoc %d day %d test %s :: %s: %w", spec.year, spec.day, p.testRelPath, name, res.Err)
						}
						fmt.Fprintf(&testOut, "PASS %s :: %s\n", p.testRelPath, name)
						passed++
					}
					return nil
				})
				if err != nil {
					return err
				}
				fmt.Fprintf(&testOut, "%d tests: %d passed, 0 failed\n", passed, passed)
			} else if err := bound("zhex run "+p.testRelPath, func() error {
				return lang.RunWithModules(p.testRelPath, p.testSrc, strings.NewReader(""), &testOut, nil, nil, resolve)
			}); err != nil {
				var exit *lang.ExitError
				if !errors.As(err, &exit) || exit.Status != 0 {
					return fmt.Errorf("run aoc %d day %d test: %w", spec.year, spec.day, err)
				}
			}
			day.TestFile = p.testFile
			day.TestCode = string(highlight(p.testSrc))
			day.TestOutput = testOut.String()
		}
		days[i] = day
		return nil
	})
	if err != nil {
		return nil, err
	}
	return days, nil
}

// resolveSibling builds the module resolver the interpreter applies: `use
// name` reads the sibling name.zhex next to the entry file.
// exampleTimeout bounds one in-process program run. The interpreter cannot
// be interrupted from outside, so a program that never ends stops the build
// with a message naming it instead of hanging the whole website build.
var exampleTimeout = time.Minute

// stopBuild ends the build once a program ran past the limit; a test
// replaces it.
var stopBuild = os.Exit

// runBounded runs one website program inside the build process. env.load in
// a program writes this process's own environment, so the environment is
// put back afterwards: one program's settings must not reach the programs
// that run after it.
func runBounded(label string, run func() error) error {
	before := environ()
	defer restoreEnv(before)
	return runBoundedNoEnv(label, run)
}

func runBoundedNoEnv(label string, run func() error) error {
	timer := time.AfterFunc(exampleTimeout, func() {
		fmt.Fprintf(os.Stderr, "site-data: %s ran past the %s limit; the website build stops here\n", label, exampleTimeout)
		stopBuild(1)
	})
	defer timer.Stop()
	return run()
}

func environ() map[string]string {
	m := make(map[string]string)
	for _, entry := range os.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			m[key] = value
		}
	}
	return m
}

// restoreEnv undoes a program's changes: names it added are removed and
// names it changed get their earlier values back.
func restoreEnv(before map[string]string) {
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, ok := before[key]; !ok {
			_ = os.Unsetenv(key)
		}
	}
	for key, value := range before {
		if os.Getenv(key) != value {
			_ = os.Setenv(key, value)
		}
	}
}

func resolveSibling(entryPath string) func(string) (lang.ModuleSource, bool) {
	dir := filepath.Dir(entryPath)
	return func(name string) (lang.ModuleSource, bool) {
		path := filepath.Join(dir, name+".zhex")
		module, err := os.ReadFile(path)
		if err != nil {
			return lang.ModuleSource{}, false
		}
		return lang.ModuleSource{Path: path, Source: string(module)}, true
	}
}
