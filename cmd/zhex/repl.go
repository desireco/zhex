package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"zhex/internal/lang"
	"zhex/internal/zhexrt"
)

// repl reads entries from input until EOF. A first line whose compile is
// incomplete (a block header without its indented body) collects lines until
// a blank one; the whole buffer is then one entry.
func repl(args []string, input io.Reader, output, diagnostics io.Writer) int {
	return replWithSignals(args, input, output, diagnostics, false)
}

func replWithSignals(args []string, input io.Reader, output, diagnostics io.Writer, signals bool) int {
	var trace io.Writer
	for _, arg := range args {
		if arg != "--trace" {
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
		trace = diagnostics
	}
	reader, ok := input.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(input)
	}
	editor := newReplEditor(input, reader, output)
	var programInput io.Reader = reader
	if editor != nil {
		programInput = &replProgramInput{editor: editor}
	}
	session := lang.NewSession(programInput, output, trace, newModuleResolver("."))
	session.SetRawInput(reader, input == os.Stdin)
	session.SetDiagnostics(diagnostics)
	defer session.Close()
	var cancel *zhexrt.Cancel
	if signals {
		cancel = zhexrt.NewCancel()
		// The interactive editor owns the terminal reader synchronously: keep
		// program read-line off the line pump so an abandoned read cannot race
		// the editor for the terminal, while still honoring pending
		// cancellations, Ctrl-C at raw-mode prompts, and waits that never touch
		// the terminal (duration.sleep), which wake on a signal. Piped sessions
		// share one interruptible pump across prompts and programs.
		session.SetCancel(cancel)
		if editor != nil {
			session.SetSynchronousInput()
			programInput.(*replProgramInput).cancel = cancel
		}
	}
	enterEntry := func(source string) (string, error) {
		if cancel == nil {
			return session.Enter(source)
		}
		stop := zhexrt.InstallSignals(cancel)
		defer func() {
			stop()
			// A signal arriving just as an entry finishes must not leak a
			// pending cancellation into the next entry.
			cancel.Consume()
		}()
		return session.Enter(source)
	}
	if _, err := enterEntry("word bye() -> Unit\n    console.exit(0)\n"); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	fmt.Fprintln(output, "Zhex REPL — end multi-line entries with a blank line; bye() or Ctrl-D exits.")
	buffer, pending := "", false
	blockPending, openDelimiter := false, false
	listWords := func() {
		if words := session.Words(); len(words) == 0 {
			fmt.Fprintln(output, "no words defined")
		} else {
			for _, word := range words {
				fmt.Fprintln(output, word)
			}
		}
	}
	enter := func() (int, bool) {
		if buffer == "bye\n" {
			buffer = "bye()\n" // like words, bye alone is a command of the REPL
		}
		echo, err := enterEntry(buffer)
		if err != nil {
			var exit *lang.ExitError
			if errors.As(err, &exit) {
				return exit.Status, true
			}
			fmt.Fprintln(diagnostics, err)
			return 0, false
		}
		if echo != "" {
			fmt.Fprintln(output, echo)
		}
		return 0, false
	}
	for {
		prompt := map[bool]string{true: "....> ", false: "zhex> "}[pending]
		var line string
		var err error
		if editor != nil {
			indent := 0
			if pending {
				indent = continuationIndent(buffer)
			}
			var cancelled bool
			line, cancelled, err = editor.readLine(prompt, indent, false)
			if cancelled {
				fmt.Fprintln(output, "^C")
				buffer, pending, blockPending, openDelimiter = "", false, false, false
				continue
			}
		} else {
			fmt.Fprint(output, prompt)
			line, err = session.ReadLine()
		}
		if err != nil {
			// Preserve the existing block-EOF behavior. Piped unclosed
			// delimiters receive a diagnostic, including a final partial line.
			line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			candidate := line + "\n"
			if pending {
				candidate = buffer + candidate
			}
			_, cerr := lang.Compile("repl", candidate)
			if editor == nil {
				if _, open := lang.DelimiterIndent(candidate, cerr); open {
					fmt.Fprintln(diagnostics, cerr)
					return 0
				}
				if pending && openDelimiter && !blockPending && !lang.IsIncomplete(cerr) {
					buffer = candidate
					if status, exited := enter(); exited {
						return status
					}
					return 0
				}
			}
			switch {
			case pending || line == "":
			case line == "words":
				listWords()
			case lang.IsIncomplete(cerr):
			default:
				buffer = line + "\n"
				if status, exited := enter(); exited {
					return status
				}
			}
			return 0
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if pending {
			blank := line == "" || (editor != nil && strings.Trim(line, " ") == "")
			if !blank && line == "words" && commentOnly(buffer) {
				// A held comment line must not swallow the words command.
				buffer, pending, blockPending = "", false, false
				listWords()
				continue
			}
			if !blank || openDelimiter {
				buffer += line + "\n"
				if commentOnly(buffer) {
					continue
				}
				_, cerr := lang.Compile("repl", buffer)
				_, openDelimiter = lang.DelimiterIndent(buffer, cerr)
				if openDelimiter || blockPending {
					continue
				}
				if lang.IsIncomplete(cerr) {
					blockPending = true
					continue
				}
				pending = false
			} else {
				// A blank line submits the pending entry; the extra newline
				// lets an empty collect header compile as the empty block.
				buffer += "\n"
				pending, blockPending = false, false
			}
		} else {
			if line == "" {
				continue
			}
			if line == "words" {
				listWords()
				continue
			}
			buffer = line + "\n"
			if commentOnly(buffer) {
				// A comment line cannot complete an entry; hold it so a ##
				// doc block shares its entry with the word it documents.
				pending, openDelimiter = true, false
				continue
			}
			if _, cerr := lang.Compile("repl", buffer); lang.IsIncomplete(cerr) {
				_, openDelimiter = lang.DelimiterIndent(buffer, cerr)
				blockPending = !openDelimiter
				pending = true
				continue
			}
		}
		if status, exited := enter(); exited {
			return status
		}
	}
}

// commentOnly reports whether source holds only comment lines; such an entry
// cannot stand alone, so the loop holds it pending for the line that follows.
func commentOnly(source string) bool {
	comments := false
	for _, line := range strings.Split(source, "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(strings.TrimLeft(line, " "), "#") {
			return false
		}
		comments = true
	}
	return comments
}
