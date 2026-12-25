package lsp

import (
	"encoding/json"
	"io"
	"path/filepath"
	"testing"
)

// A text block that is not finished yet publishes its unterminated diagnostic
// at the opening marks, and the server stays live: completing the block clears
// the diagnostics.
func TestLSPServerTextBlockWhileUnfinished(t *testing.T) {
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
	client.notify("textDocument/didOpen", didOpenParams{
		TextDocument: textDocumentItem{URI: mainURI, LanguageID: "zhex", Version: 1, Text: "let x = \"\"\"\nfirst\n"},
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
	if d.Code != "unterminated-text-block" || d.Range.Start.Line != 0 || d.Range.Start.Character != 8 {
		t.Fatalf("unexpected diagnostic: %+v", d)
	}

	client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: mainURI},
		ContentChanges: []contentChangeEvent{{Text: "let x = \"\"\"\nfirst\n\"\"\"\nprint(x)\n"}},
	})
	notif = client.read()
	if notif.Method != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %q", notif.Method)
	}
	if err := json.Unmarshal(notif.Params, &diagParams); err != nil {
		t.Fatalf("unmarshal diagnostics: %v", err)
	}
	if len(diagParams.Diagnostics) != 0 {
		t.Fatalf("completed block still reports %+v", diagParams.Diagnostics)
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
