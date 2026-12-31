//go:build !js

package zhexrt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Diagnostic codes for the proc.* words. Nonzero exit statuses are data,
// never errors; these codes cover validation, launch, and stream failures.
const (
	CodeProcessSpawn = "process-spawn"
	CodeProcessIO    = "process-io"
)

// procChunkSize is the reader goroutine's read chunk.
const procChunkSize = 32768

// procStderrInherit and procStderrDiscard are the pipe-free stderr modes;
// "file:<path>" is the third. Stderr is never a parent-read pipe, so a
// chatty child cannot deadlock an unread buffer.
const (
	procStderrInherit = "inherit"
	procStderrDiscard = "discard"
	procStderrFile    = "file:"
)

// Proc is one spawned child process: stdin/stdout pipes, a routed stderr,
// its own process group, and the always-reap wait goroutine.
type Proc struct {
	argv0   string
	workdir string
	pid     int64

	mu          sync.Mutex
	terminated  bool // killed, or ended and reaped with pipes released
	stdin       *os.File
	stdout      *os.File
	stdinClosed bool
	exitCode    int64
	waitErr     error // non-ExitError wait failure (rare); surfaced as process-io other

	exitDone chan struct{}
	killFn   func()

	// Reader state: one lazy goroutine is the sole reader of stdout and hands
	// raw chunks over; the calling proc.read-line frames them under its own
	// max-bytes, so the reader never reads ahead by more than one chunk. The
	// rest of an over-cap line is dropped by the reader itself, so a child
	// still writing it is never left blocked between calls.
	readerOnce sync.Once
	arrived    chan struct{} // capacity 1; the reader made progress
	room       chan struct{} // capacity 1; the slot emptied or a discard began
	done       chan struct{} // closed by terminate; releases the reader

	slotMu     sync.Mutex     // guards slot and discarding
	slot       *procReadChunk // the one chunk handed over, nil when taken
	discarding bool           // past the cap; dropping until the next LF

	readMu  sync.Mutex // serializes read-line calls and guards the fields below
	pending []byte     // unconsumed bytes, preserved across timeouts
	scan    int        // prefix of pending already known to hold no LF
	eof     bool       // the reader reached the end of the stream
	readErr error      // a stream failure, reported once
}

// procReadChunk is one reader step: the bytes of one read, or the error that
// ended the stream (io.EOF for a normal end).
type procReadChunk struct {
	data []byte
	err  error
}

func procSpawnResult[T any](pos Pos, reason, format string, args ...any) Result[T] {
	return processResultError[T](pos, CodeProcessSpawn, "proc.spawn", reason, format, args...)
}

func procIOResult[T any](pos Pos, operation, reason, format string, args ...any) Result[T] {
	return processResultError[T](pos, CodeProcessIO, operation, reason, format, args...)
}

// ProcSummary renders a Proc for traces and REPL echoes: proc(<pid>).
func ProcSummary(p *Proc) string {
	if p == nil {
		return "proc(0)"
	}
	return fmt.Sprintf("proc(%d)", p.pid)
}

// ProcPid returns the child's process id (0 for a released handle).
func ProcPid(p *Proc) int64 {
	if p == nil {
		return 0
	}
	return p.pid
}

// validateProcInt64 converts an Int argument that must fit int64 and be at
// least zero (or positive, per lowerBound one-based meaning below).
func procInt64(pos Pos, v Int, operation, name string, positive bool) (int64, Result[Unit]) {
	if !v.Fits64() {
		if positive {
			return 0, procIOResult[Unit](pos, operation, "invalid-argument", "%s requires a positive %s", operation, name)
		}
		return 0, procIOResult[Unit](pos, operation, "invalid-argument", "%s requires a non-negative %s", operation, name)
	}
	n := v.AsInt64()
	if positive && n <= 0 {
		return 0, procIOResult[Unit](pos, operation, "invalid-argument", "%s requires a positive %s, got %d", operation, name, n)
	}
	if !positive && n < 0 {
		return 0, procIOResult[Unit](pos, operation, "invalid-argument", "%s requires a non-negative %s, got %d", operation, name, n)
	}
	return n, Result[Unit]{}
}

func procDurationMillis(pos Pos, ms int64, operation string) (time.Duration, Result[Unit]) {
	if ms > maxDurationMillis {
		return 0, procIOResult[Unit](pos, operation, "invalid-argument", "%s timeout is outside the supported range, got %d ms", operation, ms)
	}
	return time.Duration(ms) * time.Millisecond, Result[Unit]{}
}

// ProcSpawn is proc.spawn: explicit argv, a real workdir, inherit-or-explicit
// env, and a stderr mode that routes stderr at an fd at spawn time so a
// chatty child can never deadlock an unread pipe. The child runs in its own
// process group so wait-timeout and kill terminate the whole tree.
func ProcSpawn(pos Pos, argv *List[string], workdir string, inheritEnv bool, env *Map[string, string], stderrMode string, cancel *Cancel) Result[*Proc] {
	if cancel.Pending() {
		cancel.Consume()
		return CancelledResult[*Proc](pos, "proc.spawn")
	}
	if argv == nil || len(argv.Items) == 0 {
		return procSpawnResult[*Proc](pos, "invalid-argument", "proc.spawn requires a non-empty argv")
	}
	for _, arg := range argv.Items {
		if strings.ContainsRune(arg, 0) {
			return procSpawnResult[*Proc](pos, "invalid-argument", "proc.spawn argv must not contain NUL bytes")
		}
	}
	if argv.Items[0] == "" {
		return procSpawnResult[*Proc](pos, "invalid-argument", "proc.spawn requires a non-empty argv[0]")
	}
	if env != nil {
		for _, entry := range env.Rows() {
			if entry.Key == "" || strings.ContainsAny(entry.Key, "=\x00") {
				return procSpawnResult[*Proc](pos, "invalid-argument", "proc.spawn env key %q is empty or contains = or NUL", entry.Key)
			}
			if strings.ContainsRune(entry.Value, 0) {
				return procSpawnResult[*Proc](pos, "invalid-argument", "proc.spawn env value for %q contains NUL", entry.Key)
			}
		}
	}
	stderrSink, check := procStderrSink(pos, stderrMode)
	if check.Err != nil {
		return Result[*Proc]{Err: check.Err}
	}
	// The parent's copy of a log file goes on every path; the child holds its
	// own dup. The inherited os.Stderr stays open.
	if f, ok := stderrSink.(*os.File); ok && f != os.Stderr {
		defer f.Close()
	}
	info, statErr := os.Stat(workdir)
	if statErr != nil {
		return procSpawnResult[*Proc](pos, "workdir", "proc.spawn workdir %q is not a directory: %v", workdir, statErr)
	}
	if !info.IsDir() {
		return procSpawnResult[*Proc](pos, "workdir", "proc.spawn workdir %q is not a directory", workdir)
	}

	cmd := exec.Command(argv.Items[0], argv.Items[1:]...)
	cmd.Dir = workdir
	cmd.Env = buildProcessEnv(inheritEnv, env)
	stdinRead, stdinWrite, pipeErr := os.Pipe()
	if pipeErr != nil {
		return procSpawnResult[*Proc](pos, "other", "proc.spawn could not create pipes: %v", pipeErr)
	}
	stdoutRead, stdoutWrite, pipeErr := os.Pipe()
	if pipeErr != nil {
		stdinRead.Close()
		stdinWrite.Close()
		return procSpawnResult[*Proc](pos, "other", "proc.spawn could not create pipes: %v", pipeErr)
	}
	cmd.Stdin = stdinRead
	cmd.Stdout = stdoutWrite
	cmd.Stderr = stderrSink
	configureProcessGroup(cmd)
	if startErr := cmd.Start(); startErr != nil {
		stdinRead.Close()
		stdinWrite.Close()
		stdoutRead.Close()
		stdoutWrite.Close()
		return procSpawnResult[*Proc](pos, "launch", "proc.spawn could not launch %q: %v", argv.Items[0], startErr)
	}
	attachProcessGroup(cmd)
	// The child holds its own dups; the parent copies of the child ends go.
	stdinRead.Close()
	stdoutWrite.Close()
	p := &Proc{
		argv0:    argv.Items[0],
		workdir:  workdir,
		pid:      int64(cmd.Process.Pid),
		stdin:    stdinWrite,
		stdout:   stdoutRead,
		exitDone: make(chan struct{}),
		arrived:  make(chan struct{}, 1),
		room:     make(chan struct{}, 1),
		done:     make(chan struct{}),
	}
	p.killFn = func() { killProcessGroup(cmd) }
	go func() {
		waitErr := cmd.Wait()
		releaseProcessGroup(cmd)
		p.mu.Lock()
		if waitErr == nil {
			p.exitCode = 0
		} else {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				p.exitCode = int64(exitErr.ExitCode())
			} else {
				p.waitErr = waitErr
				p.exitCode = -1
			}
		}
		p.mu.Unlock()
		close(p.exitDone)
	}()
	return Ok(p)
}

// procStderrSink validates stderr-mode and returns the child's stderr: the
// parent's stderr for "inherit", nil for "discard" (os/exec routes nil at
// /dev/null), or an append log for "file:<path>". Stderr is never a pipe a
// parent would have to drain. The caller closes its copy of a log file, never
// the inherited os.Stderr.
func procStderrSink(pos Pos, mode string) (io.Writer, Result[Unit]) {
	switch {
	case mode == procStderrInherit:
		return os.Stderr, Result[Unit]{}
	case mode == procStderrDiscard:
		return nil, Result[Unit]{}
	case strings.HasPrefix(mode, procStderrFile):
		path := mode[len(procStderrFile):]
		if path == "" || strings.ContainsRune(path, 0) {
			return nil, procSpawnResult[Unit](pos, "invalid-argument", "proc.spawn stderr-mode %q is not inherit, discard, or file:<path>", mode)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
		if err != nil {
			return nil, procSpawnResult[Unit](pos, "other", "proc.spawn could not open stderr log %q: %v", path, err)
		}
		return f, Result[Unit]{}
	default:
		return nil, procSpawnResult[Unit](pos, "invalid-argument", "proc.spawn stderr-mode %q is not inherit, discard, or file:<path>", mode)
	}
}

func (p *Proc) terminatedProc() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.terminated
}

// ensureReader starts the single lazy reader goroutine on the first
// proc.read-line; a spawned child whose stdout is never read pays nothing.
func (p *Proc) ensureReader() {
	p.readerOnce.Do(func() {
		// Capture the read end once: terminate nils the field under the lock
		// and closes the captured handle to unblock the reader.
		p.mu.Lock()
		out := p.stdout
		p.mu.Unlock()
		if out != nil {
			go p.runReader(out)
		}
	})
}

// runReader is the sole reader of the stdout pipe. It ends with the stream,
// or when terminate closes done while it waits for a caller.
func (p *Proc) runReader(out *os.File) {
	buf := make([]byte, procChunkSize)
	for {
		n, err := out.Read(buf)
		step := procReadChunk{data: append([]byte(nil), buf[:n]...), err: err}
		for !p.offer(&step) {
			select {
			case <-p.room:
			case <-p.done:
				return
			}
		}
		if err != nil {
			_ = out.Close()
			return
		}
	}
}

// notify marks a capacity-1 signal channel without blocking.
func notify(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// offer hands step to the callers, after dropping what belongs to an over-cap
// line; false means the previous chunk is still waiting to be taken.
func (p *Proc) offer(step *procReadChunk) bool {
	p.slotMu.Lock()
	defer p.slotMu.Unlock()
	p.trim(step)
	if len(step.data) > 0 || step.err != nil {
		if p.slot != nil {
			return false
		}
		p.slot = step
	}
	notify(p.arrived)
	return true
}

// trim drops the bytes of step that belong to an over-cap line. The caller
// holds slotMu.
func (p *Proc) trim(step *procReadChunk) {
	if !p.discarding {
		return
	}
	if i := bytes.IndexByte(step.data, '\n'); i >= 0 {
		p.discarding = false
		step.data = step.data[i+1:]
	} else {
		step.data = nil
	}
}

// discardLine drops the rest of the current line: what is already handed
// over here, what is still to come in the reader.
func (p *Proc) discardLine() {
	p.slotMu.Lock()
	p.discarding = true
	if p.slot != nil {
		p.trim(p.slot)
		if len(p.slot.data) == 0 && p.slot.err == nil {
			p.slot = nil
		}
	}
	p.slotMu.Unlock()
	notify(p.room)
}

// absorb moves the handed-over chunk, if any, to the pending bytes. The
// caller holds readMu.
func (p *Proc) absorb() bool {
	p.slotMu.Lock()
	step := p.slot
	p.slot = nil
	p.slotMu.Unlock()
	if step == nil {
		return false
	}
	notify(p.room)
	p.pending = append(p.pending, step.data...)
	if step.err != nil {
		p.eof = true
		if !errors.Is(step.err, io.EOF) {
			p.readErr = step.err
		}
	}
	return true
}

// takeLine settles the call from the pending bytes under this call's cap;
// done is false while more bytes are needed. The caller holds readMu.
func (p *Proc) takeLine(pos Pos, limit int64) (Result[Option[string]], bool) {
	tooLarge := func() (Result[Option[string]], bool) {
		return procIOResult[Option[string]](pos, "proc.read-line", "too-large", "proc.read-line line exceeds the max-bytes limit"), true
	}
	if i := bytes.IndexByte(p.pending[p.scan:], '\n'); i >= 0 {
		end := p.scan + i
		line := procChomp(p.pending[:end])
		if end+1 == len(p.pending) {
			p.pending = nil
		} else {
			p.pending = p.pending[end+1:]
		}
		p.scan = 0
		if int64(len(line)) > limit {
			return tooLarge()
		}
		return Ok(Some(UTF8DecodeLossy(line))), true
	}
	p.scan = len(p.pending)
	// A trailing CR may still be half of a CRLF pair, so it does not count.
	if int64(overCapBytes(p.pending)) > limit {
		p.pending, p.scan = nil, 0
		if !p.eof {
			p.discardLine()
		}
		return tooLarge()
	}
	if !p.eof {
		return Result[Option[string]]{}, false
	}
	rest := p.pending
	p.pending, p.scan = nil, 0
	if err := p.readErr; err != nil {
		// A dead stream never yields another line: report it once, then None.
		p.readErr = nil
		return procIOResult[Option[string]](pos, "proc.read-line", "read-failed", "proc.read-line failed: %v", err), true
	}
	if len(rest) > 0 {
		if int64(len(rest)) > limit {
			return tooLarge()
		}
		// An unterminated final line is delivered once, verbatim (including
		// any trailing CR), then the sticky EOF.
		return Ok(Some(UTF8DecodeLossy(rest))), true
	}
	return Ok(None[string]()), true
}

// procChomp strips one CR immediately before the LF that ended the line. A CR
// not immediately before a line break is data, and an unterminated final
// line keeps its trailing CR verbatim.
func procChomp(line []byte) []byte {
	if len(line) > 0 && line[len(line)-1] == '\r' {
		return line[:len(line)-1]
	}
	return line
}

// terminate kills the process group, releases the pipes, and reaps the
// child. Idempotent; every path (kill, wait timeout, wait cancel) funnels
// here so no child tree leaks.
func (p *Proc) terminate() {
	p.mu.Lock()
	if p.terminated {
		p.mu.Unlock()
		return
	}
	p.terminated = true
	close(p.done)
	kill := p.killFn
	stdin := p.stdin
	stdout := p.stdout
	p.stdin = nil
	p.stdout = nil
	p.mu.Unlock()
	if kill != nil {
		kill()
	}
	if stdin != nil {
		stdin.Close()
	}
	if stdout != nil {
		stdout.Close() // unblocks the reader goroutine
	}
	<-p.exitDone
}

// reapExitCode is proc.wait's answer once the child is reaped: the recorded
// status, or process-io other for a non-exit wait failure.
func (p *Proc) reapExitCode(pos Pos) Result[Int] {
	p.mu.Lock()
	code, waitErr := p.exitCode, p.waitErr
	p.mu.Unlock()
	if waitErr != nil {
		return procIOResult[Int](pos, "proc.wait", "other", "proc.wait could not read the exit status: %v", waitErr)
	}
	return Ok(I64(code))
}

// ProcWriteLine is proc.write-line: the UTF-8 line plus exactly one LF, one
// direct write to the stdin pipe (no userspace buffer, so the write has
// completed to the OS when this returns).
func ProcWriteLine(pos Pos, p *Proc, line string, cancel *Cancel) Result[Unit] {
	if cancel.Pending() {
		cancel.Consume()
		return CancelledResult[Unit](pos, "proc.write-line")
	}
	data := append([]byte(line), '\n')
	return procWrite(pos, p, data, "proc.write-line")
}

// ProcWriteBytes is proc.write-bytes: the raw Bytes payload, one direct
// write, flushed to the OS when this returns.
func ProcWriteBytes(pos Pos, p *Proc, data Bytes, cancel *Cancel) Result[Unit] {
	if cancel.Pending() {
		cancel.Consume()
		return CancelledResult[Unit](pos, "proc.write-bytes")
	}
	return procWrite(pos, p, data.data, "proc.write-bytes")
}

func procWrite(pos Pos, p *Proc, data []byte, operation string) Result[Unit] {
	if p == nil {
		return procIOResult[Unit](pos, operation, "closed", "proc stdin is closed")
	}
	p.mu.Lock()
	closed := p.terminated || p.stdinClosed
	stdin := p.stdin
	p.mu.Unlock()
	if closed || stdin == nil {
		return procIOResult[Unit](pos, operation, "closed", "proc stdin is closed")
	}
	if _, err := stdin.Write(data); err != nil {
		return procIOResult[Unit](pos, operation, "write-failed", "proc write failed: %v", err)
	}
	return Result[Unit]{}
}

// ProcCloseStdin closes the stdin write end, signaling EOF to the child.
// Idempotent; a second call and a call after kill are no-ops.
func ProcCloseStdin(p *Proc) Unit {
	if p == nil {
		return Unit{}
	}
	p.mu.Lock()
	if p.stdinClosed {
		p.mu.Unlock()
		return Unit{}
	}
	p.stdinClosed = true
	stdin := p.stdin
	p.mu.Unlock()
	if stdin != nil {
		stdin.Close()
	}
	return Unit{}
}

// ProcReadLine is proc.read-line: strict LF framing (never U+2028/U+2029),
// lossy UTF-8 per complete line (the shared UTF8DecodeLossy maximal-subpart
// rule — invalid bytes become U+FFFD, never an error), an idle timeout that
// preserves the partial line for retry, and a max-bytes cap with O(1)
// discard-mode resync. Option.None is the sticky EOF.
func ProcReadLine(pos Pos, p *Proc, timeoutMs Int, maxBytes Int, cancel *Cancel) Result[Option[string]] {
	limit, check := procInt64(pos, maxBytes, "proc.read-line", "max-bytes", true)
	if check.Err != nil {
		return Result[Option[string]]{Err: check.Err}
	}
	millis, check := procInt64(pos, timeoutMs, "proc.read-line", "timeout-ms", false)
	if check.Err != nil {
		return Result[Option[string]]{Err: check.Err}
	}
	timeout, check := procDurationMillis(pos, millis, "proc.read-line")
	if check.Err != nil {
		return Result[Option[string]]{Err: check.Err}
	}
	if p == nil {
		return Ok(None[string]())
	}
	if cancel.Pending() {
		cancel.Consume()
		return CancelledResult[Option[string]](pos, "proc.read-line")
	}
	if p.terminatedProc() {
		return Ok(None[string]())
	}
	p.ensureReader()
	p.readMu.Lock()
	defer p.readMu.Unlock()

	// The timer is an idle window: every arriving chunk restarts it.
	var timer *time.Timer
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
	}
	wait := cancel.Wait()
	for {
		// A completed line already buffered wins over a pending cancellation
		// or a firing timer: no completed result is lost.
		if res, done := p.takeLine(pos, limit); done {
			return res
		}
		if p.absorb() {
			continue
		}
		select {
		case <-p.arrived:
			if timer != nil {
				timer.Reset(timeout)
			}
		case <-p.done:
			return Ok(None[string]())
		case <-timerC(timer):
			select {
			case <-p.arrived:
				timer.Reset(timeout)
			default:
				return procIOResult[Option[string]](pos, "proc.read-line", "timeout", "proc.read-line received no line within %d ms; the stream stays open", millis)
			}
		case <-wait:
			if cancel.Consume() {
				return CancelledResult[Option[string]](pos, "proc.read-line")
			}
			wait = cancel.Wait()
		}
	}
}

// timerC is a nil-safe channel read for the optional timer.
func timerC(timer *time.Timer) <-chan time.Time {
	if timer == nil {
		return nil
	}
	return timer.C
}

// ProcWait is proc.wait: the recorded exit code (0..255, or -1 when the
// child ended by signal), sticky across repeated waits, with an optional
// bounded wait that kills the whole process group on timeout. A zero
// timeout waits forever.
func ProcWait(pos Pos, p *Proc, timeoutMs Int, cancel *Cancel) Result[Int] {
	millis, check := procInt64(pos, timeoutMs, "proc.wait", "timeout-ms", false)
	if check.Err != nil {
		return Result[Int]{Err: check.Err}
	}
	timeout, check := procDurationMillis(pos, millis, "proc.wait")
	if check.Err != nil {
		return Result[Int]{Err: check.Err}
	}
	if p == nil {
		return Ok(I64(-1))
	}
	if cancel.Pending() {
		cancel.Consume()
		return CancelledResult[Int](pos, "proc.wait")
	}
	// A child that already exited wins over every timeout and cancellation.
	select {
	case <-p.exitDone:
		return p.reapExitCode(pos)
	default:
	}
	var timer *time.Timer
	var deadline time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		deadline = time.Now().Add(timeout)
	}
	wait := cancel.Wait()
	for {
		select {
		case <-p.exitDone:
			return p.reapExitCode(pos)
		default:
		}
		if timeout > 0 {
			if remaining := time.Until(deadline); remaining > 0 {
				timer.Reset(remaining)
			}
		}
		select {
		case <-p.exitDone:
			return p.reapExitCode(pos)
		case <-timerC(timer):
			// Re-check completion before killing: a concurrent exit wins,
			// and a stale fire only times out once the deadline passed.
			select {
			case <-p.exitDone:
				return p.reapExitCode(pos)
			default:
			}
			if time.Now().Before(deadline) {
				continue
			}
			p.terminate()
			return procIOResult[Int](pos, "proc.wait", "timeout", "proc.wait did not return within %d ms; the process group was killed", millis)
		case <-wait:
			if cancel.Consume() {
				select {
				case <-p.exitDone:
					return p.reapExitCode(pos)
				default:
				}
				p.terminate()
				return CancelledResult[Int](pos, "proc.wait")
			}
			wait = cancel.Wait()
		}
	}
}

// ProcEnded is proc.ended: the recorded exit status as Option.Some once the
// child has ended, or Option.None while it runs. It never waits and never
// stops the child; after Some, ProcWait gives the same status at once.
func ProcEnded(p *Proc) Option[Int] {
	if p == nil {
		return Some(I64(-1))
	}
	select {
	case <-p.exitDone:
		p.mu.Lock()
		code := p.exitCode
		p.mu.Unlock()
		return Some(I64(code))
	default:
		return None[Int]()
	}
}

// ProcKill kills the child's whole process group and releases the pipes.
// Idempotent; the recorded exit code (or -1 for a signal kill) stays
// readable through proc.wait.
func ProcKill(p *Proc) Unit {
	if p == nil {
		return Unit{}
	}
	p.terminate()
	return Unit{}
}

// ProcWaitDone reports whether the child has already been reaped; the
// session uses it to render a released handle.
func ProcWaitDone(p *Proc) bool {
	if p == nil {
		return true
	}
	select {
	case <-p.exitDone:
		return true
	default:
		return false
	}
}

// ProcSpawnActive is ProcSpawn against the cancellation installed by Run for
// compiled native programs; with none installed it spawns plainly.
func ProcSpawnActive(pos Pos, argv *List[string], workdir string, inheritEnv bool, env *Map[string, string], stderrMode string) Result[*Proc] {
	return ProcSpawn(pos, argv, workdir, inheritEnv, env, stderrMode, activeCancel)
}

// ProcWriteLineActive is ProcWriteLine against the active cancellation.
func ProcWriteLineActive(pos Pos, p *Proc, line string) Result[Unit] {
	return ProcWriteLine(pos, p, line, activeCancel)
}

// ProcWriteBytesActive is ProcWriteBytes against the active cancellation.
func ProcWriteBytesActive(pos Pos, p *Proc, data Bytes) Result[Unit] {
	return ProcWriteBytes(pos, p, data, activeCancel)
}

// ProcReadLineActive is ProcReadLine against the active cancellation.
func ProcReadLineActive(pos Pos, p *Proc, timeoutMS, maxBytes Int) Result[Option[string]] {
	return ProcReadLine(pos, p, timeoutMS, maxBytes, activeCancel)
}

// ProcWaitActive is ProcWait against the active cancellation.
func ProcWaitActive(pos Pos, p *Proc, timeoutMS Int) Result[Int] {
	return ProcWait(pos, p, timeoutMS, activeCancel)
}
