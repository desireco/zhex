package lang

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// engineBoundaryWords is pinned exactly: the browser engine build fences the
// filesystem words, console.arg, env.load (itself a file read), env.all,
// the process seam proc.run and proc.open-url (#333), and the net.*
// HTTP client seam,
// duration.sleep (#334: a blocking timer would stall the synchronous worker
// and there are no OS signals to interrupt it), the terminal.* vocabulary
// (#338: a browser tab owns no tty), and the net.* HTTP client seam (#331:
// a compiled browser build has no networking path), and nothing else. The
// pure lexical path words (file.join, file.base, file.extension,
// file.directory-of), read-line against the supplied stdin, console.write and
// console.err-write against the engine's output streams, console.args-count
// (always 0), env.get (always Option.None), and the pure duration words keep
// working there, so a fence on any of them would break working programs.
const wantBoundaryWords = "console.arg console.options duration.sleep env.all env.load file.delete file.delete-tree file.exists file.free-space file.list file.lock file.make-folder file.make-folder-private file.make-temp-folder file.modified file.move file.open file.open-bytes file.read file.read-bytes file.read-chunk file.read-lossy file.set-mode file.size file.sync file.unlock file.write file.write-bytes file.write-private net.accept net.close net.close-listener net.close-request net.close-response net.fetch net.finish-response net.headers net.listen net.method net.port net.read-chunk net.read-line net.request-headers net.request-stream net.request-url net.respond net.respond-stream net.response-stream net.status net.status-text net.url net.used net.write-chunk proc.close-stdin proc.ended proc.kill proc.open-url proc.read-line proc.run proc.spawn proc.wait proc.write-bytes proc.write-line terminal.enter-raw terminal.leave-raw terminal.read-key terminal.size terminal.stderr-is-tty terminal.stdin-is-tty terminal.stdout-is-tty"

func TestEngineBoundaryWordsPinned(t *testing.T) {
	names := make([]string, 0, len(engineBoundaryWords))
	for name := range engineBoundaryWords {
		names = append(names, name)
	}
	sort.Strings(names)
	if got := strings.Join(names, " "); got != wantBoundaryWords {
		t.Fatalf("boundary words = %q, want %q", got, wantBoundaryWords)
	}
	for name := range engineBoundaryWords {
		if !HostWord(name) {
			t.Errorf("%q is not a host word", name)
		}
	}
	for _, working := range []string{"file.join", "file.base", "file.extension", "file.directory-of", "read-line", "console.write", "console.err-write", "console.args-count", "env.get", "file.read-line", "file.close", "duration.new", "duration.parse", "duration.to-string", "duration.from-milliseconds", "duration.to-milliseconds", "duration.between", "instant.now", "timezone.system", "date.today"} {
		if engineBoundaryWords[working] {
			t.Errorf("%q is fenced; it works in the browser engine build", working)
		}
	}
}

// The fence diagnostic itself: the code cataloged for both builds, the
// message naming the word, the hint naming the honest fix, and the JSON
// report carrying the code.
func TestEngineBoundaryDiagnostic(t *testing.T) {
	err := engineBoundary(position{file: "playground", line: 3, column: 5}, "file.read")
	d, ok := err.(*diagnostic)
	if !ok {
		t.Fatalf("boundary error is a %T, want *diagnostic", err)
	}
	if d.code != CodeNotAvailableInBuild {
		t.Fatalf("code = %q, want %q", d.code, CodeNotAvailableInBuild)
	}
	if d.message != "file.read is not available in this build" {
		t.Fatalf("message = %q", d.message)
	}
	if !strings.Contains(d.hint, "zhex run") {
		t.Fatalf("hint %q does not name zhex run", d.hint)
	}
	reportJSON, ok := Report(err)
	if !ok {
		t.Fatalf("boundary error does not report: %v", err)
	}
	var report struct{ Code string }
	if err := json.Unmarshal([]byte(reportJSON), &report); err != nil {
		t.Fatal(err)
	}
	if report.Code != string(CodeNotAvailableInBuild) {
		t.Fatalf("report code = %q", report.Code)
	}
	// the hint covers every fenced word honestly (#334 widened it from the
	// filesystem-only wording when duration.sleep joined the set)
	if d.hint != "this engine build does not provide this word; run the program with zhex run instead" {
		t.Fatalf("hint = %q", d.hint)
	}
	sleepErr := engineBoundary(position{file: "playground", line: 1, column: 1}, "duration.sleep")
	sleepDiag, ok := sleepErr.(*diagnostic)
	if !ok || sleepDiag.message != "duration.sleep is not available in this build" || sleepDiag.hint != d.hint {
		t.Fatalf("sleep boundary = %v", sleepErr)
	}
}

// The interpreter's own builds never fence a word; only the js engine build
// carries the capability boundary (boundary_js.go).
func TestEngineBoundarySilentOffJs(t *testing.T) {
	for name := range engineBoundaryWords {
		x := &expression{text: name, pos: position{file: "playground", line: 1, column: 1}}
		if err := wordBoundary(x); err != nil {
			t.Errorf("%s fenced on a non-js build: %v", name, err)
		}
	}
	if err := streamBoundary(position{}); err != nil {
		t.Errorf("file.stream fenced on a non-js build: %v", err)
	}
}
