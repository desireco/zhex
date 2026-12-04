package lang

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfilePprofProducesValidGzippedProfile(t *testing.T) {
	src := `word is-hash(row: String, x: Int) -> Bool
    text.slice(row, x, x + 1) == "#"

word scan(row: String) -> Int
    var n = 0
    for i in range(0, text.length(row))
        if is-hash(row, i)
            n = n + 1
    n

print(scan("#.#.#"))
`
	var out, pprofBuf bytes.Buffer
	err := RunWithModulesOptions("grid.zhex", src, strings.NewReader(""), &out, RunOptions{
		Profile:     &pprofBuf,
		ProfileMode: ProfilePprof,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n" {
		t.Fatalf("output %q", out.String())
	}

	// Verify valid gzip stream containing expected function names in string table.
	gz, err := gzip.NewReader(&pprofBuf)
	if err != nil {
		t.Fatalf("invalid gzip header: %v", err)
	}
	raw, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil {
		t.Fatalf("gzip read failed: %v", err)
	}
	for _, want := range []string{"is-hash", "scan", "text.slice", "calls", "cpu", "allocs", "alloc_space", "bytes"} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Errorf("pprof protobuf missing %q", want)
		}
	}

	// Exact byte-size accounting fixture: text.repeat("ab", 10) -> 1 alloc, 20 bytes.
	var repOut, repJSON bytes.Buffer
	if err := RunWithModulesOptions("rep.zhex", "word make-str() -> String\n    text.repeat(\"ab\", 10)\nprint(make-str())\n", strings.NewReader(""), &repOut, RunOptions{
		Profile:     &repJSON,
		ProfileMode: ProfileJSON,
	}, nil); err != nil {
		t.Fatal(err)
	}
	var repRows []profileRow
	if err := json.Unmarshal(repJSON.Bytes(), &repRows); err != nil {
		t.Fatal(err)
	}
	repByWord := map[string]profileRow{}
	for _, r := range repRows {
		repByWord[r.Word] = r
	}
	if repByWord["text.repeat"].Allocs != 1 || repByWord["text.repeat"].AllocBytes != 20 {
		t.Errorf("text.repeat got allocs=%d bytes=%d, want 1, 20", repByWord["text.repeat"].Allocs, repByWord["text.repeat"].AllocBytes)
	}
	if repByWord["make-str"].Allocs != 1 || repByWord["make-str"].AllocBytes != 20 {
		t.Errorf("make-str got allocs=%d bytes=%d, want 1, 20", repByWord["make-str"].Allocs, repByWord["make-str"].AllocBytes)
	}

	// If `go` is available on PATH, validate end-to-end with `go tool pprof -top` on both calls and alloc_space.
	if goBin, err := exec.LookPath("go"); err == nil {
		pbPath := filepath.Join(t.TempDir(), "cpu.pb.gz")
		// Re-run into file to avoid reusing consumed buffer.
		var out2, pb bytes.Buffer
		if err := RunWithModulesOptions("grid.zhex", src, strings.NewReader(""), &out2, RunOptions{
			Profile:     &pb,
			ProfileMode: ProfilePprof,
		}, nil); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pbPath, pb.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, sampleIdx := range []string{"calls", "alloc_space"} {
			cmd := exec.Command(goBin, "tool", "pprof", "-top", "-sample_index="+sampleIdx, pbPath)
			pprofOut, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go tool pprof (%s) failed: %v\n%s", sampleIdx, err, string(pprofOut))
			}
			for _, want := range []string{"is-hash", "text.slice", "scan"} {
				if !strings.Contains(string(pprofOut), want) {
					t.Errorf("go tool pprof -top (%s) missing %q:\n%s", sampleIdx, want, string(pprofOut))
				}
			}
		}
	}
}

func TestCostNotesDetectsAllFourShapesAndNeverFails(t *testing.T) {
	src := `word add(a: Int, b: Int) -> Int
    a + b

word check-row(row: String, cols: List<Int>) -> Int
    var total = 0
    for i in range(0, 2)
        for j in range(0, 2)
            for k in range(0, 2)
                if list.contains(cols, k) and text.slice(row, k, k + 1) == "#"
                    let rest = list.slice(cols, 1)
                    total = total + list.length(rest)
    total

let mapped = list.map([1, 2], add(_, 1))
print(check-row("#.", mapped))
`
	var out, costText, costJSON bytes.Buffer
	err := RunWithModulesOptions("cost.zhex", src, strings.NewReader(""), &out, RunOptions{
		Cost: &costText,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"loop-depth 3: check-row",
		"list.contains inside a loop",
		"text.slice(x, i, i + 1) allocates a string per read; text.code-at",
		"list.slice inside a loop",
		"partial passed to list.map",
	} {
		if !strings.Contains(costText.String(), want) {
			t.Errorf("cost text missing %q:\n%s", want, costText.String())
		}
	}

	// JSON output shape.
	out.Reset()
	err = RunWithModulesOptions("cost.zhex", src, strings.NewReader(""), &out, RunOptions{
		Cost:     &costJSON,
		CostJSON: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rep costReport
	if err := json.Unmarshal(costJSON.Bytes(), &rep); err != nil {
		t.Fatalf("invalid cost JSON %q: %v", costJSON.String(), err)
	}
	if rep.Event != "cost" || len(rep.Notes) < 5 {
		t.Fatalf("unexpected cost report: %+v", rep)
	}
}
