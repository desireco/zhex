package native

import "testing"

// TestNativeJSONParseFailureDiagnostics: the runtime's json.parse failures
// agree with the interpreter's — code, message, and the offset detail read
// back through error.detail. The surrogate failure used to carry another
// message and offset 0.
func TestNativeJSONParseFailureDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"unpaired-surrogate", "let tree = json.parse(\"{\\\"a\\\": \\\"x\\\\ud800y\\\"}\") catch problem\n    print(error.code(problem))\n    print(error.detail(problem, \"offset\"))\n    print(error.message(problem))\n    Json.Null\n"},
		{"surrogate-pair", "let tree = json.parse(\"\\\"\\\\ud83c\\\\udf89\\\"\") try\nmatch tree\n    case Json.Text(value)\n        print(value)\n    case _\n        print(\"other\")\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { diffCase(t, tc.name, tc.source, "") })
	}
}
