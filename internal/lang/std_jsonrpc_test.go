package lang

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// runJSONRPC runs a program that imports std/jsonrpc and returns its stdout.
func runJSONRPC(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", "use std/jsonrpc\n"+source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\noutput so far: %q", err, out.String())
	}
	return out.String()
}

// rejectProgram parses raw (a Zhex string literal) and prints the error code
// and message, or the parsed message kind when the parse unexpectedly
// succeeds.
func rejectProgram(raw string) string {
	return fmt.Sprintf(`let m = jsonrpc.parse(%[1]s) catch problem
    print(error.code(problem))
    print(error.message(problem))
    jsonrpc.Message.Notification(jsonrpc.Notification("#err"))
match m
    case jsonrpc.Message.Request(_)
        print("parsed-request")
    case jsonrpc.Message.Notification(note)
        if note.method != "#err"
            print("parsed-notification")
    case jsonrpc.Message.Response(_)
        print("parsed-response")
`, raw)
}

// rejectCheck runs rejectProgram(raw) and expects the invalid-request code
// with exactly the pinned message.
func rejectCheck(t *testing.T, raw, message string) {
	t.Helper()
	want := "jsonrpc-invalid-request\n" + message + "\n"
	if got := runJSONRPC(t, rejectProgram(raw)); got != want {
		t.Fatalf("parse(%s):\ngot:\n%s\nwant:\n%s", raw, got, want)
	}
}

func TestJSONRPCConstantsAndRecordDefaults(t *testing.T) {
	source := `print(int.to-string(jsonrpc.parse-error))
print(int.to-string(jsonrpc.invalid-request))
print(int.to-string(jsonrpc.method-not-found))
print(int.to-string(jsonrpc.invalid-params))
print(int.to-string(jsonrpc.internal-error))
match jsonrpc.Request(jsonrpc.Id.Int(1), "m").params
    case Option.None
        print("request params none")
    case Option.Some(_)
        print("request params some")
match jsonrpc.Notification("m").params
    case Option.None
        print("notification params none")
    case Option.Some(_)
        print("notification params some")
match jsonrpc.RpcError(-1, "boom").data
    case Option.None
        print("error data none")
    case Option.Some(_)
        print("error data some")
match jsonrpc.Response(Option.None).result
    case Option.None
        print("response result none")
    case Option.Some(_)
        print("response result some")
match jsonrpc.Response(Option.None).error
    case Option.None
        print("response error none")
    case Option.Some(_)
        print("response error some")
`
	want := "-32700\n-32600\n-32601\n-32602\n-32603\n" +
		"request params none\nnotification params none\nerror data none\n" +
		"response result none\nresponse error none\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCEncodeRequestVectors(t *testing.T) {
	source := `print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(1), "ping")) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(7), "add", Option.Some(json.parse("{\"a\":1,\"b\":2}") try))) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Text("abc"), "note", Option.Some(json.parse("[1,\"x\",null]") try))) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(-2), "neg")) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Int(0), "zero")) try)
print(jsonrpc.encode-request(jsonrpc.Request(jsonrpc.Id.Text(""), "empty")) try)
`
	want := "{\"jsonrpc\":\"2.0\",\"method\":\"ping\",\"id\":1}\n" +
		"{\"jsonrpc\":\"2.0\",\"method\":\"add\",\"params\":{\"a\":1,\"b\":2},\"id\":7}\n" +
		"{\"jsonrpc\":\"2.0\",\"method\":\"note\",\"params\":[1,\"x\",null],\"id\":\"abc\"}\n" +
		"{\"jsonrpc\":\"2.0\",\"method\":\"neg\",\"id\":-2}\n" +
		"{\"jsonrpc\":\"2.0\",\"method\":\"zero\",\"id\":0}\n" +
		"{\"jsonrpc\":\"2.0\",\"method\":\"empty\",\"id\":\"\"}\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCEncodeNotificationVectors(t *testing.T) {
	source := `print(jsonrpc.encode-notification(jsonrpc.Notification("notifications/initialized")) try)
print(jsonrpc.encode-notification(jsonrpc.Notification("session/update", Option.Some(json.parse("{\"k\":\"v\"}") try))) try)
`
	want := "{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\n" +
		"{\"jsonrpc\":\"2.0\",\"method\":\"session/update\",\"params\":{\"k\":\"v\"}}\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(want, "\"id\"") {
		t.Fatal("notifications must never emit an id member")
	}
}

func TestJSONRPCEncodeResultAndErrorVectors(t *testing.T) {
	source := `print(jsonrpc.encode-result(jsonrpc.Id.Int(1), json.parse("{\"a\":true}") try) try)
print(jsonrpc.encode-result(jsonrpc.Id.Int(2), Json.Number("42")) try)
print(jsonrpc.encode-result(jsonrpc.Id.Text("s"), Json.Text("ok")) try)
print(jsonrpc.encode-result(jsonrpc.Id.Int(3), Json.Bool(false)) try)
print(jsonrpc.encode-result(jsonrpc.Id.Int(4), Json.Null) try)
print(jsonrpc.encode-result(jsonrpc.Id.Int(5), json.parse("[1,2]") try) try)
print(jsonrpc.encode-error(Option.Some(jsonrpc.Id.Int(1)), jsonrpc.RpcError(jsonrpc.method-not-found, "Method not found")) try)
print(jsonrpc.encode-error(Option.Some(jsonrpc.Id.Int(1)), jsonrpc.RpcError(jsonrpc.invalid-params, "Bad", Option.Some(json.parse("{\"need\":\"x\"}") try))) try)
print(jsonrpc.encode-error(Option.Some(jsonrpc.Id.Text("req-1")), jsonrpc.RpcError(jsonrpc.internal-error, "Boom", Option.Some(Json.Text("d")))) try)
print(jsonrpc.encode-error(Option.None, jsonrpc.RpcError(jsonrpc.parse-error, "Parse error")) try)
print(jsonrpc.encode-error(Option.None, jsonrpc.RpcError(jsonrpc.invalid-request, "Invalid", Option.Some(Json.Null))) try)
`
	want := "{\"jsonrpc\":\"2.0\",\"result\":{\"a\":true},\"id\":1}\n" +
		"{\"jsonrpc\":\"2.0\",\"result\":42,\"id\":2}\n" +
		"{\"jsonrpc\":\"2.0\",\"result\":\"ok\",\"id\":\"s\"}\n" +
		"{\"jsonrpc\":\"2.0\",\"result\":false,\"id\":3}\n" +
		"{\"jsonrpc\":\"2.0\",\"result\":null,\"id\":4}\n" +
		"{\"jsonrpc\":\"2.0\",\"result\":[1,2],\"id\":5}\n" +
		"{\"jsonrpc\":\"2.0\",\"error\":{\"code\":-32601,\"message\":\"Method not found\"},\"id\":1}\n" +
		"{\"jsonrpc\":\"2.0\",\"error\":{\"code\":-32602,\"message\":\"Bad\",\"data\":{\"need\":\"x\"}},\"id\":1}\n" +
		"{\"jsonrpc\":\"2.0\",\"error\":{\"code\":-32603,\"message\":\"Boom\",\"data\":\"d\"},\"id\":\"req-1\"}\n" +
		"{\"jsonrpc\":\"2.0\",\"error\":{\"code\":-32700,\"message\":\"Parse error\"},\"id\":null}\n" +
		"{\"jsonrpc\":\"2.0\",\"error\":{\"code\":-32600,\"message\":\"Invalid\",\"data\":null},\"id\":null}\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCEncodeSingleLineAndRoundTrip(t *testing.T) {
	source := `let params = json.parse("{\"text\":\"a\\nb\",\"crlf\":\"x\\r\\ny\",\"q\":\"say \\\"hi\\\"\",\"back\":\"c:\\\\path\",\"tab\":\"a\\tb\",\"uni\":\"héllo→\"}") try
let req = jsonrpc.Request(jsonrpc.Id.Int(9), "multiline", Option.Some(params))
let enc = jsonrpc.encode-request(req) try
print(enc)
match jsonrpc.parse(enc) try
    case jsonrpc.Message.Request(round)
        print(jsonrpc.encode-request(round) try == enc)
        match round.params
            case Option.Some(value)
                match value
                    case Json.Object(fields)
                        match fields["text"]
                            case Option.Some(value)
                                match value
                                    case Json.Text(text)
                                        print(text == "a\nb")
                                    case _
                                        print("wrong")
                            case _
                                print("wrong")
                    case _
                        print("wrong")
            case Option.None
                print("missing")
    case _
        print("wrong kind")
let err = jsonrpc.RpcError(-1, "multi\nline\r\nmessage", Option.Some(params))
let errEnc = jsonrpc.encode-error(Option.None, err) try
print(errEnc)
`
	out := runJSONRPC(t, source)
	lines := strings.Split(out, "\n")
	for _, line := range lines[:len(lines)-1] {
		if strings.ContainsAny(line, "\r") {
			t.Fatalf("encoded line contains a raw carriage return: %q", line)
		}
		if strings.HasPrefix(line, "{") && !strings.HasSuffix(line, "}") {
			t.Fatalf("encoded message split across lines: %q", line)
		}
	}
	if !strings.Contains(out, "\"text\":\"a\\nb\"") {
		t.Fatalf("newline not escaped: %q", out)
	}
	if !strings.Contains(out, "\"crlf\":\"x\\r\\ny\"") {
		t.Fatalf("carriage return not escaped: %q", out)
	}
	if !strings.Contains(out, "true\n") {
		t.Fatalf("round-trip re-encode mismatch: %q", out)
	}
	if !strings.Contains(out, "\"message\":\"multi\\nline\\r\\nmessage\"") {
		t.Fatalf("error message not escaped: %q", out)
	}
}

func TestJSONRPCParseRequestVectors(t *testing.T) {
	source := `word show(raw: String) -> String
    let m = jsonrpc.parse(raw) catch problem
        print(error.code(problem))
        print(error.message(problem))
        jsonrpc.Message.Request(jsonrpc.Request(jsonrpc.Id.Int(0), ""))
    match m
        case jsonrpc.Message.Request(request)
            let idPart = match request.id
                case jsonrpc.Id.Int(value)
                    "int " + int.to-string(value)
                case jsonrpc.Id.Text(value)
                    "text " + value
            let paramsPart = match request.params
                case Option.None
                    "no-params"
                case Option.Some(_)
                    "params"
            "R " + request.method + " " + idPart + " " + paramsPart
        case jsonrpc.Message.Notification(note)
            "N " + note.method
        case jsonrpc.Message.Response(_)
            "S"
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"ping\",\"id\":1}"))
print(show("{\"method\":\"add\",\"id\":7,\"jsonrpc\":\"2.0\",\"params\":{\"a\":1}}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":\"abc\",\"method\":\"note\",\"params\":[1]}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"m\",\"id\":0}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"m\",\"id\":-3}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"m\",\"id\":170141183460469231731687303715884105727}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"m\",\"id\":-170141183460469231731687303715884105728}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"m\",\"id\":-0}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"m\",\"id\":1,\"params\":[true,null]}"))
`
	want := "R ping int 1 no-params\n" +
		"R add int 7 params\n" +
		"R note text abc params\n" +
		"R m int 0 no-params\n" +
		"R m int -3 no-params\n" +
		"R m int 170141183460469231731687303715884105727 no-params\n" +
		"R m int -170141183460469231731687303715884105728 no-params\n" +
		"R m int 0 no-params\n" +
		"R m int 1 params\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCParseNotificationVectors(t *testing.T) {
	source := `word show(raw: String) -> String
    let m = jsonrpc.parse(raw) catch problem
        print(error.code(problem))
        print(error.message(problem))
        jsonrpc.Message.Notification(jsonrpc.Notification(""))
    match m
        case jsonrpc.Message.Request(request)
            "R " + request.method
        case jsonrpc.Message.Notification(note)
            let paramsPart = match note.params
                case Option.None
                    "no-params"
                case Option.Some(_)
                    "params"
            "N " + note.method + " " + paramsPart
        case jsonrpc.Message.Response(_)
            "S"
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"initialized\"}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"update\",\"params\":{\"k\":1}}"))
print(show("{\"jsonrpc\":\"2.0\",\"method\":\"batch\",\"params\":[1,2]}"))
`
	want := "N initialized no-params\nN update params\nN batch params\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCParseResponseVectors(t *testing.T) {
	source := `word show(raw: String) -> String
    let m = jsonrpc.parse(raw) catch problem
        print(error.code(problem))
        print(error.message(problem))
        jsonrpc.Message.Response(jsonrpc.Response(Option.None))
    match m
        case jsonrpc.Message.Request(request)
            "R " + request.method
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
print(show("{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"a\":true}}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":\"r1\",\"result\":null}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":[1,null,false]}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":\"r1\",\"error\":{\"code\":-32601,\"message\":\"Method not found\"}}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":-32602,\"message\":\"Bad\",\"data\":{\"need\":\"x\"}}}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":-32603,\"message\":\"Boom\",\"data\":\"d\"}}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":-32600,\"message\":\"Invalid\",\"data\":null}}"))
print(show("{\"jsonrpc\":\"2.0\",\"id\":null,\"error\":{\"code\":-32700,\"message\":\"Parse error\"}}"))
print(show("{\"error\":{\"code\":-32700,\"message\":\"Parse error\"},\"jsonrpc\":\"2.0\",\"id\":null}"))
`
	want := "S int 1 result\n" +
		"S text r1 result\n" +
		"S int 2 result\n" +
		"S text r1 error -32601 no-data\n" +
		"S int 1 error -32602 data\n" +
		"S int 1 error -32603 data\n" +
		"S int 1 error -32600 data\n" +
		"S null error -32700 no-data\n" +
		"S null error -32700 no-data\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCParseRejectsBatchArrays(t *testing.T) {
	const message = "JSON-RPC batch arrays are not supported; send one message per line"
	rejectCheck(t, `"[]"`, message)
	rejectCheck(t, `"[{\"jsonrpc\":\"2.0\",\"method\":\"ping\",\"id\":1}]"`, message)
}

func TestJSONRPCParseRejectsInvalidEnvelope(t *testing.T) {
	cases := []struct{ name, raw, message string }{
		{"null", `"null"`, "JSON-RPC message must be a JSON object"},
		{"bool", `"true"`, "JSON-RPC message must be a JSON object"},
		{"number", `"2"`, "JSON-RPC message must be a JSON object"},
		{"string", `"\"hello\""`, "JSON-RPC message must be a JSON object"},
		{"missing jsonrpc", `"{\"method\":\"a\",\"id\":1}"`, "missing \"jsonrpc\" member"},
		{"wrong version", `"{\"jsonrpc\":\"1.0\",\"method\":\"a\",\"id\":1}"`, "\"jsonrpc\" must be \"2.0\""},
		{"number version", `"{\"jsonrpc\":2.0,\"method\":\"a\",\"id\":1}"`, "\"jsonrpc\" must be \"2.0\""},
		{"null version", `"{\"jsonrpc\":null,\"method\":\"a\",\"id\":1}"`, "\"jsonrpc\" must be \"2.0\""},
		{"bool version", `"{\"jsonrpc\":true,\"method\":\"a\",\"id\":1}"`, "\"jsonrpc\" must be \"2.0\""},
		{"method number", `"{\"jsonrpc\":\"2.0\",\"method\":1,\"id\":1}"`, "\"method\" must be a string"},
		{"method null", `"{\"jsonrpc\":\"2.0\",\"method\":null,\"id\":1}"`, "\"method\" must be a string"},
		{"method object", `"{\"jsonrpc\":\"2.0\",\"method\":{},\"id\":1}"`, "\"method\" must be a string"},
		{"method array", `"{\"jsonrpc\":\"2.0\",\"method\":[],\"id\":1}"`, "\"method\" must be a string"},
		{"request id null", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":null}"`, "request id must be a string or integer, not null"},
		{"request id bool", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":true}"`, "request id must be a string or integer"},
		{"request id fraction", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1.5}"`, "request id must be a string or integer"},
		{"request id whole", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1.0}"`, "request id must be a string or integer"},
		{"request id exponent", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1e3}"`, "request id must be a string or integer"},
		{"request id array", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":[]}"`, "request id must be a string or integer"},
		{"request id object", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":{}}"`, "request id must be a string or integer"},
		{"params null", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"params\":null}"`, "\"params\" must be a JSON object or array"},
		{"params string", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"params\":\"x\"}"`, "\"params\" must be a JSON object or array"},
		{"params number", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"params\":3}"`, "\"params\" must be a JSON object or array"},
		{"params bool", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"params\":false}"`, "\"params\" must be a JSON object or array"},
		{"notification with result", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"result\":null}"`, "unexpected member \"result\""},
		{"notification with error", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"error\":{\"code\":1,\"message\":\"x\"}}"`, "unexpected member \"error\""},
		{"request with result", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1,\"result\":null}"`, "unexpected member \"result\""},
		{"request with error", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1,\"error\":{\"code\":1,\"message\":\"x\"}}"`, "unexpected member \"error\""},
		{"response both", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":1,\"error\":{\"code\":1,\"message\":\"x\"}}"`, "response must contain exactly one of \"result\" or \"error\""},
		{"response both with null result", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":null,\"error\":{\"code\":1,\"message\":\"x\"}}"`, "response must contain exactly one of \"result\" or \"error\""},
		{"response neither", `"{\"jsonrpc\":\"2.0\",\"id\":1}"`, "response must contain exactly one of \"result\" or \"error\""},
		{"response missing id", `"{\"jsonrpc\":\"2.0\",\"result\":1}"`, "response is missing \"id\""},
		{"response missing id error", `"{\"jsonrpc\":\"2.0\",\"error\":{\"code\":1,\"message\":\"x\"}}"`, "response is missing \"id\""},
		{"response id bool", `"{\"jsonrpc\":\"2.0\",\"id\":true,\"result\":1}"`, "response id must be a string, integer, or null"},
		{"response id fraction", `"{\"jsonrpc\":\"2.0\",\"id\":1.5,\"result\":1}"`, "response id must be a string, integer, or null"},
		{"response id object", `"{\"jsonrpc\":\"2.0\",\"id\":{},\"result\":1}"`, "response id must be a string, integer, or null"},
		{"response id array", `"{\"jsonrpc\":\"2.0\",\"id\":[1],\"result\":1}"`, "response id must be a string, integer, or null"},
		{"successful null id", `"{\"jsonrpc\":\"2.0\",\"id\":null,\"result\":1}"`, "successful response id must not be null"},
		{"response with method", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":1,\"method\":\"a\"}"`, "unexpected member \"result\""},
		{"response with params", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":1,\"params\":{}}"`, "unexpected member \"params\""},
		{"error not object", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":1}"`, "\"error\" must be a JSON object"},
		{"error missing code", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"message\":\"x\"}}"`, "error \"code\" must be an integer"},
		{"error missing message", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":1}}"`, "error \"message\" must be a string"},
		{"error code string", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":\"x\",\"message\":\"m\"}}"`, "error \"code\" must be an integer"},
		{"error code fraction", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":1.5,\"message\":\"m\"}}"`, "error \"code\" must be an integer"},
		{"error code exponent", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":1e3,\"message\":\"m\"}}"`, "error \"code\" must be an integer"},
		{"error code bool", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":true,\"message\":\"m\"}}"`, "error \"code\" must be an integer"},
		{"error code null", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":null,\"message\":\"m\"}}"`, "error \"code\" must be an integer"},
		{"error message number", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":1,\"message\":2}}"`, "error \"message\" must be a string"},
		{"error unknown member", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":1,\"message\":\"m\",\"nope\":2}}"`, "error has unknown member \"nope\""},
		{"unknown member request", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"id\":1,\"extra\":2}"`, "unknown member \"extra\""},
		{"unknown member notification", `"{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"meta\":{}}"`, "unknown member \"meta\""},
		{"unknown member response", `"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":1,\"extra\":2}"`, "unknown member \"extra\""},
		{"no method no id", `"{\"jsonrpc\":\"2.0\"}"`, "JSON-RPC message must be a request, notification, or response"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rejectCheck(t, tc.raw, tc.message)
		})
	}
}

func TestJSONRPCParsePassesThroughJSONErrors(t *testing.T) {
	source := `let a = jsonrpc.parse("{") catch problem
    print(error.code(problem))
    jsonrpc.Message.Response(jsonrpc.Response(Option.None))
print("first done")
let b = jsonrpc.parse("{\"jsonrpc\":\"2.0\",\"method\":\"a\",\"method\":\"b\"}") catch problem
    print(error.code(problem))
    jsonrpc.Message.Response(jsonrpc.Response(Option.None))
print("second done")
`
	want := "json-syntax\nfirst done\njson-field\nsecond done\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCEncodeInvalidNumberPropagates(t *testing.T) {
	source := `let bad = jsonrpc.Request(jsonrpc.Id.Int(1), "m", Option.Some(Json.Number("1.2.3")))
let enc = jsonrpc.encode-request(bad) catch problem
    print(error.code(problem))
    print(error.message(problem))
    "failed"
print(enc == "failed")
`
	want := "json-type\nnumber literal \"1.2.3\" is not valid JSON at \"/params\"\ntrue\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONRPCIdEqual(t *testing.T) {
	source := `print(jsonrpc.id-equal(jsonrpc.Id.Int(1), jsonrpc.Id.Int(1)))
print(jsonrpc.id-equal(jsonrpc.Id.Text("1"), jsonrpc.Id.Text("1")))
print(jsonrpc.id-equal(jsonrpc.Id.Int(1), jsonrpc.Id.Text("1")))
print(jsonrpc.id-equal(jsonrpc.Id.Int(-2), jsonrpc.Id.Text("-2")))
print(jsonrpc.id-equal(jsonrpc.Id.Int(1), jsonrpc.Id.Int(2)))
print(jsonrpc.id-equal(jsonrpc.Id.Text("a"), jsonrpc.Id.Text("b")))
print(jsonrpc.id-equal(jsonrpc.Id.Text(""), jsonrpc.Id.Text("")))
`
	want := "true\ntrue\nfalse\nfalse\nfalse\nfalse\ntrue\n"
	if got := runJSONRPC(t, source); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}
