package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/laws"
)

const exampleSource = `word half(n: Int) -> Int
    n / 2

word half-requires(n: Int) -> Bool
    n >= 0

word half-expects(n: Int, answer: Int) -> Bool
    answer <= n and answer != 1

word never(n: Int) -> Bool
    n > 0 and n < 0

word anything(n: Int) -> Bool
    true
`

func exampleEntry(name, requires, extra string) string {
	return `{"name":"` + name + `","source":"half.zhex","word":"half","requires":"` + requires + `","expects":"half-expects","proof":"Proof.lean"` + extra + `}`
}

func exampleProject(t *testing.T, entries ...string) string {
	t.Helper()
	project := t.TempDir()
	writeLawFixture(t, project, "half.zhex", exampleSource)
	writeLawFixture(t, project, "Proof.lean", "")
	writeLawFixture(t, project, "laws.json", `{"laws":[`+strings.Join(entries, ",")+`]}`)
	return filepath.Join(project, "laws.json")
}

// runWithoutLean checks a project against a library that does not exist, so
// every law that reaches the proof step fails there and no Lean is needed.
func runWithoutLean(t *testing.T, manifest string, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := run(append([]string{"-project", manifest, "-library", t.TempDir()}, args...), &stdout, &stderr)
	return stdout.String(), stderr.String(), err
}

func TestProjectExampleManifestErrorsStopTheRun(t *testing.T) {
	for _, tc := range []struct{ name, extra, want string }{
		{"not an object", `,"example":5`, `field "example" must be an object`},
		{"null", `,"example":null`, `field "example" must be an object`},
		{"duplicate field", `,"example":{"n":1},"example":{"n":1}`, `duplicate field "example"`},
		{"rejected law", `,"example":{"n":1},"expect":"rejected"`, `field "example" is only allowed on a law with expect "holds"`},
		{"count", `,"example":{}`, `law "bad": example: missing parameter "n"`},
		{"name", `,"example":{"m":1}`, `law "bad": example: no parameter "m"`},
		{"type", `,"example":{"n":true}`, `law "bad": example: n: expected Int`},
		{"range", `,"example":{"n":170141183460469231731687303715884105728}`, `law "bad": example: n: expected an Int`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := exampleProject(t, exampleEntry("first", "half-requires", ""), exampleEntry("bad", "half-requires", tc.extra))
			stdout, stderr, err := runWithoutLean(t, manifest)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want %q", err, tc.want)
			}
			if stdout != "" || strings.Contains(stderr, "Checking law") {
				t.Fatalf("a manifest error must stop before any law: %q %q", stdout, stderr)
			}
		})
	}
}

func TestProjectReplaysExamples(t *testing.T) {
	manifest := exampleProject(t,
		exampleEntry("empty-domain", "never", `,"example":{ "n": 4 }`),
		exampleEntry("wrong-answer", "half-requires", `,"example":{"n":2}`),
		exampleEntry("fine", "half-requires", `,"example":{"n":8}`),
		exampleEntry("unwitnessed", "half-requires", ""),
		exampleEntry("unrestricted", "anything", ""),
	)
	stdout, stderr, err := runWithoutLean(t, manifest)
	for _, want := range []string{
		`law "empty-domain": example {"n":4}: requires returned false`,
		`law "wrong-answer": example {"n":2}: expects returned false`,
		`law "fine": `,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v; want %q\n%s", err, want, stderr)
		}
	}
	for _, want := range []string{
		`FAIL empty-domain: example {"n":4}: requires returned false`,
		`note: law "unwitnessed" has no "example"`,
		"5 of 5 project laws not as expected:\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q; want %q", stdout, want)
		}
	}
	if strings.Count(stdout, "note:") != 1 {
		t.Fatalf("want one note:\n%s", stdout)
	}

	stdout, _, err = runWithoutLean(t, manifest, "-report=json")
	var report laws.ProjectReport
	if jsonErr := json.Unmarshal([]byte(stdout), &report); err == nil || jsonErr != nil {
		t.Fatalf("%v %v\n%s", err, jsonErr, stdout)
	}
	for i, want := range []struct{ example, note string }{
		{"failed", ""}, {"failed", ""}, {"passed", ""}, {"", `has no "example"`}, {"", ""},
	} {
		got := report.Laws[i]
		if got.Status != "failed" || got.Example != want.example || (want.note == "") != (got.Note == "") || !strings.Contains(got.Note, want.note) {
			t.Fatalf("law %d = %+v; want example %q note %q", i, got, want.example, want.note)
		}
	}
}

// A requires no input satisfies leaves a theorem that is true and provable,
// which is why only the example can show the law says nothing.
func TestLeanProjectEmptyDomain(t *testing.T) {
	if os.Getenv("ZHEX_TEST_LAWS") != "1" {
		t.Skip("opt in with ZHEX_TEST_LAWS=1")
	}
	t.Setenv("TMPDIR", t.TempDir())
	library, err := filepath.Abs("../../laws")
	if err != nil {
		t.Fatal(err)
	}
	const proof = `import LawModel

theorem ZhexLawProof.proof : ZhexLaw.Goal := by
  intro input0 _
  refine ⟨false, ?_, by intro h; cases h⟩
  have h : ¬ (input0 > 0 ∧ input0 < 0) := by omega
  by_cases hp : input0 > 0
  · have hn : ¬ input0 < 0 := by omega
    simp [ZhexLaw.«word:never», Laws.enter, Laws.bind, hp, hn]
  · simp [ZhexLaw.«word:never», Laws.enter, Laws.bind, hp]
`
	check := func(t *testing.T, extra string) (string, error) {
		t.Helper()
		manifest := exampleProject(t, exampleEntry("empty-domain", "never", extra))
		writeLawFixture(t, filepath.Dir(manifest), "Proof.lean", proof)
		var stdout, stderr bytes.Buffer
		err := run([]string{"-project", manifest, "-library", library}, &stdout, &stderr)
		t.Log(stderr.String())
		return stdout.String(), err
	}
	stdout, err := check(t, "")
	if err != nil || !strings.Contains(stdout, `Law "empty-domain": Verified half`) || !strings.Contains(stdout, `note: law "empty-domain"`) {
		t.Fatalf("without an example: %v\n%s", err, stdout)
	}
	stdout, err = check(t, `,"example":{"n":1}`)
	if err == nil || !strings.Contains(err.Error(), `law "empty-domain": example {"n":1}: requires returned false`) || strings.Contains(stdout, "Verified") {
		t.Fatalf("with an example: %v\n%s", err, stdout)
	}
}
