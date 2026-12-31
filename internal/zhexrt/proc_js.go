//go:build js

package zhexrt

// Zero-dependency stubs for js/wasm builds (browser engine), where proc.*
// is fenced out at check/run time. Keeping the exported signatures without
// importing os/exec or net/url keeps them out of zhex-engine.wasm.

const (
	CodeProcessSpawn = "process-spawn"
	CodeProcessIO    = "process-io"
)

type Proc struct{}

func procUnavailable[T any](pos Pos, operation string) Result[T] {
	return Result[T]{Err: &Error{
		Pos:       pos,
		Code:      "not-available-in-build",
		Operation: operation,
		Message:   operation + " is not available in this build",
	}}
}

func ProcSummary(*Proc) string { return "proc(exited)" }
func ProcPid(*Proc) int64      { return 0 }

func ProcSpawn(pos Pos, argv *List[string], workdir string, inheritEnv bool, env *Map[string, string], stderrMode string, cancel *Cancel) Result[*Proc] {
	return procUnavailable[*Proc](pos, "proc.spawn")
}

func ProcWriteLine(pos Pos, p *Proc, line string, cancel *Cancel) Result[Unit] {
	return procUnavailable[Unit](pos, "proc.write-line")
}

func ProcWriteBytes(pos Pos, p *Proc, data Bytes, cancel *Cancel) Result[Unit] {
	return procUnavailable[Unit](pos, "proc.write-bytes")
}

func ProcCloseStdin(*Proc) Unit { return Unit{} }

func ProcReadLine(pos Pos, p *Proc, timeoutMs Int, maxBytes Int, cancel *Cancel) Result[Option[string]] {
	return procUnavailable[Option[string]](pos, "proc.read-line")
}

func ProcWait(pos Pos, p *Proc, timeoutMs Int, cancel *Cancel) Result[Int] {
	return procUnavailable[Int](pos, "proc.wait")
}

func ProcEnded(*Proc) Option[Int] { return None[Int]() }
func ProcKill(*Proc) Unit         { return Unit{} }
func ProcWaitDone(*Proc) bool     { return true }

func ProcSpawnActive(pos Pos, argv *List[string], workdir string, inheritEnv bool, env *Map[string, string], stderrMode string) Result[*Proc] {
	return procUnavailable[*Proc](pos, "proc.spawn")
}

func ProcWriteLineActive(pos Pos, p *Proc, line string) Result[Unit] {
	return procUnavailable[Unit](pos, "proc.write-line")
}

func ProcWriteBytesActive(pos Pos, p *Proc, data Bytes) Result[Unit] {
	return procUnavailable[Unit](pos, "proc.write-bytes")
}

func ProcReadLineActive(pos Pos, p *Proc, timeoutMS, maxBytes Int) Result[Option[string]] {
	return procUnavailable[Option[string]](pos, "proc.read-line")
}

func ProcWaitActive(pos Pos, p *Proc, timeoutMS Int) Result[Int] {
	return procUnavailable[Int](pos, "proc.wait")
}

func ProcRun(pos Pos, argv *List[string], workdir string, timeoutMS Int, stdin string, maxBytes Int, mergeStderr, inheritEnv bool, env *Map[string, string], cancel *Cancel) Result[*Json] {
	return procUnavailable[*Json](pos, "proc.run")
}

func ProcRunActive(pos Pos, argv *List[string], workdir string, timeoutMS Int, stdin string, maxBytes Int, mergeStderr, inheritEnv bool, env *Map[string, string]) Result[*Json] {
	return procUnavailable[*Json](pos, "proc.run")
}

func ProcOpenURL(pos Pos, raw string) Result[Unit] {
	return procUnavailable[Unit](pos, "proc.open-url")
}
