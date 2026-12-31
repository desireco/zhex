//go:build !js

package zhexrt

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// The process host seam (#333): proc.run spawns one explicit argv with
// separate or merged capture files, a timeout and cancellation that kill
// the whole process group, optional stdin, and a child environment built
// from the parent plus explicit entries. The interpreter and the native
// target share these bodies; compiled WebAssembly fences the words.

const maxTimeoutMillis = math.MaxInt64 / int64(time.Millisecond)

// procTempFile is the capture-file seam: tests replace it to inject
// creation failures and to observe cleanup. Process capture uses regular
// temp files, never pipes, so a detached grandchild holding the inherited
// descriptors cannot make Wait block.
var procTempFile = os.CreateTemp

// openURLRunner runs the resolved platform opener; tests replace it so no
// browser is ever launched. openURLCommand resolves the platform command
// and is replaceable for the unsupported-platform path.
var openURLRunner = runOpener
var openURLCommand = openerCommand

// openURLGrace is how long runOpener watches for an opener that fails.
const openURLGrace = 2 * time.Second

// runOpener starts the opener and reports a launch or early failure. Some
// openers run the browser in the foreground, so one still running after the
// grace period counts as opened and is reaped in the background.
func runOpener(name string, args []string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		return err
	case <-time.After(openURLGrace):
		return nil
	}
}

func processError(pos Pos, code, operation, reason, format string, args ...any) *Error {
	return &Error{
		Pos:       pos,
		Code:      code,
		Operation: operation,
		Message:   fmt.Sprintf(format, args...),
		Details:   map[string]string{"reason": reason},
	}
}

func processResultError[T any](pos Pos, code, operation, reason, format string, args ...any) Result[T] {
	return Result[T]{Err: processError(pos, code, operation, reason, format, args...)}
}

type processCapture struct {
	file   *os.File
	path   string
	closed bool
}

func newProcessCapture() (*processCapture, error) {
	f, err := procTempFile("", "zhex-proc-*")
	if err != nil {
		return nil, err
	}
	return &processCapture{file: f, path: f.Name()}, nil
}

func (c *processCapture) close() {
	if c != nil && !c.closed && c.file != nil {
		_ = c.file.Close()
		c.closed = true
	}
}

// read closes the parent's write handle and reopens the path, so the read
// has its own offset and never disturbs a detached grandchild's shared
// offset. At most maxBytes+1 raw bytes are read: enough to tell whether the
// stream exceeded the limit without materializing an unbounded capture.
func (c *processCapture) read(maxBytes int64) (string, bool, error) {
	c.close()
	f, err := os.Open(c.path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	limit := maxBytes + 1
	if maxBytes == math.MaxInt64 {
		limit = maxBytes
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return "", false, err
	}
	truncated := int64(len(data)) > maxBytes
	if truncated {
		data = data[:maxBytes]
	}
	return UTF8DecodeLossy(data), truncated, nil
}

// buildProcessEnv merges the parent environment (when inherit is true)
// with explicit entries in map insertion order: existing keys keep their
// position with the new value, new keys append in order.
func buildProcessEnv(inherit bool, extra *Map[string, string]) []string {
	var order []string
	values := map[string]string{}
	add := func(key, value string) {
		if _, ok := values[key]; !ok {
			order = append(order, key)
		}
		values[key] = value
	}
	if inherits := inherit; inherits {
		for _, entry := range os.Environ() {
			if key, value, ok := strings.Cut(entry, "="); ok {
				add(key, value)
			}
		}
	}
	if extra != nil {
		for _, entry := range extra.Rows() {
			add(entry.Key, entry.Value)
		}
	}
	out := make([]string, 0, len(order))
	for _, key := range order {
		out = append(out, key+"="+values[key])
	}
	return out
}

// ProcRun is proc.run: one explicit argv, separate or merged capture files,
// timeout and cancellation killing the process group, optional stdin, and
// an inherited or explicit child environment. Launch failure is an error;
// any exit status is Ok data in the six-key Json object.
func ProcRun(pos Pos, argv *List[string], workdir string, timeoutMS Int, stdin string, maxBytes Int, mergeStderr, inheritEnv bool, env *Map[string, string], cancel *Cancel) Result[*Json] {
	if argv == nil || len(argv.Items) == 0 {
		return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run requires a non-empty argv")
	}
	if argv.Items[0] == "" {
		return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run argv[0] cannot be empty")
	}
	for _, arg := range argv.Items {
		if strings.ContainsRune(arg, '\x00') {
			return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run argv element %q contains a NUL byte", arg)
		}
	}
	if !timeoutMS.Fits64() || timeoutMS.AsInt64() <= 0 || timeoutMS.AsInt64() > maxTimeoutMillis {
		return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run timeout-ms must be a positive millisecond count, found %s", Str(timeoutMS))
	}
	if !maxBytes.Fits64() || maxBytes.AsInt64() < 0 {
		return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run max-bytes must be non-negative, found %s", Str(maxBytes))
	}
	maxBytesN := maxBytes.AsInt64()
	if env != nil {
		for _, entry := range env.Rows() {
			if entry.Key == "" {
				return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run env key cannot be empty")
			}
			if strings.ContainsAny(entry.Key, "=\x00") {
				return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run env key %q cannot contain '=' or NUL", entry.Key)
			}
			if strings.ContainsRune(entry.Value, '\x00') {
				return processResultError[*Json](pos, "process-run", "proc.run", "invalid-argument", "proc.run env value for %q cannot contain NUL", entry.Key)
			}
		}
	}
	info, err := os.Stat(workdir)
	if err != nil {
		return processResultError[*Json](pos, "process-run", "proc.run", "workdir", "proc.run workdir %q is not usable: %v", workdir, err)
	}
	if !info.IsDir() {
		return processResultError[*Json](pos, "process-run", "proc.run", "workdir", "proc.run workdir %q is not a directory", workdir)
	}
	if cancel != nil && cancel.Pending() {
		cancel.Consume()
		return CancelledResult[*Json](pos, "proc.run")
	}

	var captures []*processCapture
	defer func() {
		for _, capture := range captures {
			capture.close()
			if capture.path != "" {
				_ = os.Remove(capture.path)
			}
		}
	}()
	stdoutCapture, err := newProcessCapture()
	if err != nil {
		return processResultError[*Json](pos, "process-run", "proc.run", "capture", "proc.run cannot create a capture file: %v", err)
	}
	captures = append(captures, stdoutCapture)
	stderrCapture := stdoutCapture
	if !mergeStderr {
		stderrCapture, err = newProcessCapture()
		if err != nil {
			return processResultError[*Json](pos, "process-run", "proc.run", "capture", "proc.run cannot create a capture file: %v", err)
		}
		captures = append(captures, stderrCapture)
	}

	cmd := exec.Command(argv.Items[0], argv.Items[1:]...)
	cmd.Dir = workdir
	cmd.Env = buildProcessEnv(inheritEnv, env)
	cmd.Stdout = stdoutCapture.file
	if mergeStderr {
		cmd.Stderr = stdoutCapture.file
	} else {
		cmd.Stderr = stderrCapture.file
	}
	var stdinRead, stdinWrite *os.File
	if stdin == "" {
		devNull, err := os.Open(os.DevNull)
		if err != nil {
			return processResultError[*Json](pos, "process-run", "proc.run", "other", "proc.run cannot open %s: %v", os.DevNull, err)
		}
		defer devNull.Close()
		cmd.Stdin = devNull
	} else {
		stdinRead, stdinWrite, err = os.Pipe()
		if err != nil {
			return processResultError[*Json](pos, "process-run", "proc.run", "other", "proc.run cannot create a stdin pipe: %v", err)
		}
		cmd.Stdin = stdinRead
	}
	configureProcessGroup(cmd)
	start := time.Now()
	if err := cmd.Start(); err != nil {
		if stdinRead != nil {
			_ = stdinRead.Close()
		}
		if stdinWrite != nil {
			_ = stdinWrite.Close()
		}
		return processResultError[*Json](pos, "process-run", "proc.run", "launch", "proc.run cannot start %q: %v", argv.Items[0], err)
	}
	attachProcessGroup(cmd)
	defer releaseProcessGroup(cmd)
	if stdinRead != nil {
		_ = stdinRead.Close()
	}
	if stdinWrite != nil {
		stdinDone := make(chan struct{})
		go func() {
			defer close(stdinDone)
			defer stdinWrite.Close()
			_, _ = stdinWrite.Write([]byte(stdin))
		}()
		defer func() {
			// Closing unblocks a writer parked on a full pipe, but a
			// detached grandchild can hold the read end past the child's
			// exit, so the join is bounded: the writer goroutine is
			// abandoned rather than letting proc.run block on it.
			_ = stdinWrite.Close()
			select {
			case <-stdinDone:
			case <-time.After(time.Second):
			}
		}()
	}

	timer := time.NewTimer(time.Duration(timeoutMS.AsInt64()) * time.Millisecond)
	defer timer.Stop()
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	timedOut := false
	var waitErr error
	timeoutCase := func() {
		select {
		case waitErr = <-waitDone:
		default:
			timedOut = true
			killProcessGroup(cmd)
			waitErr = <-waitDone
		}
	}
	if cancel != nil {
		wait := cancel.Wait()
	waitLoop:
		for {
			select {
			case waitErr = <-waitDone:
				break waitLoop
			case <-wait:
				select {
				case waitErr = <-waitDone:
					break waitLoop
				default:
				}
				if cancel.Consume() {
					killProcessGroup(cmd)
					waitErr = <-waitDone
					return CancelledResult[*Json](pos, "proc.run")
				}
				wait = cancel.Wait()
			case <-timer.C:
				timeoutCase()
				break waitLoop
			}
		}
	} else {
		select {
		case waitErr = <-waitDone:
		case <-timer.C:
			timeoutCase()
		}
	}
	if !timedOut && waitErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) {
			return processResultError[*Json](pos, "process-run", "proc.run", "other", "proc.run wait failed: %v", waitErr)
		}
	}

	stdoutText, stdoutTruncated, err := stdoutCapture.read(maxBytesN)
	if err != nil {
		return processResultError[*Json](pos, "process-run", "proc.run", "capture", "proc.run cannot read its capture file: %v", err)
	}
	stderrText := ""
	truncated := stdoutTruncated
	if !mergeStderr {
		var stderrTruncated bool
		stderrText, stderrTruncated, err = stderrCapture.read(maxBytesN)
		if err != nil {
			return processResultError[*Json](pos, "process-run", "proc.run", "capture", "proc.run cannot read its capture file: %v", err)
		}
		truncated = truncated || stderrTruncated
	}
	exitCode := int64(-1)
	if !timedOut && cmd.ProcessState != nil {
		exitCode = int64(cmd.ProcessState.ExitCode())
	}
	elapsed := time.Since(start).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	result := &Json{Kind: 5, Object: NewMap[string, *Json]()}
	MapPut(result.Object, "exit-code", &Json{Kind: 3, Text: strconv.FormatInt(exitCode, 10)})
	MapPut(result.Object, "timed-out", &Json{Kind: 1, Bool: timedOut})
	MapPut(result.Object, "stdout", &Json{Kind: 2, Text: stdoutText})
	MapPut(result.Object, "stderr", &Json{Kind: 2, Text: stderrText})
	MapPut(result.Object, "truncated", &Json{Kind: 1, Bool: truncated})
	MapPut(result.Object, "duration-ms", &Json{Kind: 3, Text: strconv.FormatInt(elapsed, 10)})
	return Ok(result)
}

// ProcRunActive is ProcRun against the cancellation installed by Run for
// compiled native programs; with none installed it runs plainly.
func ProcRunActive(pos Pos, argv *List[string], workdir string, timeoutMS Int, stdin string, maxBytes Int, mergeStderr, inheritEnv bool, env *Map[string, string]) Result[*Json] {
	return ProcRun(pos, argv, workdir, timeoutMS, stdin, maxBytes, mergeStderr, inheritEnv, env, activeCancel)
}

func hasControlByte(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7F {
			return true
		}
	}
	return false
}

func validOpenURL(raw string) bool {
	if hasControlByte(raw) {
		return false
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	return u.Host != ""
}

// ProcOpenURL is proc.open-url: validate an http/https URL and launch the
// platform opener as a child process. Invalid URLs and opener failures are
// Result errors so callers can print the URL for manual opening.
func ProcOpenURL(pos Pos, raw string) Result[Unit] {
	if !validOpenURL(raw) {
		message := "proc.open-url requires an http:// or https:// URL"
		if hasControlByte(raw) {
			message = "proc.open-url URL contains a control character"
		}
		return processResultError[Unit](pos, "process-open-url", "proc.open-url", "invalid-argument", "%s", message)
	}
	name, args, ok := openURLCommand(raw)
	if !ok {
		return processResultError[Unit](pos, "process-open-url", "proc.open-url", "other", "proc.open-url has no platform opener on this system")
	}
	if err := openURLRunner(name, args); err != nil {
		return processResultError[Unit](pos, "process-open-url", "proc.open-url", "launch", "proc.open-url cannot launch %q: %v", name, err)
	}
	return Ok(Unit{})
}
