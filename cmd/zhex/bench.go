package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"zhex/internal/lang"
)

type benchProfileRow struct {
	Word    string `json:"word"`
	Calls   int64  `json:"calls"`
	Allocs  int64  `json:"allocs"`
	SelfNs  int64  `json:"self_ns"`
	TotalNs int64  `json:"total_ns"`
}

type benchResult struct {
	Input     string `json:"input"`
	Runs      int    `json:"runs"`
	MedianNs  int64  `json:"median_ns"`
	MinNs     int64  `json:"min_ns"`
	Calls     int64  `json:"calls"`
	TopWord   string `json:"top_word,omitempty"`
	TopCalls  int64  `json:"top_calls,omitempty"`
	TopAllocs int64  `json:"top_allocs,omitempty"`
}

// benchCmd implements `zhex bench <file.zhex> [--stdin <file>]... [-n 7] [--report=text|json]`.
func benchCmd(args []string, output, diagnostics io.Writer) int {
	file, report := "", "text"
	runs := 7
	var stdinFiles []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--report=text" || arg == "--report=json":
			report = strings.TrimPrefix(arg, "--report=")
		case strings.HasPrefix(arg, "--report="):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case arg == "--stdin":
			if i+1 >= len(args) || args[i+1] == "" {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			i++
			stdinFiles = append(stdinFiles, args[i])
		case strings.HasPrefix(arg, "--stdin="):
			v := strings.TrimPrefix(arg, "--stdin=")
			if v == "" {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			stdinFiles = append(stdinFiles, v)
		case arg == "-n":
			if i+1 >= len(args) {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			runs = n
		case strings.HasPrefix(arg, "-n="):
			n, err := strconv.Atoi(strings.TrimPrefix(arg, "-n="))
			if err != nil || n <= 0 {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
			runs = n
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
	source, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	dir := filepath.Dir(file)
	program, err := lang.CompileModules(file, string(source), func(name string) (lang.ModuleSource, bool) {
		return readModule(dir, name)
	})
	if err != nil {
		return reportBenchError(err, report, diagnostics)
	}

	type benchInput struct {
		label string
		data  []byte
	}
	var inputs []benchInput
	if len(stdinFiles) == 0 {
		inputs = []benchInput{{label: "(none)"}}
	} else {
		for _, sf := range stdinFiles {
			data, rerr := os.ReadFile(sf)
			if rerr != nil {
				fmt.Fprintln(diagnostics, rerr)
				return 1
			}
			inputs = append(inputs, benchInput{label: sf, data: data})
		}
	}

	results := make([]benchResult, 0, len(inputs))
	for _, in := range inputs {
		// One warm-up run (discarded).
		if err := runBenchPass(program, in.data, nil); err != nil {
			return reportBenchError(err, report, diagnostics)
		}

		samples := make([]int64, runs)
		for i := 0; i < runs; i++ {
			t0 := time.Now()
			if err := runBenchPass(program, in.data, nil); err != nil {
				return reportBenchError(err, report, diagnostics)
			}
			samples[i] = time.Since(t0).Nanoseconds()
		}
		sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
		minNs := samples[0]
		medianNs := samples[len(samples)/2]
		if len(samples)%2 == 0 {
			medianNs = (samples[len(samples)/2-1] + samples[len(samples)/2]) / 2
		}

		// One profiled pass for exact call/alloc counts and hottest word.
		var profBuf bytes.Buffer
		if err := runBenchPass(program, in.data, &profBuf); err != nil {
			return reportBenchError(err, report, diagnostics)
		}
		var rows []benchProfileRow
		_ = json.Unmarshal(profBuf.Bytes(), &rows)
		var totalCalls int64
		for _, row := range rows {
			totalCalls += row.Calls
		}
		res := benchResult{
			Input:    in.label,
			Runs:     runs,
			MedianNs: medianNs,
			MinNs:    minNs,
			Calls:    totalCalls,
		}
		if len(rows) > 0 {
			res.TopWord = rows[0].Word
			res.TopCalls = rows[0].Calls
			res.TopAllocs = rows[0].Allocs
		}
		results = append(results, res)
	}

	if report == "json" {
		data, _ := json.Marshal(results)
		fmt.Fprintln(output, string(data))
		return 0
	}

	labelWidth := len("input")
	for _, r := range results {
		if len(r.Input) > labelWidth {
			labelWidth = len(r.Input)
		}
	}
	fmt.Fprintf(output, "%-*s  %10s  %10s  %10s  %s\n", labelWidth, "input", "median ms", "min ms", "calls", "top word")
	for _, r := range results {
		top := "-"
		if r.TopWord != "" {
			top = fmt.Sprintf("%s (%d calls, %d allocs)", r.TopWord, r.TopCalls, r.TopAllocs)
		}
		fmt.Fprintf(output, "%-*s  %10.2f  %10.2f  %10d  %s\n",
			labelWidth, r.Input, float64(r.MedianNs)/1e6, float64(r.MinNs)/1e6, r.Calls, top)
	}
	return 0
}

func runBenchPass(program *lang.Program, stdin []byte, profOut io.Writer) error {
	opts := lang.RunOptions{Diagnostics: io.Discard}
	if profOut != nil {
		opts.Profile = profOut
		opts.ProfileMode = lang.ProfileJSON
	}
	err := program.RunWithOptions(bytes.NewReader(stdin), io.Discard, opts)
	var exit *lang.ExitError
	if errors.As(err, &exit) && exit.Status == 0 {
		return nil
	}
	return err
}

func reportBenchError(err error, report string, diagnostics io.Writer) int {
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
