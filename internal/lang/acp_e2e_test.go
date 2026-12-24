package lang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// #355 end-to-end: a Zhex ACP client (testdata/acp-client.zhex) spawns and
// drives a Zhex ACP server (testdata/acp-server.zhex) over proc.spawn,
// exercising multi-turn prompts, streaming session/update notifications, a
// mid-turn permission round trip, #337 cancellation with the session/cancel
// drain, and the clean close-stdin shutdown. The interpreter run drives the
// server through the shared TestACPHelperProcess "server" mode; the native
// run compiles both fixtures (internal/native/acp_test.go).

// acpClientFixture reads the client fixture with its module preamble.
func acpClientFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "acp-client.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func acpServerFixtureSource(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "acp-server.zhex"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// acpExpectedClientOutput is the deterministic assertion surface of the
// client fixture's three turns.
func acpExpectedClientOutput() string {
	return "agent zhex-test-agent\n" +
		"session sess-1\n" +
		"config model model model-1 [model-1:Model 1,model-2:Model 2]\n" +
		"config thought_level thought_level medium [low:Low,medium:Medium,high:High]\n" +
		"set model model-2\n" +
		"config model model model-2 [model-1:Model 1,model-2:Model 2]\n" +
		"config thought_level thought_level high [low:Low,high:High]\n" +
		"update agent_message_chunk: hello from zhex\n" +
		"update agent_message_chunk: still working\n" +
		"update config_option_update: \n" +
		"stop end_turn\n" +
		"config model model model-2 [model-1:Model 1,model-2:Model 2]\n" +
		"config thought_level thought_level low [low:Low,high:High]\n" +
		"update agent_message_chunk: hello from zhex\n" +
		"update agent_message_chunk: still working\n" +
		"update tool_call_update: chose allow-once\n" +
		"stop end_turn\n" +
		"cancel-marker\n" +
		"update agent_message_chunk: hello from zhex\n" +
		"update agent_message_chunk: still working\n" +
		"update tool_call_update: chose cancelled\n" +
		"stop cancelled\n"
}

func TestACPEndToEndInterpreterZhexClientDrivesZhexServer(t *testing.T) {
	dir := t.TempDir()
	servedone := filepath.Join(dir, "servedone")
	t.Setenv("ZHEX_ACP_HELPER", "1")
	t.Setenv("ZHEX_ACP_MODE", "server")
	t.Setenv("ZHEX_ACP_SERVEDONE", servedone)
	cancel := zhexrt.NewCancel()
	var out safeBuffer
	done := make(chan error, 1)
	source := acpClientFixture(t)
	args := []string{os.Args[0], "-test.run=^TestACPHelperProcess$"}
	go func() {
		done <- RunWithModulesOptions("acp-client.zhex", source, strings.NewReader(""), &out, RunOptions{Args: args, Cancel: cancel}, nil)
	}()
	// Signal the #337 cancellation once the client has announced its third
	// (cancel) turn; the blocked proc.read-line wakes, the client writes
	// session/cancel, and the turn drains to the rewritten stop reason.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), "cancel-marker") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(out.String(), "cancel-marker") {
		t.Fatalf("client never reached its cancel turn: %q", out.String())
	}
	time.Sleep(100 * time.Millisecond)
	cancel.Signal()
	err := <-done
	if err != nil {
		t.Fatalf("client run failed: %v\noutput:\n%s", err, out.String())
	}
	if out.String() != acpExpectedClientOutput() {
		t.Fatalf("client output =\n%s\nwant:\n%s", out.String(), acpExpectedClientOutput())
	}
	if cancel.Pending() {
		t.Fatal("pending flag must be consumed")
	}
	// The server child saw the clean close-stdin shutdown and exited 0.
	acpWaitFile(t, servedone)
	acpWaitDead(t, servedone+".started")
}

func TestACPEndToEndInterpreterServerCleanCloseStdin(t *testing.T) {
	// A client that only initializes and closes proves the shutdown path
	// alone: close-stdin gives the server EOF, serve returns Ok, the helper
	// writes the servedone marker, and nothing leaks.
	dir := t.TempDir()
	servedone := filepath.Join(dir, "servedone")
	t.Setenv("ZHEX_ACP_HELPER", "1")
	t.Setenv("ZHEX_ACP_MODE", "server")
	t.Setenv("ZHEX_ACP_SERVEDONE", servedone)
	source := `use std/acp

var argv: List<String> = []
let server = console.arg(0) try
argv = list.append(argv, server)
if console.args-count() > 1
    let flag = console.arg(1) try
    argv = list.append(argv, flag)
let client = acp.spawn(argv, ".", "inherit") try
defer acp.close(client)
let caps = acp.client-capabilities(true, true, false)
let info = acp.initialize(client, caps) try
print("agent " + info.agent-name)
`
	var out safeBuffer
	t.Logf("close test starting")
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("close.zhex", source, strings.NewReader(""), &out, RunOptions{Args: []string{os.Args[0], "-test.run=^TestACPHelperProcess$"}}, nil)
	}()
	var err error
	select {
	case err = <-done:
	case <-time.After(8 * time.Second):
		started, _ := os.ReadFile(servedone + ".started")
		t.Fatalf("close test timed out; servedone.started=%q; output so far:\n%s", started, out.String())
	}
	if err != nil {
		t.Fatalf("run failed: %v\noutput:\n%s", err, out.String())
	}
	if out.String() != "agent zhex-test-agent\n" {
		t.Fatalf("output = %q", out.String())
	}
	acpWaitFile(t, servedone)
	// The server fixture ran and exited cleanly (no work was asked of it).
	acpWaitDead(t, servedone+".started")
}
