package lsp

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestLSPServerUnreadNameWarning(t *testing.T) {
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
	src := "word main()\n    let names = [\"a\"]\n    let count = list.length(names)\n    print(names[0])\n"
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
	if d.Code != "unread-name" || d.Severity != 2 || len(d.Tags) != 1 || d.Tags[0] != 1 {
		t.Fatalf("unexpected diagnostic: %+v", d)
	}
	if !strings.HasPrefix(d.Message, "count is never read\nHint: remove it, or begin its name with _ to keep it") {
		t.Fatalf("unexpected message: %q", d.Message)
	}
	if d.Range.Start.Line != 2 || d.Range.Start.Character != 8 || d.Range.End.Character != 13 {
		t.Fatalf("unexpected range: %+v", d.Range)
	}
	if d.CodeDescription == nil || !strings.Contains(d.CodeDescription.Href, "#unread-name") {
		t.Fatalf("missing code description: %+v", d.CodeDescription)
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
