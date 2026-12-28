package native

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestNativeJSONParseFailureDiagnostics: the runtime's json.parse failures
// agree with the interpreter's — code, message, and the offset detail read
// back through error.detail. The surrogate failure used to carry another
// message and offset 0.
func TestNativeJSONParseFailureDiagnostics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source string }{
		{"unpaired-surrogate", "let tree = json.parse(\"{\\\"a\\\": \\\"x\\\\ud800y\\\"}\") catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"offset\"))\n    print(error.message(problem))\n    Json.Null\n"},
		{"surrogate-pair", "let tree = json.parse(\"\\\"\\\\ud83c\\\\udf89\\\"\") try\nmatch tree\n    case Json.Text(value)\n        print(value)\n    case _\n        print(\"other\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
}

// zhexJSONString quotes text as a Zhex string literal for the shared cases.
func zhexJSONString(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`).Replace(text) + `"`
}

// loadJSONSyntaxCases reads the malformed JSON documents shared by the
// interpreter, native, WASI, and browser differential tests.
func loadJSONSyntaxCases(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "lang", "testdata", "json-syntax-cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		raw, err := strconv.Unquote(line)
		if err != nil {
			t.Fatalf("case %q: %v", line, err)
		}
		cases = append(cases, raw)
	}
	return cases
}

// TestNativeJSONSyntaxCases: every malformed JSON case the WebAssembly
// differential runs also agrees between the interpreter and a native binary,
// including the message, path, and offset a program can read.
func TestNativeJSONSyntaxCases(t *testing.T) {
	t.Parallel()
	var source strings.Builder
	source.WriteString(`word report(problem: Error)
    print(error.code(problem) + " | " + error.message(problem) + " | " + error.detail(problem, "path") + " | " + error.detail(problem, "offset"))

word parse(raw: String)
    let tree = json.parse(raw) catch problem
        report(problem)
        Json.Null

word decode(raw: String)
    let value = json.decode(raw, 0) catch problem
        report(problem)
        0

`)
	for _, raw := range loadJSONSyntaxCases(t) {
		quoted := zhexJSONString(raw)
		source.WriteString("parse(" + quoted + ")\ndecode(" + quoted + ")\n")
	}
	diffCase(t, "json-syntax-cases", source.String(), "")
}
