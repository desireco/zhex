package lang

import (
	"strings"
	"testing"
)

// TestWatNetWordsFence pins the net vocabulary's fence in compiled
// WebAssembly (#331): every word — including the omitted-default fetch and
// the non-Result metadata and close words — fails emission with
// not-available-in-build naming the word, and the resource types themselves
// fence when a word signature carries them.
func TestWatNetWordsFence(t *testing.T) {
	for _, tc := range []struct{ name, source, construct string }{
		{"fetch with timeout", "let empty: Map<String, List<String>> = {}\nlet r = net.fetch(\"GET\", \"http://127.0.0.1:1/x\", empty, bytes.empty(), 1000) try\nprint(\"x\")\n", "net.fetch"},
		{"fetch default timeout", "let empty: Map<String, List<String>> = {}\nlet r = net.fetch(\"GET\", \"http://127.0.0.1:1/x\", empty, bytes.empty()) try\nprint(\"x\")\n", "net.fetch"},
		{"fetch partial", "let empty: Map<String, List<String>> = {}\nlet get = net.fetch(\"GET\", \"http://127.0.0.1:1/x\", empty, bytes.empty(), _)\nlet r = get(1000) try\nprint(\"x\")\n", "net.fetch"},
		{"status", "word f(r: NetResponse) -> Int\n    net.status(r)\nprint(\"x\")\n", "NetResponse"},
		{"status-text", "word f(r: NetResponse) -> String\n    net.status-text(r)\nprint(\"x\")\n", "NetResponse"},
		{"url", "word f(r: NetResponse) -> String\n    net.url(r)\nprint(\"x\")\n", "NetResponse"},
		{"headers", "word f(r: NetResponse) -> Map<String, List<String>>\n    net.headers(r)\nprint(\"x\")\n", "NetResponse"},
		{"response-stream", "word f(r: NetResponse) -> NetStream\n    net.response-stream(r)\nprint(\"x\")\n", "NetStream"},
		{"close-response", "word f(r: NetResponse)\n    net.close-response(r)\nprint(\"x\")\n", "NetResponse"},
		{"stream parameter", "word f(s: NetStream) -> Bool\n    true\nprint(\"x\")\n", "NetStream"},
		{"read-line partial", "let take = net.read-line _\nprint(\"x\")\n", "net.read-line"},
		{"read-line through a stream word", "word f(s: NetStream) -> Bool\n    net.read-line(s) try\n    true\nprint(\"x\")\n", "NetStream"},
		{"read-chunk partial", "let take = net.read-chunk _\nprint(\"x\")\n", "net.read-chunk"},
		{"used partial", "let flag = net.used _\nprint(\"x\")\n", "net.used"},
		{"close partial", "let closer = net.close _\nprint(\"x\")\n", "net.close"},
		{"response result", "word f() -> Result<NetResponse, Error>\n    ok(net.fetch(\"GET\", \"http://127.0.0.1:1/x\", {\"X\": [\"v\"]}, bytes.empty()) try)\nprint(\"x\")\n", "net.fetch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompileWat("repl", tc.source, nil, WatSkinBrowser)
			if err == nil {
				t.Fatalf("compiled; want not-available-in-build naming %s", tc.construct)
			}
			report, ok := Report(err)
			if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) || !strings.Contains(report, tc.construct) {
				t.Fatalf("error %v; want not-available-in-build naming %s", err, tc.construct)
			}
		})
	}
}
