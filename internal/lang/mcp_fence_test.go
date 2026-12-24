package lang

import (
	"strings"
	"testing"
)

// #354 compiled-WebAssembly fences: std/mcp's words stop at the host seams
// they sit on, and at the pre-existing error.new seam. The pure helpers
// compile; internal/wasm/testdata/mcp-helpers.zhex runs them.
func TestWatFencesMCPAtItsSeams(t *testing.T) {
	const client = "use std/mcp\nlet client = mcp.connect-stdio([\"true\"], mcp.ClientConfig(), \".\", \"discard\") try\n"
	const server = "use std/mcp\nlet server = mcp.server(\"s\", \"1\", \"\")\n"
	for _, source := range []string{
		client + "print(\"x\")\n",
		"use std/mcp\nlet info = mcp.discover(mcp.connect-http(\"http://localhost/mcp\", mcp.ClientConfig()) try) try\n",
		"use std/mcp\nlet info = mcp.discover-auth(\"http://localhost/mcp\", 1000, 1000) try\n",
		server + "mcp.serve-stdio(server) try\n",
		server + "let listener = mcp.listen-http(0, \"127.0.0.1\") try\n",
	} {
		for _, skin := range []WatSkin{WatSkinBrowser, WatSkinWASI} {
			_, err := CompileWat("main.zhex", source, nil, skin)
			if err == nil {
				t.Fatalf("compiled without a fence: %s", source)
			}
			report, ok := Report(err)
			if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) {
				t.Errorf("%s: %v", source, err)
			}
		}
	}
}
