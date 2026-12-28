package main

import (
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestEngineNamesTheCaller pins #401 in the browser engine: a failure inside
// a standard module reports the same caller the interpreter does, in the
// --report=json envelope of a one-shot run.
func TestEngineNamesTheCaller(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := "use std/jsonrpc\nlet m = jsonrpc.parse(\"nope\") try\nprint(1)\n"
	interpreted := lang.Run("playground", source, strings.NewReader(""), &strings.Builder{})
	want, ok := lang.Report(interpreted)
	if !ok || !strings.Contains(want, `"caller_file":"playground","caller_line":2,`) {
		t.Fatalf("interpreter report %q (%v)", want, interpreted)
	}
	result := runProbe(t, source, "")
	if result.Exit != 1 || result.Report != want {
		t.Fatalf("engine exit %d report %q, want %q", result.Exit, result.Report, want)
	}
}
