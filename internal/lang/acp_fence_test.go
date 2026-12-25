package lang

import (
	"strings"
	"testing"
)

// #355 compiled-WebAssembly fences: std/acp's client half sits on proc.spawn
// and friends, so every client word (and a partial of one) fences with
// not-available-in-build naming the underlying proc word, while a
// server-only program — read-line, console.write, json, jsonrpc only —
// compiles on both skins with no new fence of its own.
func TestWatFencesACPClientAtProcSeam(t *testing.T) {
	words := []struct{ word, source string }{
		{"proc.spawn", "use std/acp\nlet client = acp.spawn([\"true\"]) try\nprint(\"x\")\n"},
		{"proc.spawn", "use std/acp\nword start(argv: List<String>) -> Bool\n    let client = acp.spawn(argv) try\n    true\n\nprint(\"x\")\n"},
		{"proc.spawn", "use std/acp\nlet f = acp.spawn _\nprint(\"x\")\n"},
		{"proc.write-line", "use std/acp\nlet client = acp.spawn([\"true\"], \".\", \"discard\") try\nacp.cancel(client, \"s\") try\nprint(\"x\")\n"},
		{"proc.read-line", "use std/acp\nlet client = acp.spawn([\"true\"], \".\", \"discard\") try\nlet caps = acp.client-capabilities()\nlet info = acp.initialize(client, caps) try\nprint(\"x\")\n"},
		{"proc.spawn", "use std/acp\nlet client = acp.spawn([\"true\"], \".\", \"discard\") try\ndefer acp.close(client)\nprint(\"x\")\n"},
		{"Proc", "use std/acp\nlet client = acp.spawn([\"true\"], \".\", \"discard\") try\nprint(\"x\")\n"},
	}
	for _, skin := range []struct {
		name string
		skin WatSkin
	}{{"browser", WatSkinBrowser}, {"wasi", WatSkinWASI}} {
		for _, tc := range words {
			t.Run(tc.word+" "+skin.name, func(t *testing.T) {
				_, err := CompileWat("main.zhex", tc.source, nil, skin.skin)
				if err == nil {
					t.Fatalf("client word compiled without a fence: %s", tc.source)
				}
				report, ok := Report(err)
				if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) {
					t.Fatalf("fence code missing: %s", report)
				}
				if !strings.Contains(err.Error(), "is not available in this build") {
					t.Fatalf("fence does not name the word: %v", err)
				}
			})
		}
	}

	t.Run("pure helpers compile", func(t *testing.T) {
		// The pure ACP helpers touch no host seam: they compile on both
		// skins. prompt-result's usage default is passed explicitly because
		// omitted word-parameter defaults fence in compiled WebAssembly.
		source := `use std/acp
print(json.encode(acp.client-capabilities(true, false, false)) try)
print(json.encode(acp.text-block("hi")) try)
print(int.to-string(list.length(acp.text-prompt("hi"))))
print(json.encode(acp.new-session-result("s1")) try)
let config-values = [acp.config-value("m1", "Model 1")]
print(json.encode(acp.config-option("model", "Model", "model", "m1", config-values)) try)
print(json.encode(acp.config-options-result(config-values)) try)
print(json.encode(acp.config-option-update(config-values)) try)
print(json.encode(acp.new-session-result-with-options("s1", config-values)) try)
print(json.encode(acp.prompt-result("end_turn", Option.None)) try)
print(json.encode(acp.permission-option("a", "A", "allow_once")) try)
print(int.to-string(acp.auth-required))
`
		for _, skin := range []struct {
			name string
			skin WatSkin
		}{{"browser", WatSkinBrowser}, {"wasi", WatSkinWASI}} {
			t.Run(skin.name, func(t *testing.T) {
				if _, err := CompileWat("main.zhex", source, nil, skin.skin); err != nil {
					t.Fatalf("pure helper program must compile: %v", err)
				}
			})
		}
	})

	t.Run("serve fences at a record default", func(t *testing.T) {
		// The server half is pure Zhex over read-line and console.write, but
		// it composes std/jsonrpc records with their field defaults, which
		// compiled WebAssembly does not fill. No acp.serve program compiles
		// to WebAssembly in this build.
		source := `use std/acp

word _on-new(conn: acp.Conn, params: Json) -> acp.Reply
    acp.Reply.Ok(acp.new-session-result("sess-1"))

word _on-prompt(turn: acp.Turn, params: Json) -> acp.Reply
    let sent = acp.emit-update(turn, acp.text-block("hi")) catch problem
        _nothing()
    acp.Reply.Ok(acp.prompt-result("end_turn", Option.None))

word _nothing() -> Unit
    pass

word _on-load(turn: acp.Turn, params: Json) -> acp.Reply
    acp.Reply.Ok(Json.Object({}))

var caps-fields: Map<String, Json> = {}
let on-new = _on-new(_, _)
let on-prompt = _on-prompt(_, _)
let on-load = _on-load(_, _)
let agent = acp.Agent("zhex-agent", "0.1.0", Json.Object(caps-fields), on-new, on-prompt, on-load)
acp.serve(agent) try
`
		for _, skin := range []struct {
			name string
			skin WatSkin
		}{{"browser", WatSkinBrowser}, {"wasi", WatSkinWASI}} {
			t.Run(skin.name, func(t *testing.T) {
				_, err := CompileWat("main.zhex", source, nil, skin.skin)
				if err == nil {
					t.Fatal("acp.serve compiled to WebAssembly; update this row and the ACP docs")
				}
				report, ok := Report(err)
				if !ok || !strings.Contains(report, `"code":"not-available-in-build"`) {
					t.Fatalf("fence code missing: %s", report)
				}
				if !strings.Contains(report, "record field defaults") {
					t.Fatalf("the fence must name what is missing: %s", report)
				}
			})
		}
	})
}
