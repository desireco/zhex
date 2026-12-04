package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"zhex/internal/lang"
	"zhex/internal/native"
	"zhex/internal/wasm"
)

// These probes exercise the exported interpreter model and real compiler
// entry points at selected inputs. Browser Wasm has separate expectations
// where its signed 64-bit Int differs from the signed 128-bit model.
func TestLawBackendConformance(t *testing.T) {
	if os.Getenv("ZHEX_TEST_LAWS_TARGETS") != "1" {
		t.Skip("opt in with ZHEX_TEST_LAWS_TARGETS=1")
	}
	t.Setenv("GOOS", runtime.GOOS)
	t.Setenv("GOARCH", runtime.GOARCH)
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("wasm-tools"); err != nil {
		t.Fatal(err)
	}
	const (
		min64    = "-9223372036854775808"
		max64    = "9223372036854775807"
		min128   = "-170141183460469231731687303715884105728"
		max128   = "170141183460469231731687303715884105727"
		overflow = string(lang.CodeIntegerOverflow)
		depth    = string(lang.CodeDepthLimit)
		fence    = string(lang.CodeNotAvailableInBuild)
	)
	// Limit the law's requires predicate to magnitudes representable on both
	// builds. The probes also call the words directly outside that domain.
	const profile = `word requires(n: Int) -> Bool
    n > ` + min64 + ` and 0 - n >= -` + max64 + `

word expects(n: Int, answer: Int) -> Bool
    if n < 0
        not (answer < 0 or answer != 0 - n)
    else
        answer == n
`
	math := readLawFixture(t, "../../examples/modules/math.zhex")
	resolve := func(name string) (lang.ModuleSource, bool) {
		sources := map[string]string{"math": math, "profile": profile}
		source, ok := sources[name]
		return lang.ModuleSource{Path: name + ".zhex", Source: source}, ok
	}
	const imports = "use math\nuse profile\n"
	const entry = "profile-probe.zhex"
	program, err := lang.CompileModules(entry, imports, resolve)
	if err != nil {
		t.Fatal(err)
	}
	model, err := program.ExportLeanLaw(lang.Law{Word: "math.abs", Requires: "profile.requires", Expects: "profile.expects"})
	if err != nil {
		t.Fatal(err)
	}

	const leanAbs = "«word:math.abs» 0 "
	boolOutput := func(condition string) string {
		return fmt.Sprintf("if %s\n    print(\"true\")\nelse\n    print(\"false\")\n", condition)
	}
	cases := []struct{ name, body, lean, int128, browser string }{
		{"negative branch", "print(math.abs(-7))\n", leanAbs + "(-7)", "7", "7"},
		{"zero branch", "print(math.abs(0))\n", leanAbs + "0", "0", "0"},
		{"browser maximum", "print(math.abs(" + max64 + "))\n", leanAbs + max64, max64, max64},
		{"just above browser minimum", "print(math.abs(-" + max64 + "))\n", leanAbs + "(-" + max64 + ")", max64, max64},
		{"browser minimum", "print(math.abs(" + min64 + "))\n", leanAbs + "(" + min64 + ")", "9223372036854775808", overflow},
		{"interpreter minimum", "print(math.abs(" + min128 + "))\n", leanAbs + "(" + min128 + ")", overflow, fence},
		{"interpreter maximum", "print(math.abs(" + max128 + "))\n", leanAbs + max128, max128, fence},
		{"lazy and", boolOutput("profile.requires(" + min64 + ")"), "«word:profile.requires» 0 (" + min64 + ")", "false", "false"},
		{"lazy or", boolOutput("profile.expects(" + min64 + ", -1)"), "«word:profile.expects» 0 (" + min64 + ") (-1)", "false", "false"},
		{"needed right operand", boolOutput("profile.expects(" + min64 + ", 0)"), "«word:profile.expects» 0 (" + min64 + ") 0", "false", overflow},
		{"last available frame", lawDepthProbe(255), "«word:math.abs» 255 7", "7", "7"},
		{"word frame limit", lawDepthProbe(256), "«word:math.abs» 256 7", depth, depth},
	}

	t.Run("Lean signed 128-bit interpreter model", func(t *testing.T) {
		var probe, expected strings.Builder
		probe.WriteString(`import LawModel
open ZhexLaw

def showOutcome [ToString α] : Laws.Outcome α → String
  | .ok value => toString value
  | .error .integerOverflow => "integer-overflow"
  | .error .divisionByZero => "division-zero"
  | .error .invalidShiftCount => "int-shift-count"
  | .error .depthLimit => "depth-limit"
  | .error .indexRange => "list-range"
  | .error (.propagated e) => e.code

`)
		for _, tc := range cases {
			fmt.Fprintf(&probe, "#eval IO.println (showOutcome (%s))\n", tc.lean)
			fmt.Fprintln(&expected, tc.int128)
		}
		work := t.TempDir()
		toolchain := strings.TrimSpace(readLawFixture(t, "../../laws/lean-toolchain"))
		lean, err := pinnedLean(toolchain)
		if err != nil {
			t.Fatal(err)
		}
		lean, err = workingLean(lean, work, toolchain)
		if err != nil {
			t.Fatal(err)
		}
		writeLawFixture(t, work, "Laws.lean", readLawFixture(t, "../../laws/Laws.lean"))
		writeLawFixture(t, work, "LawModel.lean", model)
		writeLawFixture(t, work, "Probe.lean", probe.String())
		var log bytes.Buffer
		for _, module := range []string{"Laws", "LawModel"} {
			if err := runLean(lean, work, &log, "-o", module+".olean", module+".lean"); err != nil {
				t.Fatalf("checking %s: %v\n%s", module, err, &log)
			}
		}
		log.Reset()
		if err := runLean(lean, work, &log, "Probe.lean"); err != nil || log.String() != expected.String() {
			t.Fatalf("Lean probes: %v\ngot  %q\nwant %q", err, &log, &expected)
		}
	})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := imports + tc.body
			var interpreted bytes.Buffer
			interpreterErr := lang.RunWithModules(entry, source, strings.NewReader(""), &interpreted, nil, nil, resolve)
			wantOutput, wantNativeError := tc.int128+"\n", ""
			if tc.int128 == overflow || tc.int128 == depth {
				if got := lawDiagnosticCode(t, interpreterErr); got != tc.int128 {
					t.Fatalf("interpreter diagnostic = %q, want %q", got, tc.int128)
				}
				wantOutput, wantNativeError = "", interpreterErr.Error()+"\n"
			} else if interpreterErr != nil {
				t.Fatal(interpreterErr)
			}
			if interpreted.String() != wantOutput {
				t.Fatalf("interpreter stdout = %q, want %q", &interpreted, wantOutput)
			}

			dir := t.TempDir()
			nativeDir := filepath.Join(dir, "probe-native")
			if err := native.Compile(entry, source, nativeDir, resolve); err != nil {
				t.Fatalf("compile native: %v", err)
			}
			binary := filepath.Join(nativeDir, "probe-native")
			if runtime.GOOS == "windows" {
				binary += ".exe"
			}
			checkLawProcess(t, "native", exec.Command(binary), wantOutput, wantNativeError)

			wasmPath := filepath.Join(dir, "probe.wasm")
			wasmErr := wasm.Compile(entry, source, wasmPath, resolve, lang.WatSkinBrowser)
			if tc.browser == fence {
				if got := lawDiagnosticCode(t, wasmErr); got != fence {
					t.Fatalf("Browser Wasm compile diagnostic = %q, want %q", got, fence)
				}
				return
			}
			if wasmErr != nil {
				t.Fatalf("compile Browser Wasm: %v", wasmErr)
			}
			browserOutput, browserError := tc.browser+"\n", ""
			switch tc.browser {
			case overflow:
				browserOutput, browserError = "", "runtime error: integer overflow\n"
			case depth:
				browserOutput, browserError = "", "runtime error: word call depth limit of 256 exceeded\n"
			}
			runner := filepath.Join("..", "..", "internal", "wasm", "testdata", "run.mjs")
			checkLawProcess(t, "Browser Wasm", exec.Command(node, runner, wasmPath), browserOutput, browserError)
		})
	}
}

func lawDepthProbe(depth int) string {
	var source strings.Builder
	source.WriteString("word hop0(n: Int) -> Int\n    math.abs(n)\n")
	for i := 1; i < depth; i++ {
		fmt.Fprintf(&source, "word hop%d(n: Int) -> Int\n    hop%d(n)\n", i, i-1)
	}
	fmt.Fprintf(&source, "print(hop%d(7))\n", depth-1)
	return source.String()
}

func lawDiagnosticCode(t *testing.T, err error) string {
	t.Helper()
	report, ok := lang.Report(err)
	if !ok {
		t.Fatalf("expected a Zhex diagnostic, got %v", err)
	}
	var diagnostic struct{ Code string }
	if err := json.Unmarshal([]byte(report), &diagnostic); err != nil {
		t.Fatal(err)
	}
	return diagnostic.Code
}

func checkLawProcess(t *testing.T, backend string, cmd *exec.Cmd, wantOutput, wantError string) {
	t.Helper()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	wantExit := 0
	if wantError != "" {
		wantExit = 1
	}
	if cmd.ProcessState.ExitCode() != wantExit || string(stdout) != wantOutput || stderr.String() != wantError {
		t.Fatalf("%s: %v\nstdout = %q, want %q\nstderr = %q, want %q", backend, err, stdout, wantOutput, &stderr, wantError)
	}
}
