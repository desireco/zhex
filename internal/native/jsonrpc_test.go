package native

import (
	"fmt"
	"strings"
	"testing"
)

// The std/jsonrpc differential gate (#353): the embedded pure-Zhex JSON-RPC
// 2.0 codec runs byte-for-byte identically compiled to Go native and
// interpreted. Ids and codes stay inside signed 64-bit for cross-target
// parity; the interpreter-only 128-bit boundaries are pinned in
// internal/lang/std_jsonrpc_test.go.

func TestNativeJSONRPCEncodeVectors(t *testing.T) {
	t.Parallel()
	source := `use std/jsonrpc
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(1), "ping")) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(7), "add", Option.Some(json.parse("{\"a\":1,\"b\":2}") try))) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Text("abc"), "note", Option.Some(json.parse("[1,\"x\",null]") try))) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(-2), "neg")) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(0), "zero")) try)
print(jsonrpc.encode-notification(jsonrpc.Notification("notifications/initialized")) try)
print(jsonrpc.encode-notification(jsonrpc.Notification("session/update", Option.Some(json.parse("{\"k\":\"v\"}") try))) try)
print(jsonrpc.encode-result(jsonrpc.Id.Int(1), json.parse("{\"a\":true}") try) try)
print(jsonrpc.encode-result(jsonrpc.Id.Int(4), Json.Null) try)
print(jsonrpc.encode-error(Option.Some(jsonrpc.Id.Int(1)), jsonrpc.RpcError(jsonrpc.method-not-found, "Method not found")) try)
print(jsonrpc.encode-error(Option.None, jsonrpc.RpcError(jsonrpc.parse-error, "Parse error")) try)
print(jsonrpc.encode-error(Option.None, jsonrpc.RpcError(jsonrpc.invalid-request, "Invalid", Option.Some(Json.Null))) try)
`
	diffCase(t, "jsonrpc-encode", source, "")
}

func TestNativeJSONRPCParseVectors(t *testing.T) {
	t.Parallel()
	source := `use std/jsonrpc
word show(raw: String) -> String
    let m = jsonrpc.parse(raw) catch problem
        print(error.code(problem))
        print(error.message(problem))
        jsonrpc.Message.Notification(jsonrpc.Notification("#err"))
    match m
        case jsonrpc.Message.Request(request)
            let idPart = match request.id
                case jsonrpc.Id.Int(value)
                    "int " + int.to-string(value)
                case jsonrpc.Id.Text(value)
                    "text " + value
            "R " + request.method + " " + idPart
        case jsonrpc.Message.Notification(note)
            "N " + note.method
        case jsonrpc.Message.Response(response)
            let idPart = match response.id
                case Option.None
                    "null"
                case Option.Some(value)
                    match value
                        case jsonrpc.Id.Int(n)
                            "int " + int.to-string(n)
                        case jsonrpc.Id.Text(s)
                            "text " + s
            let bodyPart = match response.result
                case Option.Some(_)
                    "result"
                case Option.None
                    match response.error
                        case Option.Some(problem)
                            let dataPart = match problem.data
                                case Option.None
                                    "no-data"
                                case Option.Some(_)
                                    "data"
                            "error " + int.to-string(problem.code) + " " + dataPart
                        case Option.None
                            "neither"
            "S " + idPart + " " + bodyPart
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"ping\",\"id\":1}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"m\",\"id\":-0}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":\"r1\",\"result\":null}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":-32602,\"message\":\"Bad\",\"data\":{\"need\":\"x\"}}}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":null,\"error\":{\"code\":-32700,\"message\":\"Parse error\"}}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"initialized\"}"))
# re-encode of a parsed message normalizes to canonical field order
let enc = jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(9), "m", Option.Some(json.parse("{\"b\":1,\"a\":2}") try))) try
print(enc)
match jsonrpc.parse(enc) try
    case jsonrpc.Message.Request(round)
        print(jsonrpc.encode-request(round) try == enc)
    case _
        print("wrong")
print(jsonrpc.id-equal(jsonrpc.Id.Int(1), jsonrpc.Id.Int(1)))
print(jsonrpc.id-equal(jsonrpc.Id.Int(1), jsonrpc.Id.Text("1")))
`
	diffCase(t, "jsonrpc-parse", source, "")
}

func TestNativeJSONRPCRejections(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw, message string
	}{
		{"batch-empty", "[]", "JSON-RPC batch arrays are not supported; send one message per line"},
		{"batch-populated", `[{\"jsonrpc\":\"2.0\",\"method\":\"ping\",\"id\":1}]`, "JSON-RPC batch arrays are not supported; send one message per line"},
		{"missing-jsonrpc", `{\"method\":\"a\",\"id\":1}`, "missing \"jsonrpc\" member"},
		{"wrong-version", `{\"jsonrpc\":\"1.0\",\"method\":\"a\",\"id\":1}`, "\"jsonrpc\" must be \"2.0\""},
		{"request-id-null", `{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":null}`, "request id must be a string or integer, not null"},
		{"request-id-fraction", `{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1.5}`, "request id must be a string or integer"},
		{"params-null", `{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"params\":null}`, "\"params\" must be a JSON object or array"},
		{"both-members", `{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":1,\"error\":{\"code\":1,\"message\":\"x\"}}`, "response must contain exactly one of \"result\" or \"error\""},
		{"neither-member", `{\"jsonrpc\":\"2.0\",\"id\":1}`, "response must contain exactly one of \"result\" or \"error\""},
		{"success-null-id", `{\"jsonrpc\":\"2.0\",\"id\":null,\"result\":1}`, "successful response id must not be null"},
		{"unknown-member", `{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1,\"extra\":2}`, "unknown member \"extra\""},
		{"error-unknown-member", `{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":1,\"message\":\"x\",\"nope\":2}}`, "error has unknown member \"nope\""},
		{"no-method-no-id", `{\"jsonrpc\":\"2.0\"}`, "JSON-RPC message must be a request, notification, or response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := fmt.Sprintf(`use std/jsonrpc
let m = jsonrpc.parse("%s") catch problem
    print(error.code(problem))
    print(error.message(problem))
    jsonrpc.Message.Notification(jsonrpc.Notification("#err"))
print("reached-fallback")
`, tc.raw)
			diffCase(t, "jsonrpc-reject-"+tc.name, source, "")
			wantOut, _, _ := interpret(t, "jsonrpc-reject-"+tc.name, source, "")
			want := "jsonrpc-invalid-request\n" + tc.message + "\nreached-fallback\n"
			if wantOut != want {
				t.Fatalf("interpreted:\n%s\nwant:\n%s", wantOut, want)
			}
		})
	}
}

func TestNativeJSONRPCPassesThroughJSONErrors(t *testing.T) {
	t.Parallel()
	source := `use std/jsonrpc
let a = jsonrpc.parse("{") catch problem
    print(error.code(problem))
    jsonrpc.Message.Notification(jsonrpc.Notification("#err"))
print("first done")
let b = jsonrpc.parse("{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"method\":\"b\"}") catch problem
    print(error.code(problem))
    jsonrpc.Message.Notification(jsonrpc.Notification("#err"))
print("second done")
`
	diffCase(t, "jsonrpc-json-errors", source, "")
}

func TestNativeJSONRPCInvalidNumberPropagates(t *testing.T) {
	t.Parallel()
	source := `use std/jsonrpc
let bad = jsonrpc.Request(jsonrpc.Id.Int(1), "m", Option.Some(Json.Number("1.2.3")))
let enc = jsonrpc.encode-request(bad) catch problem
    print(error.code(problem))
    print(error.message(problem))
    "failed"
print(enc == "failed")
`
	diffCase(t, "jsonrpc-invalid-number", source, "")
}

func TestNativeJSONRPCSingleLine(t *testing.T) {
	t.Parallel()
	source := `use std/jsonrpc
let params = json.parse("{\"text\":\"a\\nb\"}") try
let enc = jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(1), "m", Option.Some(params))) try
print(enc)
let err = jsonrpc.RpcError(-1, "multi\nline", Option.Some(params))
print(jsonrpc.encode-error(Option.None, err) try)
`
	out, _, _ := interpret(t, "jsonrpc-single-line", source, "")
	if strings.Contains(out, "\r") {
		t.Fatalf("output contains a raw carriage return")
	}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if strings.HasPrefix(line, "{") && !strings.HasSuffix(line, "}") {
			t.Fatalf("encoded message split across lines: %q", line)
		}
	}
	if !strings.Contains(out, "\"text\":\"a\\nb\"") || !strings.Contains(out, "\"message\":\"multi\\nline\"") {
		t.Fatalf("escapes missing: %q", out)
	}
	diffCase(t, "jsonrpc-single-line", source, "")
}
