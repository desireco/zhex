package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

func TestLeanLaws(t *testing.T) {
	if os.Getenv("ZHEX_TEST_LAWS") != "1" {
		t.Skip("opt in with just laws")
	}
	t.Setenv("TMPDIR", t.TempDir())
	library, err := filepath.Abs("../../laws")
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	guide := readLawFixture(t, "../../site/src/content/docs/laws.md")
	for _, name := range []string{"abs-law.zhex", "count-law.zhex", "counts.zhex", "record-law.zhex", "record-limits.zhex", "record-option-law.zhex", "AbsProof.lean", "CountProof.lean", "RecordProof.lean", "RecordOptionProof.lean"} {
		fixture := readLawFixture(t, filepath.Join(library, "examples", name))
		if strings.HasSuffix(name, ".zhex") && !strings.Contains(guide, "```zhex\n"+fixture+"```") {
			t.Fatalf("website guide does not show the checked %s example", name)
		}
		writeLawFixture(t, project, name, fixture)
	}
	math := readLawFixture(t, "../../examples/modules/math.zhex")
	writeLawFixture(t, project, "math.zhex", math)

	absArgs := []string{"-library", library, "-word", "math.abs", "-requires", "abs-requires", "-expects", "abs-expects"}
	countArgs := []string{"-library", library, "-word", "counts.clamp-count", "-requires", "clamp-requires", "-expects", "clamp-expects"}
	invoke := func(t *testing.T, args []string, law, proof string) (string, string, error) {
		t.Helper()
		var output, log bytes.Buffer
		options := append(append([]string(nil), args...), "-proof", filepath.Join(project, proof), filepath.Join(project, law))
		err := run(options, &output, &log)
		return output.String(), log.String(), err
	}
	var absArtifacts string
	t.Run("absolute value", func(sub *testing.T) {
		output, log, err := invoke(sub, append([]string{"-keep-artifacts"}, absArgs...), "abs-law.zhex", "AbsProof.lean")
		if err != nil || !strings.Contains(output, "Verified math.abs") || !strings.Contains(log, "Proof axioms:") {
			sub.Fatalf("%v\n%s\n%s", err, log, output)
		}
		line, _, _ := strings.Cut(log, "\n")
		absArtifacts, _ = strings.CutPrefix(line, "Lean artifacts: ")
		t.Cleanup(func() { _ = os.RemoveAll(absArtifacts) })
	})
	t.Run("separate project", func(t *testing.T) {
		output, log, err := invoke(t, countArgs, "count-law.zhex", "CountProof.lean")
		if err != nil || !strings.Contains(output, "Verified counts.clamp-count") {
			t.Fatalf("%v\n%s\n%s", err, log, output)
		}
	})
	for _, tc := range []struct{ name, source, word, requires, expects, proof string }{
		{"nominal record", "record-law.zhex", "record-limits.normalize", "normalize-requires", "normalize-expects", "RecordProof.lean"},
		{"scalar option", "record-option-law.zhex", "nonnegative", "option-requires", "option-expects", "RecordOptionProof.lean"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"-library", library, "-word", tc.word, "-requires", tc.requires, "-expects", tc.expects}
			output, log, err := invoke(t, args, tc.source, tc.proof)
			if err != nil || !strings.Contains(output, "Verified "+tc.word) || !strings.Contains(log, "Proof axioms:") {
				t.Fatalf("%v\n%s\n%s", err, log, output)
			}
		})
	}
	t.Run("changed implementation or precondition", func(t *testing.T) {
		writeLawFixture(t, project, "math.zhex", strings.Replace(math, "else\n        n", "else\n        0", 1))
		output, log, err := invoke(t, absArgs, "abs-law.zhex", "AbsProof.lean")
		writeLawFixture(t, project, "math.zhex", math)
		if err == nil || output != "" || !strings.Contains(log, "Proof.lean:") {
			t.Fatalf("changed implementation: %v\n%s\n%s", err, log, output)
		}
		law := readLawFixture(t, filepath.Join(project, "abs-law.zhex"))
		writeLawFixture(t, project, "unrestricted.zhex", strings.Replace(law, "n != -170141183460469231731687303715884105728", "true", 1))
		output, log, err = invoke(t, absArgs, "unrestricted.zhex", "AbsProof.lean")
		if err == nil || output != "" || !strings.Contains(log, "Proof.lean:") {
			t.Fatalf("changed precondition: %v\n%s\n%s", err, log, output)
		}
	})
	t.Run("invalid proofs", func(t *testing.T) {
		countProof := readLawFixture(t, filepath.Join(project, "CountProof.lean"))
		for _, tc := range []struct{ name, proof, want string }{
			{"sorry", "theorem ZhexLawProof.proof : ZhexLaw.Goal := by sorry\n", "disallowed proof axiom"},
			{"wrong statement", "theorem ZhexLawProof.proof : True := by trivial\n", "Type mismatch"},
			{"missing theorem", "def other := 42\n", "Unknown identifier"},
			{"native evaluation", strings.Replace(countProof, "theorem proof :", "theorem valid :", 1) +
				"\ntheorem nativeFact : 1 + 1 = 2 := by native_decide\ntheorem ZhexLawProof.proof : ZhexLaw.Goal := (And.intro nativeFact ZhexLawProof.valid).2\n", "disallowed proof axiom"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				writeLawFixture(t, project, "Bad.lean", "import Lean\nimport LawModel\n"+strings.ReplaceAll(tc.proof, "import Lean\nimport LawModel\n", ""))
				output, log, err := invoke(t, countArgs, "count-law.zhex", "Bad.lean")
				if err == nil || output != "" || !strings.Contains(strings.ToLower(log), strings.ToLower(tc.want)) {
					t.Fatalf("%v\n%s\n%s", err, log, output)
				}
			})
		}
	})
	if absArtifacts == "" {
		t.Fatal("the successful absolute value proof did not produce artifacts")
	}
	pin := strings.TrimSpace(readLawFixture(t, filepath.Join(library, "lean-toolchain")))
	lean, err := pinnedLean(pin)
	if err != nil {
		t.Fatal(err)
	}
	lean, err = workingLean(lean, absArtifacts, pin)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("against the interpreter", func(t *testing.T) { compareLawModel(t, lean, absArtifacts, project) })
	t.Run("axiom from an imported module", func(t *testing.T) {
		writeLawFixture(t, absArtifacts, "Imported.lean", "import LawModel\naxiom imported : ZhexLaw.Goal\n")
		writeLawFixture(t, absArtifacts, "Proof.lean", "import Imported\ntheorem ZhexLawProof.proof : ZhexLaw.Goal := imported\n")
		var log bytes.Buffer
		for _, name := range []string{"Imported", "Proof"} {
			if err := runLean(lean, absArtifacts, &log, "-o", name+".olean", name+".lean"); err != nil {
				t.Fatalf("%v\n%s", err, &log)
			}
		}
		if err := runLean(lean, absArtifacts, &log, "Verify.lean"); err == nil || !strings.Contains(log.String(), "disallowed proof axiom: imported") {
			t.Fatalf("%v\n%s", err, &log)
		}
	})
}

func compareLawModel(t *testing.T, lean []string, work, project string) {
	t.Helper()
	var probe, expected strings.Builder
	probe.WriteString(`import LawModel
open ZhexLaw

def showOutcome [ToString α] : Laws.Outcome α → String
  | .ok value => toString value
  | .error .integerOverflow => "integer-overflow"
  | .error .divisionByZero => "division-zero"
  | .error .depthLimit => "depth-limit"

`)
	const minimum = "-170141183460469231731687303715884105728"
	const successor = "-170141183460469231731687303715884105727"
	const maximum = "170141183460469231731687303715884105727"
	evaluate := func(source string) {
		t.Helper()
		var output bytes.Buffer
		err := lang.RunWithModules(filepath.Join(project, "sample.zhex"), source, strings.NewReader(""), &output, nil, nil, func(name string) (lang.ModuleSource, bool) {
			path := filepath.Join(project, name+".zhex")
			data, err := os.ReadFile(path)
			return lang.ModuleSource{Path: path, Source: string(data)}, err == nil
		})
		if err == nil {
			expected.WriteString(output.String())
		} else if diagnostic, ok := lang.Report(err); ok && strings.Contains(diagnostic, "integer-overflow") {
			expected.WriteString("integer-overflow\n")
		} else if ok && strings.Contains(diagnostic, "depth-limit") {
			expected.WriteString("depth-limit\n")
		} else {
			t.Fatal(err)
		}
	}
	for _, n := range []string{minimum, successor, "-7", "0", "7", maximum} {
		fmt.Fprintf(&probe, "#eval IO.println (showOutcome («word:math.abs» 0 (%s)))\n", n)
		evaluate("use math\nprint(math.abs(" + n + "))\n")
	}
	fmt.Fprintf(&probe, "#eval IO.println (showOutcome («word:abs-expects» 0 (%s) (-1)))\n", minimum)
	evaluate("use abs-law\nif abs-law.abs-expects(" + minimum + ", -1)\n    print(\"true\")\nelse\n    print(\"false\")\n")
	for _, depth := range []int{255, 256} {
		fmt.Fprintf(&probe, "#eval IO.println (showOutcome («word:math.abs» %d 7))\n", depth)
		var nested strings.Builder
		nested.WriteString("use math\nword hop0(n: Int) -> Int\n    math.abs(n)\n")
		for i := 1; i < depth; i++ {
			fmt.Fprintf(&nested, "word hop%d(n: Int) -> Int\n    hop%d(n)\n", i, i-1)
		}
		fmt.Fprintf(&nested, "print(hop%d(7))\n", depth-1)
		evaluate(nested.String())
	}
	writeLawFixture(t, work, "Probe.lean", probe.String())
	var output bytes.Buffer
	if err := runLean(lean, work, &output, "Probe.lean"); err != nil || output.String() != expected.String() {
		t.Fatalf("%v\nLean: %q\nZhex: %q", err, &output, &expected)
	}
}

func readLawFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeLawFixture(t *testing.T, dir, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}
