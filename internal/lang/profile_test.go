package lang

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestTraceWordsDropsBindingsAndKeepsBuiltins(t *testing.T) {
	src := `word is-hash(row: String, x: Int) -> Bool
    text.slice(row, x, x + 1) == "#"

let s = "#.#"
for i in range(0, 3)
    let hit = is-hash(s, i)
    print(hit)
`
	var out, trace bytes.Buffer
	err := RunWithModulesOptions("grid.zhex", src, strings.NewReader(""), &out, RunOptions{
		Trace:     &trace,
		TraceMode: TraceWords,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stripped := stripTraceTimestamps(t, trace.String())
	if strings.Contains(stripped, `"event":"binding"`) {
		t.Fatalf("--trace=words must drop binding events:\n%s", stripped)
	}
	for _, want := range []string{
		`"event":"word-call","word":"is-hash"`,
		`"event":"word-call","word":"text.slice"`,
		`"event":"word-return","word":"text.slice"`,
		`"event":"word-call","word":"print"`,
	} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("missing %s in:\n%s", want, stripped)
		}
	}
}

func TestTraceCountTextAndJSON(t *testing.T) {
	src := `word double(n: Int) -> Int
    n + n

for i in range(0, 3)
    print(double(i))
`
	// Text summary.
	var out, trace bytes.Buffer
	err := RunWithModulesOptions("count.zhex", src, strings.NewReader(""), &out, RunOptions{
		Trace:     &trace,
		TraceMode: TraceCount,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(trace.String(), `{"event":`) {
		t.Fatalf("--trace=count must not emit per-event stream:\n%s", trace.String())
	}
	for _, want := range []string{"word-call", "double", "print", "3"} {
		if !strings.Contains(trace.String(), want) {
			t.Fatalf("text summary missing %q:\n%s", want, trace.String())
		}
	}

	// JSON summary.
	var outJSON, traceJSON bytes.Buffer
	err = RunWithModulesOptions("count.zhex", src, strings.NewReader(""), &outJSON, RunOptions{
		Trace:           &traceJSON,
		TraceMode:       TraceCount,
		TraceReportJSON: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var summary traceCountSummary
	if err := json.Unmarshal(traceJSON.Bytes(), &summary); err != nil {
		t.Fatalf("invalid JSON summary %q: %v", traceJSON.String(), err)
	}
	if summary.Event != "trace-count" {
		t.Fatalf("event = %q, want trace-count", summary.Event)
	}
	counts := make(map[traceCountKey]int)
	for _, row := range summary.Counts {
		counts[traceCountKey{event: row.Event, word: row.Word}] = row.N
	}
	if counts[traceCountKey{"word-call", "double"}] != 3 {
		t.Fatalf("double calls = %d, want 3", counts[traceCountKey{"word-call", "double"}])
	}
	if counts[traceCountKey{"word-call", "print"}] != 3 {
		t.Fatalf("print calls = %d, want 3", counts[traceCountKey{"word-call", "print"}])
	}
}

func TestProfileCountsAndInvariantsIncludingBuiltinsAndRecursion(t *testing.T) {
	src := `word leaf(row: String, x: Int) -> Bool
    text.slice(row, x, x + 1) == "#"

word scan(row: String) -> Int
    var hits = 0
    for i in range(0, text.length(row))
        if leaf(row, i)
            hits = hits + 1
    hits

word fact(n: Int) -> Int
    if n <= 1
        1
    else
        n * fact(n - 1)

print(scan("#.#"))
print(fact(4))
`
	var out, profJSON bytes.Buffer
	err := RunWithModulesOptions("prof.zhex", src, strings.NewReader(""), &out, RunOptions{
		Profile:     &profJSON,
		ProfileMode: ProfileJSON,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n24\n" {
		t.Fatalf("output %q", out.String())
	}

	var rows []profileRow
	if err := json.Unmarshal(profJSON.Bytes(), &rows); err != nil {
		t.Fatalf("invalid profile JSON %q: %v", profJSON.String(), err)
	}
	byWord := make(map[string]profileRow)
	for _, row := range rows {
		if row.SelfNs < 0 || row.TotalNs < row.SelfNs {
			t.Fatalf("timing invariant broken for %s: self=%d total=%d", row.Word, row.SelfNs, row.TotalNs)
		}
		byWord[row.Word] = row
	}
	wantCalls := map[string]int64{
		"scan":        1,
		"leaf":        3,
		"text.slice":  3,
		"text.length": 1,
		"fact":        4,
		"print":       2,
	}
	for word, want := range wantCalls {
		row, ok := byWord[word]
		if !ok {
			t.Fatalf("profile missing row for %q (got %+v)", word, rows)
		}
		if row.Calls != want {
			t.Errorf("%s calls = %d, want %d", word, row.Calls, want)
		}
	}
	if byWord["scan"].TotalNs < byWord["leaf"].TotalNs {
		t.Errorf("parent scan total (%d) < child leaf total (%d)", byWord["scan"].TotalNs, byWord["leaf"].TotalNs)
	}
	if byWord["leaf"].TotalNs < byWord["text.slice"].TotalNs {
		t.Errorf("parent leaf total (%d) < child text.slice total (%d)", byWord["leaf"].TotalNs, byWord["text.slice"].TotalNs)
	}
	// Deterministic allocation accounting: text.slice allocates 1 per call,
	// rolled up to leaf and scan; recursive fact allocates 0.
	if byWord["text.slice"].Allocs != 3 || byWord["leaf"].Allocs != 3 || byWord["scan"].Allocs != 3 {
		t.Errorf("allocs: text.slice=%d leaf=%d scan=%d, want 3 each",
			byWord["text.slice"].Allocs, byWord["leaf"].Allocs, byWord["scan"].Allocs)
	}
	if byWord["text.slice"].AllocBytes != 3 || byWord["leaf"].AllocBytes != 3 || byWord["scan"].AllocBytes != 3 {
		t.Errorf("alloc_bytes: text.slice=%d leaf=%d scan=%d, want 3 each",
			byWord["text.slice"].AllocBytes, byWord["leaf"].AllocBytes, byWord["scan"].AllocBytes)
	}
	if byWord["fact"].Allocs != 0 || byWord["fact"].AllocBytes != 0 {
		t.Errorf("fact allocs=%d bytes=%d, want 0", byWord["fact"].Allocs, byWord["fact"].AllocBytes)
	}

	// Text table prints header and word names.
	var outText, profText bytes.Buffer
	err = RunWithModulesOptions("prof.zhex", src, strings.NewReader(""), &outText, RunOptions{
		Profile:     &profText,
		ProfileMode: ProfileText,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"calls", "allocs", "bytes", "self µs", "total µs", "word", "leaf", "text.slice"} {
		if !strings.Contains(profText.String(), want) {
			t.Fatalf("profile text missing %q:\n%s", want, profText.String())
		}
	}
}

func TestProfileFlushesOnRuntimeError(t *testing.T) {
	src := `word boom(n: Int) -> Int
    1 / n

boom(0)
`
	var out, prof bytes.Buffer
	err := RunWithModulesOptions("err.zhex", src, strings.NewReader(""), &out, RunOptions{
		Profile:     &prof,
		ProfileMode: ProfileJSON,
	}, nil)
	if err == nil {
		t.Fatal("expected division-zero error")
	}
	var rows []profileRow
	if jerr := json.Unmarshal(prof.Bytes(), &rows); jerr != nil {
		t.Fatalf("expected valid profile JSON on crash, got %q: %v", prof.String(), jerr)
	}
	if len(rows) != 1 || rows[0].Word != "boom" || rows[0].Calls != 1 {
		t.Fatalf("unexpected crash profile rows: %+v", rows)
	}
}

func TestTraceBuiltinPassedAsFunctionValue(t *testing.T) {
	src := `let out = list.map([" a ", " b "], text.trim(_))
print(list.length(out))
`
	var out, trace bytes.Buffer
	err := RunWithModulesOptions("map.zhex", src, strings.NewReader(""), &out, RunOptions{
		Trace:     &trace,
		TraceMode: TraceWords,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatalf("output %q", out.String())
	}
	stripped := stripTraceTimestamps(t, trace.String())
	for _, want := range []string{
		`"word":"list.map"`,
		`"function(text.trim, 1 remaining)"`,
		`"word":"text.trim"`,
	} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("missing %s in:\n%s", want, stripped)
		}
	}
}
