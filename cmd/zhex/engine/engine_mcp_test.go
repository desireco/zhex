package main

import (
	"strings"
	"testing"
)

// #354 browser-engine parity for std/mcp: the stdio server runs over the
// engine's stdin and stdout, and both client transports stop at their host
// seams with a catchable not-available-in-build.

func TestEngineMCPServer(t *testing.T) {
	t.Parallel()
	engineModule(t)
	source := `use std/mcp

word _echo(context: mcp.Context, arguments: Json) -> mcp.ToolReply
    mcp.progress(context, 1)
    mcp.ToolReply.Done(mcp.tool-text("hi"))

var server = mcp.server("engine", "1")
server = mcp.add-tool(server, mcp.Tool("echo", json.parse("{\"type\":\"object\"}") try), _echo(_, _))
mcp.serve-stdio(server) try
`
	meta := `"_meta":{"progressToken":1,"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	stdin := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo",` + meta + `}}` + "\n"
	result := runProbe(t, source, stdin)
	if result.Exit != 0 || result.Diagnostics != "" {
		t.Fatalf("exit = %d, diagnostics:\n%s", result.Exit, result.Diagnostics)
	}
	lines := strings.Split(strings.TrimSpace(result.Output), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "notifications/progress") || !strings.Contains(lines[1], `"text":"hi"`) {
		t.Fatalf("output:\n%s", result.Output)
	}
}

func TestEngineMCPClientBoundary(t *testing.T) {
	t.Parallel()
	engineModule(t)
	for _, source := range []string{
		`use std/mcp
let client = mcp.connect-stdio(["true"]) catch problem
    print("fenced:" + error.code(problem))
    console.exit(0)
print("unreachable")
`,
		`use std/mcp
let info = mcp.discover(mcp.connect-http("http://localhost/mcp") try) catch problem
    print("fenced:" + error.code(problem))
    console.exit(0)
print("unreachable")
`,
	} {
		result := runProbe(t, source, "")
		if result.Exit != 0 || result.Output != "fenced:not-available-in-build\n" || result.Diagnostics != "" {
			t.Fatalf("exit %d, output %q, diagnostics %q", result.Exit, result.Output, result.Diagnostics)
		}
	}
}
