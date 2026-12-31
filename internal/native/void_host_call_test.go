package native

import (
	"path/filepath"
	"strconv"
	"testing"
)

// TestNativeVoidHostWordsWithFallibleArgs verifies #596: Unit-returning host
// words (proc.kill, proc.close-stdin, net.close-listener, net.close-request,
// file.close, file.unlock, console.err, print) build and run natively when
// called with arguments whose evaluation can fail (such as list indexing).
func TestNativeVoidHostWordsWithFallibleArgs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.txt")
	lockPath := filepath.Join(dir, "demo.lock")

	source := `word close-req(reqs: List<NetRequest>) -> Unit
    net.close-request(reqs[0])

word log-err(msgs: List<String>) -> Unit
    console.err(msgs[0])

let no-env: Map<String, String> = {}
let procs = [proc.spawn(["sleep", "9"], ".", true, no-env, "discard") try]
proc.close-stdin(procs[0])
proc.kill(procs[0])
let _k = proc.kill(procs[0])

let listeners = [net.listen("127.0.0.1", 0) try]
net.close-listener(listeners[0])
let _l = net.close-listener(listeners[0])

file.write("hi\n", ` + strconv.Quote(sample) + `) try
let files = [file.open(` + strconv.Quote(sample) + `) try]
file.close(files[0])

let locks = [file.lock(` + strconv.Quote(lockPath) + `) try]
file.unlock(locks[0])

let msgs = ["ok"]
print(msgs[0])
`
	diffCase(t, "native-void-host-words-indexed", source, "")
}
