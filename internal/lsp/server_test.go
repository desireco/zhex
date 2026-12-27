package lsp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type testClient struct {
	t      *testing.T
	w      io.Writer
	r      *bufio.Reader
	nextID int
}

func newTestClient(t *testing.T, w io.Writer, r io.Reader) *testClient {
	return &testClient{t: t, w: w, r: bufio.NewReader(r)}
}

// serveResult captures both Serve returns from the server goroutine.
type serveResult struct {
	exitWithoutShutdown bool
	err                 error
}

func (c *testClient) send(v any) {
	c.t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		c.t.Fatalf("marshal: %v", err)
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	if _, err := io.WriteString(c.w, header); err != nil {
		c.t.Fatalf("write header: %v", err)
	}
	if _, err := c.w.Write(body); err != nil {
		c.t.Fatalf("write body: %v", err)
	}
}

func (c *testClient) request(method string, params any) int {
	c.nextID++
	id := c.nextID
	c.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	return id
}

func (c *testClient) notify(method string, params any) {
	c.send(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

type rawRPC struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (c *testClient) read() rawRPC {
	c.t.Helper()
	contentLength := -1
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			c.t.Fatalf("read header: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if contentLength < 0 {
				continue
			}
			break
		}
		if name, val, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(val))
			if err != nil {
				c.t.Fatalf("bad Content-Length: %v", err)
			}
			contentLength = n
		}
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(c.r, body); err != nil {
		c.t.Fatalf("read body: %v", err)
	}
	var msg rawRPC
	if err := json.Unmarshal(body, &msg); err != nil {
		c.t.Fatalf("unmarshal response %q: %v", string(body), err)
	}
	return msg
}

func TestLSPServerEndToEnd(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()

	client := newTestClient(t, inW, outR)

	// 1. initialize
	client.request("initialize", map[string]any{"capabilities": map[string]any{}})
	resp := client.read()
	if resp.Error != nil {
		t.Fatalf("initialize error: %+v", resp.Error)
	}
	var initRes initializeResult
	if err := json.Unmarshal(resp.Result, &initRes); err != nil {
		t.Fatalf("unmarshal initialize: %v", err)
	}
	if initRes.Capabilities.TextDocumentSync != 1 ||
		!initRes.Capabilities.HoverProvider ||
		!initRes.Capabilities.DefinitionProvider ||
		!initRes.Capabilities.DocumentSymbolProvider ||
		!initRes.Capabilities.DocumentFormattingProvider ||
		initRes.Capabilities.CompletionProvider == nil ||
		len(initRes.Capabilities.CompletionProvider.TriggerCharacters) != 2 ||
		initRes.Capabilities.CompletionProvider.TriggerCharacters[0] != "." ||
		initRes.Capabilities.CompletionProvider.TriggerCharacters[1] != "/" {
		t.Fatalf("unexpected capabilities: %+v", initRes.Capabilities)
	}
	client.notify("initialized", map[string]any{})

	// Use a temp dir path (files do NOT exist on disk; sibling resolution must use in-memory docs).
	dir := t.TempDir()
	mathURI := pathToURI(filepath.Join(dir, "math.zhex"))
	mainURI := pathToURI(filepath.Join(dir, "main.zhex"))

	mathSrc := "## Adds two numbers.\nword add(a: Int, b: Int) -> Int\n    a + b\n"
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: mathURI, LanguageID: "zhex", Version: 1, Text: mathSrc},
	})
	notif := client.read()
	if notif.Method != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %q", notif.Method)
	}
	var diagParams publishDiagnosticsParams
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if diagParams.URI != mathURI || len(diagParams.Diagnostics) != 0 {
		t.Fatalf("expected 0 diagnostics for valid math.zhex, got %+v", diagParams)
	}

	// 2. didOpen with error -> diagnostics with code & docs URL
	brokenMain := "use math\nlet x = math.add(1, \"oops\")\n"
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: mainURI, LanguageID: "zhex", Version: 1, Text: brokenMain},
	})
	notif = client.read()
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if diagParams.URI != mainURI || len(diagParams.Diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic for broken main.zhex, got %+v", diagParams)
	}
	d := diagParams.Diagnostics[0]
	if d.Severity != 1 || d.Source != "zhex" || d.Code == "" || d.CodeDescription == nil || !strings.Contains(d.CodeDescription.Href, "#"+d.Code) || d.Range.Start.Line != 1 {
		t.Fatalf("unexpected diagnostic: %+v", d)
	}

	// 3. didChange fixes the error -> clears diagnostics
	goodMain := strings.Join([]string{
		"use math",
		"",
		"## Answer constant.",
		"const ANSWER = 42",
		"",
		"type Point = record",
		"    x: Int",
		"    y: Int",
		"",
		"## Compute total.",
		"word total(n: Int) -> Int",
		"    let doubled = math.add(n, n)",
		"    doubled + ANSWER",
		"",
		"let p = Point(1, 2)",
		"print(total(p.x))",
		"",
	}, "\n")
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: goodMain}},
	})
	notif = client.read()
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if len(diagParams.Diagnostics) != 0 {
		t.Fatalf("expected cleared diagnostics, got %+v", diagParams.Diagnostics)
	}

	// 4. hover on `math.add` (0-based line 11, char 20)
	client.request("textDocument/hover", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 11, Character: 20},
	})
	resp = client.read()
	var hover lspHover
	if err := json.Unmarshal(resp.Result, &hover); err != nil {
		t.Fatalf("unmarshal hover: %v", err)
	}
	if hover.Contents.Kind != "markdown" || !strings.Contains(hover.Contents.Value, "word math.add(a: Int, b: Int) -> Int") || !strings.Contains(hover.Contents.Value, "Adds two numbers.") {
		t.Fatalf("unexpected hover: %+v", hover)
	}

	// 5. definition: cross-module `math.add` (in memory!)
	client.request("textDocument/definition", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 11, Character: 20},
	})
	resp = client.read()
	var loc lspLocation
	if err := json.Unmarshal(resp.Result, &loc); err != nil {
		t.Fatalf("unmarshal definition: %v", err)
	}
	if loc.URI != mathURI || loc.Range.Start.Line != 1 {
		t.Fatalf("unexpected cross-module definition: %+v (want %s line 1)", loc, mathURI)
	}

	// 6. definition: same-file `total` call on line 15, char 8 (`print(total(p.x))`)
	client.request("textDocument/definition", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 15, Character: 8},
	})
	resp = client.read()
	if err := json.Unmarshal(resp.Result, &loc); err != nil {
		t.Fatalf("unmarshal same-file definition: %v", err)
	}
	if loc.URI != mainURI || loc.Range.Start.Line != 10 {
		t.Fatalf("unexpected same-file definition: %+v", loc)
	}

	// 7. documentSymbol
	client.request("textDocument/documentSymbol", documentSymbolParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
	})
	resp = client.read()
	var syms []lspDocumentSymbol
	if err := json.Unmarshal(resp.Result, &syms); err != nil {
		t.Fatalf("unmarshal symbols: %v", err)
	}
	if len(syms) != 3 || syms[0].Name != "ANSWER" || syms[1].Name != "Point" || len(syms[1].Children) != 2 || syms[2].Name != "total" {
		t.Fatalf("unexpected documentSymbol: %+v", syms)
	}

	// 8. completion: `math.` (in-memory module) and `list.`
	compDoc := goodMain + "math.\n"
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: compDoc}},
	})
	_ = client.read() // publishDiagnostics for incomplete line
	compLine := strings.Count(goodMain, "\n")
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: compLine, Character: 5},
	})
	resp = client.read()
	var items []lspCompletionItem
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal completions: %v", err)
	}
	foundAdd := false
	for _, it := range items {
		if it.Label == "add" {
			foundAdd = true
		}
	}
	if !foundAdd {
		t.Fatalf("expected 'add' in math. completions, got %+v", items)
	}

	// 9. formatting
	unformattedURI := pathToURI(filepath.Join(dir, "fmt.zhex"))
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: unformattedURI, LanguageID: "zhex", Version: 1, Text: "let a=1+2\n"},
	})
	_ = client.read()
	client.request("textDocument/formatting", documentFormattingParams{
		TextDocument: textDocumentIdentifier{URI: unformattedURI},
	})
	resp = client.read()
	var edits []lspTextEdit
	if err := json.Unmarshal(resp.Result, &edits); err != nil {
		t.Fatalf("unmarshal formatting: %v", err)
	}
	if len(edits) != 1 || edits[0].NewText != "let a = 1 + 2\n" {
		t.Fatalf("unexpected formatting edits: %+v", edits)
	}

	// Already formatted -> empty edits []
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: unformattedURI},
		ContentChanges: []contentChangeEvent{{Text: "let a = 1 + 2\n"}},
	})
	_ = client.read()
	client.request("textDocument/formatting", documentFormattingParams{
		TextDocument: textDocumentIdentifier{URI: unformattedURI},
	})
	resp = client.read()
	if err := json.Unmarshal(resp.Result, &edits); err != nil {
		t.Fatalf("unmarshal clean formatting: %v", err)
	}
	if len(edits) != 0 {
		t.Fatalf("expected 0 edits for clean doc, got %+v", edits)
	}

	// 10. didClose clears diagnostics
	client.notify("textDocument/didClose", didCloseParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
	})
	notif = client.read()
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal didClose diagnostics: %v", err)
	}
	if diagParams.URI != mainURI || len(diagParams.Diagnostics) != 0 {
		t.Fatalf("expected empty diagnostics on didClose, got %+v", diagParams)
	}

	// 11. shutdown + exit
	client.request("shutdown", nil)
	resp = client.read()
	if resp.Error != nil || string(resp.Result) != "null" {
		t.Fatalf("unexpected shutdown response: %+v", resp)
	}
	client.notify("exit", nil)
	_ = inW.Close()

	res := <-done
	if res.err != nil {
		t.Fatalf("Serve returned error: %v", res.err)
	}
	if res.exitWithoutShutdown {
		t.Fatalf("shutdown before exit should exit cleanly")
	}
}

func TestLSPServerUTF16Positions(t *testing.T) {
	// LSP positions count UTF-16 code units while the language counts runes,
	// so each astral character before a name shifts the LSP character by one
	// extra unit, in published ranges and in requests alike.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()

	client := newTestClient(t, inW, outR)

	dir := t.TempDir()
	mainURI := pathToURI(filepath.Join(dir, "astral.zhex"))

	// Line 5 rune columns: echo spans 14..18, q sits at 26; the two emoji
	// before them add two UTF-16 units, so echo starts at character 15 and
	// the q diagnostic at 27.
	src := "word echo(s: String) -> String\n    s\n\nlet msg = \"hi\"\nprint(\"🎉🎉\" + echo(msg) + q)\n"
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: mainURI, LanguageID: "zhex", Version: 1, Text: src},
	})
	notif := client.read()
	var diagParams publishDiagnosticsParams
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if diagParams.URI != mainURI || len(diagParams.Diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %+v", diagParams)
	}
	d := diagParams.Diagnostics[0]
	if d.Range.Start.Line != 4 || d.Range.Start.Character != 27 || d.Range.End.Character != 28 {
		t.Fatalf("unexpected diagnostic range: %+v", d.Range)
	}

	// Hover over `echo` at UTF-16 character 17 (rune column 16).
	client.request("textDocument/hover", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 4, Character: 17},
	})
	resp := client.read()
	var hover lspHover
	if err := json.Unmarshal(resp.Result, &hover); err != nil {
		t.Fatalf("unmarshal hover: %v", err)
	}
	if !strings.Contains(hover.Contents.Value, "word echo(s: String) -> String") {
		t.Fatalf("unexpected hover: %+v", hover)
	}
	if hover.Range == nil || hover.Range.Start.Line != 4 || hover.Range.Start.Character != 15 || hover.Range.End.Character != 19 {
		t.Fatalf("unexpected hover range: %+v", hover.Range)
	}

	// Definition of `echo` from the same position; the word sits at line 1
	// column 6 (character 5, no astral runes on that line).
	client.request("textDocument/definition", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 4, Character: 17},
	})
	resp = client.read()
	var loc lspLocation
	if err := json.Unmarshal(resp.Result, &loc); err != nil {
		t.Fatalf("unmarshal definition: %v", err)
	}
	if loc.URI != mainURI || loc.Range.Start.Line != 0 || loc.Range.Start.Character != 5 || loc.Range.End.Character != 9 {
		t.Fatalf("unexpected definition: %+v", loc)
	}

	client.request("shutdown", nil)
	_ = client.read()
	client.notify("exit", nil)
	_ = inW.Close()
	res := <-done
	if res.err != nil {
		t.Fatalf("Serve returned error: %v", res.err)
	}
	if res.exitWithoutShutdown {
		t.Fatalf("shutdown before exit should exit cleanly")
	}
}

func TestLSPServerUnusedValueDiagnostic(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()

	client := newTestClient(t, inW, outR)
	client.request("initialize", map[string]any{"capabilities": map[string]any{}})
	_ = client.read()
	client.notify("initialized", map[string]any{})

	dir := t.TempDir()
	mainURI := pathToURI(filepath.Join(dir, "main.zhex"))
	src := "word f(n: Int) -> Int\n    1 + 1\n    n\n"
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: mainURI, LanguageID: "zhex", Version: 1, Text: src},
	})
	notif := client.read()
	if notif.Method != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %q", notif.Method)
	}
	var diagParams publishDiagnosticsParams
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if len(diagParams.Diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %+v", diagParams.Diagnostics)
	}
	d := diagParams.Diagnostics[0]
	if d.Code != "unused-value" || d.Message != "this value is not used\nHint: write `return …` to answer here, or remove the line" ||
		d.Range.Start.Line != 1 || d.Range.Start.Character != 4 ||
		d.Range.End.Line != 1 || d.Range.End.Character != 9 ||
		d.CodeDescription == nil || !strings.Contains(d.CodeDescription.Href, "#unused-value") {
		t.Fatalf("unexpected diagnostic: %+v", d)
	}

	client.request("shutdown", nil)
	_ = client.read()
	client.notify("exit", nil)
	_ = inW.Close()
	res := <-done
	if res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("Serve returned %+v", res)
	}
}

func TestLSPServerErrorRepliesAndSurvives(t *testing.T) {
	// A body that is not a JSON-RPC message earns one -32700 parse-error
	// response and the message loop keeps serving.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()

	client := newTestClient(t, inW, outR)

	client.send("not json")
	resp := client.read()
	if resp.Error == nil || resp.Error.Code != -32700 || string(resp.ID) != "null" {
		t.Fatalf("expected -32700 parse error, got %+v", resp)
	}

	client.request("shutdown", nil)
	resp = client.read()
	if resp.Error != nil || string(resp.Result) != "null" {
		t.Fatalf("server did not survive the parse error: %+v", resp)
	}
	client.notify("exit", nil)
	_ = inW.Close()
	res := <-done
	if res.err != nil {
		t.Fatalf("Serve returned error: %v", res.err)
	}
	if res.exitWithoutShutdown {
		t.Fatalf("shutdown before exit should exit cleanly")
	}
}

func TestLSPServerInvalidContentLengthIsFatal(t *testing.T) {
	// Broken framing cannot be resynced: Serve fails instead of replying.
	var out bytes.Buffer
	srv := NewServer(strings.NewReader("Content-Length: banana\r\n\r\n"), &out)
	exitWithoutShutdown, err := srv.Serve()
	if err == nil || !strings.Contains(err.Error(), "invalid Content-Length") {
		t.Fatalf("expected fatal framing error, got %v", err)
	}
	if exitWithoutShutdown {
		t.Fatalf("framing error is not an exit")
	}
	if out.Len() != 0 {
		t.Fatalf("expected no reply, got %q", out.String())
	}
}

// TestLSPServerDeferKeywordCompletionAndFormatting (#348): completing the
// `defer` keyword and formatting a defer statement through the server.
func TestLSPServerRecordWithAnswersInsideTheParens(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()

	client := newTestClient(t, inW, outR)
	client.request("initialize", map[string]any{"capabilities": map[string]any{}})
	_ = client.read()
	client.notify("initialized", map[string]any{})

	dir := t.TempDir()
	uri := pathToURI(filepath.Join(dir, "main.zhex"))
	source := "type Land = record\n    phase: String\n    moves: Int = 0\nlet at = Land(phase: \"plan\")\nlet next = at.with(phase: \"push\")\nprint(next.phase)\n"
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: uri, LanguageID: "zhex", Version: 1, Text: source},
	})
	notif := client.read()
	if notif.Method != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %q", notif.Method)
	}
	var diagParams publishDiagnosticsParams
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if len(diagParams.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics for the record update, got %+v", diagParams.Diagnostics)
	}

	// Completion just inside the parentheses answers, and hovering the
	// receiver still names its binding type.
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: uri},
		Position:     lspPosition{Line: 4, Character: 19},
	})
	resp := client.read()
	var items []lspCompletionItem
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal completions: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("completion inside the update's parentheses answered nothing")
	}
	client.request("textDocument/hover", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: uri},
		Position:     lspPosition{Line: 4, Character: 12},
	})
	resp = client.read()
	var hover lspHover
	if err := json.Unmarshal(resp.Result, &hover); err != nil {
		t.Fatalf("unmarshal hover: %v", err)
	}
	if !strings.Contains(hover.Contents.Value, "Land") {
		t.Fatalf("unexpected hover: %+v", hover)
	}

	client.request("shutdown", nil)
	_ = client.read()
	client.notify("exit", nil)
	_ = inW.Close()
	res := <-done
	if res.err != nil {
		t.Fatalf("Serve returned error: %v", res.err)
	}
}

func TestLSPServerDeferKeywordCompletionAndFormatting(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()

	client := newTestClient(t, inW, outR)
	client.request("initialize", map[string]any{"capabilities": map[string]any{}})
	_ = client.read()
	client.notify("initialized", map[string]any{})

	dir := t.TempDir()
	uri := pathToURI(filepath.Join(dir, "main.zhex"))
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: uri, LanguageID: "zhex", Version: 1, Text: "de\n"},
	})
	_ = client.read() // publishDiagnostics for the incomplete line
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: uri},
		Position:     lspPosition{Line: 0, Character: 2},
	})
	resp := client.read()
	var items []lspCompletionItem
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal completions: %v", err)
	}
	found := false
	for _, it := range items {
		if it.Label == "defer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected 'defer' in keyword completions, got %+v", items)
	}

	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: uri},
		ContentChanges: []contentChangeEvent{{Text: "word work(f: File) -> Unit\n    defer file.close( f )\n    print(1)\n"}},
	})
	_ = client.read()
	client.request("textDocument/formatting", documentFormattingParams{
		TextDocument: textDocumentIdentifier{URI: uri},
	})
	resp = client.read()
	var edits []lspTextEdit
	if err := json.Unmarshal(resp.Result, &edits); err != nil {
		t.Fatalf("unmarshal formatting: %v", err)
	}
	if len(edits) != 1 || edits[0].NewText != "word work(f: File) -> Unit\n    defer file.close(f)\n    print(1)\n" {
		t.Fatalf("unexpected formatting edits: %+v", edits)
	}

	client.request("shutdown", nil)
	_ = client.read()
	client.notify("exit", nil)
	_ = inW.Close()
	res := <-done
	if res.err != nil {
		t.Fatalf("Serve returned error: %v", res.err)
	}
}

func TestLSPServerStdModule(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()

	client := newTestClient(t, inW, outR)
	client.request("initialize", map[string]any{"capabilities": map[string]any{}})
	resp := client.read()
	if resp.Error != nil {
		t.Fatalf("initialize error: %+v", resp.Error)
	}
	client.notify("initialized", map[string]any{})

	dir := t.TempDir()
	mainURI := pathToURI(filepath.Join(dir, "main.zhex"))
	source := "use std/math\nprint(int.to-string(math.min(1, 2)))\n"
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: mainURI, LanguageID: "zhex", Version: 1, Text: source},
	})
	notif := client.read()
	if notif.Method != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %q", notif.Method)
	}
	var diagParams publishDiagnosticsParams
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if len(diagParams.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics for use std/math, got %+v", diagParams.Diagnostics)
	}

	// Hover on math.min.
	client.request("textDocument/hover", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 1, Character: 26},
	})
	resp = client.read()
	var hover lspHover
	if err := json.Unmarshal(resp.Result, &hover); err != nil {
		t.Fatalf("unmarshal hover: %v", err)
	}
	if !strings.Contains(hover.Contents.Value, "word math.min(left: Int, right: Int) -> Int") {
		t.Fatalf("unexpected hover: %+v", hover)
	}

	// Definition on math.min points into std/math.zhex line 11 (0-based 10).
	client.request("textDocument/definition", textDocumentPositionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 1, Character: 26},
	})
	resp = client.read()
	var loc lspLocation
	if err := json.Unmarshal(resp.Result, &loc); err != nil {
		t.Fatalf("unmarshal definition: %v", err)
	}
	if !strings.HasSuffix(loc.URI, "/std/math.zhex") || loc.Range.Start.Line != 10 || loc.Range.Start.Character != 5 {
		t.Fatalf("unexpected std definition: %+v", loc)
	}
	defPath := uriToPath(loc.URI)
	defBytes, err := os.ReadFile(defPath)
	if err != nil || !strings.Contains(string(defBytes), "word min(") {
		t.Fatalf("std definition URI %q did not resolve to readable embedded std/math.zhex: err=%v", loc.URI, err)
	}

	// Completion at math.
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: "use std/math\nmath.\n"}},
	})
	_ = client.read()
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 1, Character: 5},
	})
	resp = client.read()
	var items []lspCompletionItem
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal completions: %v", err)
	}
	hasMin := false
	for _, it := range items {
		if it.Label == "min" {
			hasMin = true
		}
	}
	if !hasMin {
		t.Fatalf("math. completions missing min: %+v", items)
	}

	// Completion at use std/ offers shipped standard modules with a text edit
	// replacing the whole std/ prefix so clients with word boundaries that
	// exclude / do not produce use std/std/math.
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: "use std/"}},
	})
	_ = client.read()
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 0, Character: 8},
	})
	resp = client.read()
	items = nil
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal std completions: %v", err)
	}
	stdDetails := map[string]string{}
	for i := range items {
		stdDetails[items[i].Label] = items[i].Detail
	}
	for _, name := range []string{"std/acp", "std/http", "std/jsonrpc", "std/math", "std/mcp", "std/oauth", "std/process", "std/sse"} {
		if stdDetails[name] != "standard module" {
			t.Fatalf("std/ completions = %+v, want %s present with Detail standard module", items, name)
		}
	}
	var httpItem *lspCompletionItem
	for i := range items {
		if items[i].Label == "std/http" {
			httpItem = &items[i]
		}
	}
	if httpItem.TextEdit == nil || httpItem.TextEdit.NewText != "std/http" ||
		httpItem.TextEdit.Range.Start != (lspPosition{Line: 0, Character: 4}) ||
		httpItem.TextEdit.Range.End != (lspPosition{Line: 0, Character: 8}) {
		t.Fatalf("std/ completion text edit = %+v, want range 4..8 newText std/http", httpItem.TextEdit)
	}
	var mathItem *lspCompletionItem
	for i := range items {
		if items[i].Label == "std/math" {
			mathItem = &items[i]
		}
	}
	if mathItem.TextEdit == nil || mathItem.TextEdit.NewText != "std/math" ||
		mathItem.TextEdit.Range.Start != (lspPosition{Line: 0, Character: 4}) ||
		mathItem.TextEdit.Range.End != (lspPosition{Line: 0, Character: 8}) {
		t.Fatalf("std/ completion text edit = %+v, want range 4..8 newText std/math", mathItem.TextEdit)
	}

	// Partial use std/ma replaces only the typed prefix.
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: "use std/ma"}},
	})
	_ = client.read()
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 0, Character: 10},
	})
	resp = client.read()
	items = nil
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal partial std completions: %v", err)
	}
	if len(items) != 1 || items[0].Label != "std/math" || items[0].TextEdit == nil ||
		items[0].TextEdit.NewText != "std/math" ||
		items[0].TextEdit.Range.Start != (lspPosition{Line: 0, Character: 4}) ||
		items[0].TextEdit.Range.End != (lspPosition{Line: 0, Character: 10}) {
		t.Fatalf("std/ma completions = %+v, want text edit 4..10", items)
	}

	// Missing std module publishes use-missing with a learn URL.
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: "use std/mathx\nprint(1)\n"}},
	})
	notif = client.read()
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal missing diagnostics: %v", err)
	}
	if len(diagParams.Diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic for missing std module, got %+v", diagParams.Diagnostics)
	}
	d := diagParams.Diagnostics[0]
	if d.Code != "use-missing" || d.CodeDescription == nil || !strings.Contains(d.CodeDescription.Href, "#use-missing") {
		t.Fatalf("unexpected missing diagnostic: %+v", d)
	}

	// Formatting canonicalizes use std / math.
	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: "use std / math\nprint(1)\n"}},
	})
	_ = client.read()
	client.request("textDocument/formatting", documentFormattingParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
	})
	resp = client.read()
	var edits []lspTextEdit
	if err := json.Unmarshal(resp.Result, &edits); err != nil {
		t.Fatalf("unmarshal formatting: %v", err)
	}
	if len(edits) != 1 || edits[0].NewText != "use std/math\nprint(1)\n" {
		t.Fatalf("unexpected formatting edits: %+v", edits)
	}

	client.request("shutdown", nil)
	resp = client.read()
	if resp.Error != nil || string(resp.Result) != "null" {
		t.Fatalf("unexpected shutdown response: %+v", resp)
	}
	client.notify("exit", nil)
	_ = inW.Close()
	res := <-done
	if res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("Serve result: %+v", res)
	}
}

func TestFindUseLineStdAndMissing(t *testing.T) {
	if got := findUseLine("use std/math\nprint(1)\n", "std/math"); got != 0 {
		t.Fatalf("std use line = %d, want 0", got)
	}
	if got := findUseLine("print(1)\nuse std / math\n", "std/math"); got != 1 {
		t.Fatalf("spaced std use line = %d, want 1", got)
	}
	if got := findUseLine("use math\nprint(1)\n", "math"); got != 0 {
		t.Fatalf("sibling use line = %d, want 0", got)
	}
	if got := findUseLine("use math\n", "std/math"); got != -1 {
		t.Fatalf("absent std use line = %d, want -1", got)
	}
	if got := findUseLine("print(1)\n", "math"); got != -1 {
		t.Fatalf("absent use line = %d, want -1", got)
	}
	if got := useModuleName("std/math.zhex"); got != "std/math" {
		t.Fatalf("useModuleName(std/math.zhex) = %q, want std/math", got)
	}
	if got := useModuleName("/proj/math.zhex"); got != "math" {
		t.Fatalf("useModuleName(/proj/math.zhex) = %q, want math", got)
	}
}

func TestLSPCompletionDoesNotHijackStdOrDivisionOutsideUse(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	srv := NewServer(inR, outW)
	done := make(chan serveResult, 1)
	go func() {
		exitWithoutShutdown, err := srv.Serve()
		done <- serveResult{exitWithoutShutdown, err}
		_ = outW.Close()
	}()
	client := newTestClient(t, inW, outR)
	client.request("initialize", map[string]any{"processId": nil, "rootUri": nil, "capabilities": map[string]any{}})
	_ = client.read()
	client.notify("initialized", map[string]any{})

	dir := t.TempDir()
	mainURI := pathToURI(filepath.Join(dir, "main.zhex"))
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: mainURI, LanguageID: "zhex", Version: 1, Text: "use std/math\nlet stdout = 1\nlet x = std\nlet y = 10/ma\n"},
	})
	_ = client.read()

	// Expression "std" completes stdout without stdEdit or std/math.
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 2, Character: 11},
	})
	resp := client.read()
	var items []lspCompletionItem
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal std expr completions: %v", err)
	}
	hasStdout := false
	for _, it := range items {
		if it.Label == "stdout" {
			hasStdout = true
		}
		if it.Label == "std/math" || it.TextEdit != nil {
			t.Fatalf("unexpected std completion outside use line: %+v", it)
		}
	}
	if !hasStdout {
		t.Fatalf("expression std completions missing stdout: %+v", items)
	}

	// Division "10/ma" completes "math" (slash is not an identifier char outside use).
	client.request("textDocument/completion", completionParams{
		TextDocument: textDocumentIdentifier{URI: mainURI},
		Position:     lspPosition{Line: 3, Character: 13},
	})
	resp = client.read()
	items = nil
	if err := json.Unmarshal(resp.Result, &items); err != nil {
		t.Fatalf("unmarshal division completions: %v", err)
	}
	hasMath := false
	for _, it := range items {
		if it.Label == "math" {
			hasMath = true
		}
	}
	if !hasMath {
		t.Fatalf("division 10/ma completions missing math: %+v", items)
	}

	client.request("shutdown", nil)
	_ = client.read()
	client.notify("exit", nil)
	_ = inW.Close()
	if res := <-done; res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("Serve result: %+v", res)
	}
}
