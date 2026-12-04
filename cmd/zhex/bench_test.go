package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchCommandTextJSONAndMultiStdin(t *testing.T) {
	dir := t.TempDir()
	prog := filepath.Join(dir, "sum.zhex")
	src := `word count-hashes(s: String) -> Int
    var n = 0
    for i in range(0, text.length(s))
        if text.slice(s, i, i + 1) == "#"
            n = n + 1
    n

let line = read-line("") catch ""
print(count-hashes(line))
`
	if err := os.WriteFile(prog, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	inSmall := filepath.Join(dir, "small.txt")
	inBig := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(inSmall, []byte("#.#\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inBig, []byte("#.#.#.#.#\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Text table over two stdin files.
	var out, diag bytes.Buffer
	code := run([]string{"bench", prog, "--stdin", inSmall, "--stdin", inBig, "-n", "3"}, strings.NewReader(""), &out, &diag)
	if code != 0 || diag.Len() != 0 {
		t.Fatalf("bench text: code=%d stdout=%q stderr=%q", code, out.String(), diag.String())
	}
	for _, want := range []string{"input", "median ms", "min ms", "peak MB", "alloc MB", "calls", "top word", inSmall, inBig} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("bench text missing %q:\n%s", want, out.String())
		}
	}

	// JSON output over two stdin files.
	out.Reset()
	diag.Reset()
	code = run([]string{"bench", prog, "--stdin=" + inSmall, "--stdin=" + inBig, "-n=3", "--report=json"}, strings.NewReader(""), &out, &diag)
	if code != 0 || diag.Len() != 0 {
		t.Fatalf("bench json: code=%d stdout=%q stderr=%q", code, out.String(), diag.String())
	}
	var results []benchResult
	if err := json.Unmarshal(out.Bytes(), &results); err != nil {
		t.Fatalf("invalid bench JSON %q: %v", out.String(), err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Input != inSmall || results[1].Input != inBig {
		t.Fatalf("unexpected inputs: %+v", results)
	}
	if results[0].Runs != 3 || results[1].Calls <= results[0].Calls {
		t.Fatalf("expected scaling call counts: %+v", results)
	}
	if results[1].TotalAllocBytes == 0 {
		t.Fatalf("expected non-zero total_alloc_bytes: %+v", results[1])
	}

	// Memory scaling test: building a large list reports > 1 MB allocs and scales above empty.
	memProg := filepath.Join(dir, "mem.zhex")
	memSrc := `let raw = read-line("") catch "0"
let n = text.to-int(raw) catch 0
var xs: List<Int> = []
for i in range(0, n)
    xs = list.append(xs, i)
print(list.length(xs))
`
	if err := os.WriteFile(memProg, []byte(memSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	inZero := filepath.Join(dir, "zero.txt")
	inMany := filepath.Join(dir, "many.txt")
	if err := os.WriteFile(inZero, []byte("0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inMany, []byte("20000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diag.Reset()
	code = run([]string{"bench", memProg, "--stdin=" + inZero, "--stdin=" + inMany, "-n=2", "--report=json"}, strings.NewReader(""), &out, &diag)
	if code != 0 || diag.Len() != 0 {
		t.Fatalf("mem bench: code=%d stdout=%q stderr=%q", code, out.String(), diag.String())
	}
	var memRes []benchResult
	if err := json.Unmarshal(out.Bytes(), &memRes); err != nil {
		t.Fatalf("invalid mem bench JSON %q: %v", out.String(), err)
	}
	if len(memRes) != 2 || memRes[1].TotalAllocBytes <= memRes[0].TotalAllocBytes || memRes[1].TotalAllocBytes < 1024*1024 {
		t.Fatalf("expected memory growth for 20k list: %+v", memRes)
	}

	// Invalid invocations exit 2 with usage.
	for _, args := range [][]string{
		{"bench"},
		{"bench", prog, "-n", "0"},
		{"bench", prog, "-n", "abc"},
		{"bench", prog, "--bogus"},
	} {
		out.Reset()
		diag.Reset()
		if c := run(args, strings.NewReader(""), &out, &diag); c != 2 || !strings.Contains(diag.String(), "usage:") {
			t.Fatalf("args %v: code=%d stderr=%q", args, c, diag.String())
		}
	}
}
