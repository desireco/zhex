package native

import (
	"encoding/json"
	"strings"
	"testing"

	"zhex/internal/lang"
)

// TestNativeReporterFence pins #274. Installing an error reporter is
// outside the native subset, and the refusal is the fence on the call
// itself. The checker types the reporter argument by hand — a bare word
// name with no binding to emit — so the fence must come before the
// arguments are emitted; emitting them first crashed the emitter on a
// program that had passed the check.
func TestNativeReporterFence(t *testing.T) {
	for _, tc := range []struct{ name, reporter string }{
		{"annotated", "word report(problem: Error) -> Unit\n    print(error.code(problem))\n"},
		{"inferred", "word report(problem: Error)\n    print(error.code(problem))\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.reporter + "error.set-reporter(report)\n"
			if _, err := lang.Compile("main.zhex", source); err != nil {
				t.Fatalf("the interpreter must accept the program: %v", err)
			}
			// a panic here is the crash the ticket describes
			_, err := lang.CompileNativeSource("main.zhex", source, nil)
			if err == nil {
				t.Fatal("reporter registration compiled; expected a not-available-in-build fence")
			}
			reportJSON, ok := lang.Report(err)
			if !ok {
				t.Fatalf("fence error is not a diagnostic: %v", err)
			}
			var report struct{ Code, Message, Hint string }
			if err := json.Unmarshal([]byte(reportJSON), &report); err != nil {
				t.Fatal(err)
			}
			if report.Code != "not-available-in-build" {
				t.Fatalf("fence code = %q, want not-available-in-build (%v)", report.Code, err)
			}
			// the fence names the call, not the reporter word it carries
			if !strings.HasPrefix(report.Message, "error.set-reporter ") {
				t.Fatalf("fence message = %q, want it to name error.set-reporter", report.Message)
			}
			if !strings.Contains(report.Hint, "zhex run") {
				t.Fatalf("fence hint = %q, want the run-it-with-zhex-run hint", report.Hint)
			}
		})
	}
}
