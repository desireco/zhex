package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/laws"
	embeddedlaws "zhex/laws"
)

func TestLawsSubcommandExportStandalone(t *testing.T) {
	dir := t.TempDir()
	lawFile := filepath.Join(dir, "double-law.zhex")
	source := `word double(n: Int) -> Int
    n + n

word any-half(n: Int) -> Bool
    n >= -100 and n <= 100

word is-twice(n: Int, result: Int) -> Bool
    result == n + n
`
	if err := os.WriteFile(lawFile, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	code := run([]string{"laws", "-word", "double", "-requires", "any-half", "-expects", "is-twice", lawFile}, strings.NewReader(""), &out, &diag)
	if code != 0 {
		t.Fatalf("zhex laws export exited %d: %s", code, diag.String())
	}
	if !strings.Contains(out.String(), "def Goal : Prop") {
		t.Fatalf("expected Lean Goal in output, got:\n%s", out.String())
	}
}

func TestLawsSubcommandHelp(t *testing.T) {
	var out, diag bytes.Buffer
	code := run([]string{"laws", "-h"}, strings.NewReader(""), &out, &diag)
	if code != 0 {
		t.Fatalf("zhex laws -h exited %d: %s", code, diag.String())
	}
	if !strings.Contains(diag.String(), "zhex laws") {
		t.Fatalf("expected usage in diagnostics, got:\n%s", diag.String())
	}
}

func TestLawsSubcommandEmbeddedLibraryProjectDefault(t *testing.T) {
	toolchain := strings.TrimSpace(embeddedlaws.Toolchain)
	leanCmd, err := laws.PinnedLean(toolchain)
	if err != nil {
		t.Skipf("Lean not available: %v", err)
	}
	if _, err := laws.WorkingLean(leanCmd, t.TempDir(), toolchain); err != nil {
		t.Skipf("pinned Lean %s not available: %v", toolchain, err)
	}

	dir := t.TempDir()
	zhexSrc := `word id-int(n: Int) -> Int
    n

word any-int(n: Int) -> Bool
    true

word same-int(n: Int, result: Int) -> Bool
    result == n
`
	leanProof := `import LawModel

namespace ZhexLawProof

theorem proof : ZhexLaw.Goal := by
  intro n hN
  refine ⟨true, ?_, ?_⟩
  · simp [ZhexLaw.«word:any-int», Laws.enter]
  · intro _
    refine ⟨n, ?_, ?_⟩
    · simp [ZhexLaw.«word:id-int», Laws.enter]
    · simp [ZhexLaw.«word:same-int», Laws.enter, Laws.bind]

end ZhexLawProof
`
	manifest := `{"laws": [{"name": "identity", "source": "id.zhex", "word": "id-int", "requires": "any-int", "expects": "same-int", "proof": "IdProof.lean"}]}`

	for name, content := range map[string]string{
		"id.zhex":      zhexSrc,
		"IdProof.lean": leanProof,
		"laws.json":    manifest,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// Run `zhex laws -report=json` with NO -project and NO -library from an external dir.
	var out, diag bytes.Buffer
	code := run([]string{"laws", "-report=json"}, strings.NewReader(""), &out, &diag)
	if code != 0 {
		t.Fatalf("zhex laws exited %d:\nstdout: %s\nstderr: %s", code, out.String(), diag.String())
	}
	var report laws.ProjectReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON report %q: %v", out.String(), err)
	}
	if report.Verified != 1 || report.Failed != 0 || len(report.Laws) != 1 || report.Laws[0].Name != "identity" {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.Laws[0].Expect != "holds" || report.Laws[0].Mismatch {
		t.Fatalf("the unstated expectation must read as holds: %+v", report.Laws[0])
	}
}
