package lang

// engineBoundaryWords names the host words the browser engine build cannot
// honor: every filesystem word, console.arg, env.load (itself a file read),
// env.all (no process environment snapshot), the process seam (#333 —
// proc.run and proc.open-url), duration.sleep (#334 — Go's timer would
// block the synchronous worker and the browser has no OS signals to
// interrupt it), the terminal.* vocabulary (#338 — a browser tab owns
// no tty), and the net.* HTTP client seam with its streaming body readers
// (#331, #332 — a compiled browser build has no networking path). The pure lexical path words (file.join,
// file.base, file.extension, file.directory-of), read-line and console.read-all against the
// supplied stdin, console.write and console.err-write against the engine's
// output streams,
// console.args-count (always 0), env.get (always Option.None), and the pure
// duration words keep working there.
// Only the js build consults this set — boundary_js.go wires it,
// boundary_other.go keeps every other build unfenced.
var engineBoundaryWords = map[string]bool{
	"file.read":                true,
	"file.read-bytes":          true,
	"file.read-lossy":          true,
	"file.open-bytes":          true,
	"file.read-chunk":          true,
	"file.open":                true,
	"file.write":               true,
	"file.write-bytes":         true,
	"file.list":                true,
	"file.exists":              true,
	"file.size":                true,
	"file.modified":            true,
	"file.free-space":          true,
	"file.make-folder":         true,
	"file.delete":              true,
	"file.delete-tree":         true,
	"file.move":                true,
	"file.sync":                true,
	"file.set-mode":            true,
	"file.write-private":       true,
	"file.make-folder-private": true,
	"file.make-temp-folder":    true,
	"file.lock":                true,
	"file.unlock":              true,
	"console.arg":              true,
	"console.options":          true,
	"env.load":                 true,
	"env.all":                  true,
	"proc.run":                 true,
	"proc.open-url":            true,
	"proc.spawn":               true,
	"proc.write-line":          true,
	"proc.write-bytes":         true,
	"proc.close-stdin":         true,
	"proc.read-line":           true,
	"proc.wait":                true,
	"proc.ended":               true,
	"proc.kill":                true,
	"duration.sleep":           true,
	"terminal.stdin-is-tty":    true,
	"terminal.stdout-is-tty":   true,
	"terminal.stderr-is-tty":   true,
	"terminal.enter-raw":       true,
	"terminal.leave-raw":       true,
	"terminal.read-key":        true,
	"terminal.size":            true,
	"net.fetch":                true,
	"net.status":               true,
	"net.status-text":          true,
	"net.url":                  true,
	"net.headers":              true,
	"net.response-stream":      true,
	"net.close-response":       true,
	"net.listen":               true,
	"net.port":                 true,
	"net.accept":               true,
	"net.method":               true,
	"net.request-url":          true,
	"net.request-headers":      true,
	"net.request-stream":       true,
	"net.respond":              true,
	"net.respond-stream":       true,
	"net.write-chunk":          true,
	"net.finish-response":      true,
	"net.close-request":        true,
	"net.close-listener":       true,
	"net.read-line":            true,
	"net.read-chunk":           true,
	"net.used":                 true,
	"net.close":                true}

// engineBoundary is the coded capability fence shared by the js build's word
// and stream seams: not-available-in-build naming the word, catchable inside
// the word's own Result like any file failure.
func engineBoundary(pos position, name string) error {
	return withHint(errorAt(pos, CodeNotAvailableInBuild, "%s is not available in this build", name),
		"this engine build does not provide this word; run the program with zhex run instead")
}
