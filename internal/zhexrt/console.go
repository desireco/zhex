package zhexrt

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"
)

// stdin is the shared buffered reader, like the interpreter runtime's
// single input: read-line and file reads never interleave mid-line.
var stdin = bufio.NewReader(os.Stdin)

// processStdin identifies the package's reader over the process's standard
// input; tests swap stdin for synthetic readers, which keep the pump's
// blocking path because no descriptor backs them.
var processStdin = stdin

// stdinPump is the lazy single-reader pump used only when cancellation is
// installed; the nil-cancel path reads stdin directly as before.
var stdinPump *LinePump

// chomp strips one trailing newline pair, the interpreter's read-line.
// Chomp drops the newline and a trailing carriage return.
func Chomp(line string) string {
	if n := len(line); n > 0 && line[n-1] == '\n' {
		line = line[:n-1]
		if n = len(line); n > 0 && line[n-1] == '\r' {
			line = line[:n-1]
		}
	}
	return line
}

func write(pos Pos, text string) { writeOp(pos, "print", text) }

// writeOp writes raw text to stdout under the operation's name; a write or
// short-write failure is the hard console-output diagnostic.
func writeOp(pos Pos, operation, text string) {
	n, err := io.WriteString(os.Stdout, text)
	if err == nil && n != len(text) {
		err = io.ErrShortWrite
	}
	if err != nil {
		FailOp(pos, "console-output", operation, "console output failed: %v", err)
	}
}

// ConsoleWrite is console.write: raw stdout text with no newline.
func ConsoleWrite(pos Pos, text string) Unit {
	writeOp(pos, "console.write", text)
	return Unit{}
}

// ConsoleErrWrite is console.err-write: raw stderr text with no newline,
// errors ignored like ConsoleErr.
func ConsoleErrWrite(text string) Unit {
	_, _ = io.WriteString(os.Stderr, text)
	return Unit{}
}

const maxConsoleScratch = 64 * 1024

var (
	consoleOutMu  sync.Mutex
	consoleOutBuf []byte
	consoleErrMu  sync.Mutex
	consoleErrBuf []byte
)

// Print writes one line of text; PrintInt renders an Int the way
// int.to-string does; PrintBool renders true/false. All three return
// Unit so generated call sites can use the call's value.
func Print(pos Pos, text string) Unit {
	consoleOutMu.Lock()
	buf := append(consoleOutBuf[:0], text...)
	buf = append(buf, '\n')
	want := len(buf)
	n, err := os.Stdout.Write(buf)
	if cap(buf) <= maxConsoleScratch {
		consoleOutBuf = buf[:0]
	} else {
		consoleOutBuf = nil
	}
	consoleOutMu.Unlock()
	if err == nil && n != want {
		err = io.ErrShortWrite
	}
	if err != nil {
		FailOp(pos, "console-output", "print", "console output failed: %v", err)
	}
	return Unit{}
}

func PrintInt(pos Pos, n Int) Unit {
	consoleOutMu.Lock()
	buf := consoleOutBuf[:0]
	if n.Fits64() {
		buf = strconv.AppendInt(buf, n.AsInt64(), 10)
	} else {
		buf = append(buf, Str(n)...)
	}
	buf = append(buf, '\n')
	want := len(buf)
	written, err := os.Stdout.Write(buf)
	if cap(buf) <= maxConsoleScratch {
		consoleOutBuf = buf[:0]
	} else {
		consoleOutBuf = nil
	}
	consoleOutMu.Unlock()
	if err == nil && written != want {
		err = io.ErrShortWrite
	}
	if err != nil {
		FailOp(pos, "console-output", "print", "console output failed: %v", err)
	}
	return Unit{}
}

// ConsoleErr writes one line of text to stderr without exiting.
func ConsoleErr(text string) Unit {
	consoleErrMu.Lock()
	buf := append(consoleErrBuf[:0], text...)
	buf = append(buf, '\n')
	_, _ = os.Stderr.Write(buf)
	if cap(buf) <= maxConsoleScratch {
		consoleErrBuf = buf[:0]
	} else {
		consoleErrBuf = nil
	}
	consoleErrMu.Unlock()
	return Unit{}
}

func PrintBool(pos Pos, value bool) Unit {
	if value {
		write(pos, "true\n")
	} else {
		write(pos, "false\n")
	}
	return Unit{}
}

// ReadLine writes the prompt (if any) and reads one chomped line. End of
// input fails with reason end-of-file, a genuine read failure with
// read-failed (read with Error.Detail). When the active runtime installed a
// cancellation, a pending signal consumes before the prompt or read and a
// signal while blocked returns the cataloged cancelled error for read-line.
func ReadLine(pos Pos, prompt string) Result[string] {
	if activeCancel != nil || stdinPump != nil {
		return readLineCancel(pos, prompt, activeCancel)
	}
	if prompt != "" {
		writeOp(pos, "read-line", prompt)
	}
	line, err := stdin.ReadString('\n')
	return finishReadLine(pos, line, err)
}

func readLineCancel(pos Pos, prompt string, cancel *Cancel) Result[string] {
	if cancel != nil && cancel.Pending() {
		cancel.Consume()
		return CancelledResult[string](pos, "read-line")
	}
	if prompt != "" {
		writeOp(pos, "read-line", prompt)
	}
	line, err, cancelled := inputPump().ReadLine(cancel)
	if cancelled {
		if cancel != nil {
			cancel.Consume()
		}
		return CancelledResult[string](pos, "read-line")
	}
	return finishReadLine(pos, line, err)
}

func finishReadLine(pos Pos, line string, err error) Result[string] {
	if err == io.EOF && len(line) == 0 {
		return ErrAt[string](pos, "console-input", "end of input", map[string]string{"reason": "end-of-file"})
	}
	if err != nil && err != io.EOF {
		return ErrAt[string](pos, "console-input", fmt.Sprintf("console input failed: %v", err), map[string]string{"reason": "read-failed"})
	}
	line = Chomp(line)
	if !utf8.ValidString(line) {
		return ErrAt[string](pos, "console-utf8", "console input is not valid UTF-8", nil)
	}
	return Ok(line)
}

// ConsoleReadAll is console.read-all: all remaining standard input as one
// text. Empty input is "". Invalid UTF-8 fails console-utf8 and a read failure
// fails console-input with reason read-failed. After it, ReadLine and
// ConsoleLine find the end. A pending cancellation consumes and fails with the
// cataloged cancelled error for console.read-all.
func ConsoleReadAll(pos Pos) Result[string] {
	if activeCancel != nil && activeCancel.Pending() {
		activeCancel.Consume()
		return CancelledResult[string](pos, "console.read-all")
	}
	if activeCancel != nil || stdinPump != nil {
		data, err, cancelled := inputPump().ReadAll(activeCancel)
		if cancelled {
			if activeCancel != nil {
				activeCancel.Consume()
			}
			return CancelledResult[string](pos, "console.read-all")
		}
		res := finishReadAll(pos, data, err)
		if res.Err == nil && InputCutOff(activeCancel) {
			return ConsumeCancelledResult[string](pos, "console.read-all")
		}
		return res
	}
	data, err := io.ReadAll(stdin)
	return finishReadAll(pos, data, err)
}

func finishReadAll(pos Pos, data []byte, err error) Result[string] {
	if err != nil {
		return ErrAt[string](pos, "console-input", fmt.Sprintf("console input failed: %v", err), map[string]string{"reason": "read-failed"})
	}
	if !utf8.Valid(data) {
		return ErrAt[string](pos, "console-utf8", "console input is not valid UTF-8", nil)
	}
	return Ok(string(data))
}

// InputLine turns one raw read into a console.lines pass: the chomped line, or
// ok false at end of input. A failed read and text that is not UTF-8 give the
// diagnostics read-line gives, which the loop cannot catch.
func InputLine(pos Pos, raw string, err error) (line string, ok bool, failed *Error) {
	result := finishReadLine(pos, raw, err)
	if result.Err == nil {
		return result.Value, true, nil
	}
	if result.Err.Details["reason"] == "end-of-file" {
		return "", false, nil
	}
	result.Err.Operation = "console.lines"
	return "", false, result.Err
}

// inputEndGrace is how long the end of a pipe waits for a signal that ended it.
const inputEndGrace = 5 * time.Millisecond

// InputCutOff reports that a cancellation came with the end of input. Ctrl-C on
// a pipeline stops the producer too, so its pipe can close just before this
// program sees the signal; such input is cut off, not complete.
func InputCutOff(cancel *Cancel) bool {
	if cancel == nil {
		return false
	}
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeNamedPipe != 0 {
		select {
		case <-cancel.Wait():
		case <-time.After(inputEndGrace):
		}
	}
	return cancel.Pending()
}

// ConsoleLine is one pass of a console.lines loop. It reads from the input
// ReadLine reads from, and a failure or a cancellation is a hard diagnostic.
func ConsoleLine(pos Pos) (string, bool) {
	var raw string
	var err error
	if activeCancel != nil || stdinPump != nil {
		var cancelled bool
		if activeCancel != nil && activeCancel.Pending() {
			cancelled = true
		} else {
			raw, err, cancelled = inputPump().ReadLine(activeCancel)
		}
		if cancelled {
			failed := ConsumeCancelledError(pos, "console.lines")
			panic(failed)
		}
	} else {
		raw, err = stdin.ReadString('\n')
	}
	line, ok, failed := InputLine(pos, raw, err)
	if failed != nil {
		panic(failed)
	}
	if !ok && InputCutOff(activeCancel) {
		panic(ConsumeCancelledError(pos, "console.lines"))
	}
	return line, ok
}

// inputPump returns the shared standard input's line pump, creating it on the
// first interruptible read.
func inputPump() *LinePump {
	if stdinPump == nil {
		// The process's own stdin gets the poll-driven pump so an abandoned
		// cancelled read returns to idle beside raw key reads; a synthetic
		// stdin (tests, embedders) keeps blocking reads.
		if stdin == processStdin {
			stdinPump = NewStdinLinePump(stdin)
		} else {
			stdinPump = NewLinePump(stdin)
		}
	}
	return stdinPump
}

// ToInt is text.to-int.
func ToInt(pos Pos, text string) Result[Int] {
	number, ok := Parse(text)
	if !ok {
		return ErrAt[Int](pos, "text-to-int", fmt.Sprintf("%q is not a signed 128-bit decimal integer", text), nil)
	}
	return Ok(number)
}
