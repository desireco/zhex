//go:build js

package zhexrt

// Zero-dependency stubs for js/wasm builds (browser engine), where net.*
// is fenced out at check/run time. Keeping the exported signatures without
// importing net/http, crypto/tls, or crypto/x509 drops several megabytes
// from zhex-engine.wasm.

type NetResponse struct{}
type NetStream struct{}
type NetListener struct{}
type NetRequest struct{}
type NetResponseWriter struct{}

func netUnavailable[T any](pos Pos, operation string) Result[T] {
	return Result[T]{Err: &Error{
		Pos:       pos,
		Code:      "not-available-in-build",
		Operation: operation,
		Message:   operation + " is not available in this build",
	}}
}

func NetStreamClosed(*NetStream) bool { return true }
func (*NetStream) Close()             {}

func NetFetch(pos Pos, method, rawURL string, headers *Map[string, *List[string]], body Bytes, timeoutMS Int, cancel *Cancel) Result[*NetResponse] {
	return netUnavailable[*NetResponse](pos, "net.fetch")
}

func NetFetchActive(pos Pos, method, rawURL string, headers *Map[string, *List[string]], body Bytes, timeoutMS Int) Result[*NetResponse] {
	return netUnavailable[*NetResponse](pos, "net.fetch")
}

func NetStatus(*NetResponse) Int                          { return Int{} }
func NetStatusText(*NetResponse) string                   { return "" }
func NetURL(*NetResponse) string                          { return "" }
func NetHeaders(*NetResponse) *Map[string, *List[string]] { return NewMap[string, *List[string]]() }
func NetResponseStream(*NetResponse) *NetStream           { return nil }
func NetCloseResponse(*NetResponse) Unit                  { return Unit{} }
func NetResponseSummary(*NetResponse) string              { return "net-response(0)" }
func NetStreamSummary(*NetStream) string                  { return "net-stream(closed)" }
func NetUsed(*NetStream) bool                             { return false }
func NetClose(*NetStream) Unit                            { return Unit{} }

func NetReadLine(pos Pos, s *NetStream, timeoutMS, maxBytes Int, cancel *Cancel) Result[Option[string]] {
	return netUnavailable[Option[string]](pos, "net.read-line")
}

func NetReadChunk(pos Pos, s *NetStream, timeoutMS, maxBytes Int, cancel *Cancel) Result[Option[Bytes]] {
	return netUnavailable[Option[Bytes]](pos, "net.read-chunk")
}

func NetReadLineActive(pos Pos, s *NetStream, timeoutMS, maxBytes Int) Result[Option[string]] {
	return netUnavailable[Option[string]](pos, "net.read-line")
}

func NetReadChunkActive(pos Pos, s *NetStream, timeoutMS, maxBytes Int) Result[Option[Bytes]] {
	return netUnavailable[Option[Bytes]](pos, "net.read-chunk")
}

func NetListen(pos Pos, host string, port Int) Result[*NetListener] {
	return netUnavailable[*NetListener](pos, "net.listen")
}

func NetPort(*NetListener) Int           { return Int{} }
func NetCloseListener(*NetListener) Unit { return Unit{} }

func NetAccept(pos Pos, l *NetListener, timeoutMS Int, cancel *Cancel) Result[*NetRequest] {
	return netUnavailable[*NetRequest](pos, "net.accept")
}

func NetAcceptActive(pos Pos, l *NetListener, timeoutMS Int) Result[*NetRequest] {
	return netUnavailable[*NetRequest](pos, "net.accept")
}

func NetAcceptActiveOption(pos Pos, l *NetListener, timeoutMS Int) Result[Option[*NetRequest]] {
	return netUnavailable[Option[*NetRequest]](pos, "net.accept")
}

func NetMethod(*NetRequest) string     { return "" }
func NetRequestURL(*NetRequest) string { return "" }
func NetRequestHeaders(*NetRequest) *Map[string, *List[string]] {
	return NewMap[string, *List[string]]()
}
func NetRequestStream(*NetRequest) *NetStream  { return nil }
func NetWriterState(*NetResponseWriter) string { return "closed" }
func NetCloseRequest(*NetRequest) Unit         { return Unit{} }

func NetRespond(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]], body Bytes, cancel *Cancel) Result[Unit] {
	return netUnavailable[Unit](pos, "net.respond")
}

func NetRespondActive(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]], body Bytes) Result[Unit] {
	return netUnavailable[Unit](pos, "net.respond")
}

func NetRespondStream(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]], cancel *Cancel) Result[*NetResponseWriter] {
	return netUnavailable[*NetResponseWriter](pos, "net.respond-stream")
}

func NetRespondStreamActive(pos Pos, r *NetRequest, status Int, statusText string, headers *Map[string, *List[string]]) Result[*NetResponseWriter] {
	return netUnavailable[*NetResponseWriter](pos, "net.respond-stream")
}

func NetWriteChunk(pos Pos, w *NetResponseWriter, data Bytes, cancel *Cancel) Result[Unit] {
	return netUnavailable[Unit](pos, "net.write-chunk")
}

func NetWriteChunkActive(pos Pos, w *NetResponseWriter, data Bytes) Result[Unit] {
	return netUnavailable[Unit](pos, "net.write-chunk")
}

func NetFinishResponse(pos Pos, w *NetResponseWriter) Result[Unit] {
	return netUnavailable[Unit](pos, "net.finish-response")
}
