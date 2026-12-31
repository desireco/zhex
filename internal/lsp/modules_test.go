package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLSPSubfolderDiagnosticTargetsUseLine(t *testing.T) {
	dir := t.TempDir()
	uiDir := filepath.Join(dir, "ui")
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	screenPath := filepath.Join(uiDir, "screen.zhex")
	mainPath := filepath.Join(dir, "main.zhex")
	if err := os.WriteFile(screenPath, []byte("word broken() -> Int\n    \"not-an-int\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSrc := "# header\nuse ui/screen\nprint(screen.broken())\n"
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan serveResult, 1)
	go func() {
		exitCode, err := NewServer(inR, outW).Serve()
		_ = outW.Close()
		done <- serveResult{exitWithoutShutdown: exitCode, err: err}
	}()
	c := newTestClient(t, inW, outR)
	c.request("initialize", map[string]any{})
	_ = c.read()
	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":        pathToURI(mainPath),
			"languageId": "zhex",
			"version":    1,
			"text":       mainSrc,
		},
	})
	pub := c.read()
	var params publishDiagnosticsParams
	if err := json.Unmarshal(pub.Params, &params); err != nil {
		t.Fatal(err)
	}
	if len(params.Diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %+v", params.Diagnostics)
	}
	if got := params.Diagnostics[0].Range.Start.Line; got != 1 {
		t.Fatalf("diagnostic line = %d, want 1 (the `use ui/screen` line); diag=%+v", got, params.Diagnostics[0])
	}
	c.request("shutdown", nil)
	_ = c.read()
	c.notify("exit", nil)
	_ = inW.Close()
	if res := <-done; res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("server exit: %+v", res)
	}
}

func TestLSPResolvesProjectRootAndRefreshesOpenImporters(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "zhex.mod"), []byte("module github.com/test/app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(dir, "src")
	appDir := filepath.Join(dir, "app")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	utilPath := filepath.Join(srcDir, "util.zhex")
	mainPath := filepath.Join(appDir, "main.zhex")
	utilSrc := "word greet(name: String) -> String\n    \"hi \" + name\n"
	mainSrc := "use util\nprint(util.greet(\"ada\"))\n"
	if err := os.WriteFile(utilPath, []byte(utilSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan serveResult, 1)
	go func() {
		exitCode, err := NewServer(inR, outW).Serve()
		_ = outW.Close()
		done <- serveResult{exitWithoutShutdown: exitCode, err: err}
	}()
	c := newTestClient(t, inW, outR)
	c.request("initialize", map[string]any{})
	_ = c.read()

	// Opening main resolves src/util.zhex via zhex.mod with no diagnostics.
	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(mainPath), "languageId": "zhex", "version": 1, "text": mainSrc},
	})
	pub := c.read()
	var mainParams publishDiagnosticsParams
	if err := json.Unmarshal(pub.Params, &mainParams); err != nil {
		t.Fatal(err)
	}
	if len(mainParams.Diagnostics) != 0 {
		t.Fatalf("expected clean initial diagnostics for main, got %+v", mainParams.Diagnostics)
	}

	// Open util, then change greet's parameter type in memory -> main must refresh with an error.
	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(utilPath), "languageId": "zhex", "version": 1, "text": utilSrc},
	})
	_ = c.read() // util diagnostics

	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": pathToURI(utilPath), "version": 2},
		"contentChanges": []map[string]any{{"text": "word greet(name: Int) -> Int\n    name + 1\n"}},
	})
	// Read util's publishDiagnostics, then main's refreshed publishDiagnostics.
	var sawMainError bool
	for i := 0; i < 2; i++ {
		msg := c.read()
		var p publishDiagnosticsParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			t.Fatal(err)
		}
		if p.URI == pathToURI(mainPath) && len(p.Diagnostics) > 0 {
			sawMainError = true
		}
	}
	if !sawMainError {
		t.Fatal("expected editing open dependency util.zhex to republish diagnostics with error on main.zhex")
	}

	c.request("shutdown", nil)
	_ = c.read()
	c.notify("exit", nil)
	_ = inW.Close()
	if res := <-done; res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("server exit: %+v", res)
	}
}

func TestLSPRejectsOversizedContentLength(t *testing.T) {
	raw := fmt.Sprintf("Content-Length: %d\r\n\r\n{}", maxMessageSize+1)
	s := NewServer(strings.NewReader(raw), &bytes.Buffer{})
	if _, err := s.readMessage(); err == nil || !strings.Contains(err.Error(), "invalid Content-Length") {
		t.Fatalf("expected oversized Content-Length error, got %v", err)
	}
}

func TestFindUseLineAcceptsTab(t *testing.T) {
	src := "# comment\nuse\tui/screen\nprint(screen.x)\n"
	if got := findUseLine(src, "ui/screen"); got != 1 {
		t.Fatalf("findUseLine with tab = %d, want 1", got)
	}
	if got := findUseLine("useful helper\n", "helper"); got != -1 {
		t.Fatalf("findUseLine falsely matched `useful`: %d", got)
	}
}

func TestLSPRepublishesTransitivelyThroughClosedModule(t *testing.T) {
	dir := t.TempDir()
	leafPath := filepath.Join(dir, "leaf.zhex")
	midPath := filepath.Join(dir, "mid.zhex")
	mainPath := filepath.Join(dir, "main.zhex")
	leafSrc := "word value(s: String) -> String\n    s\n"
	midSrc := "use leaf\nword wrap(s: String) -> String\n    leaf.value(s)\n"
	mainSrc := "use mid\nprint(mid.wrap(\"ok\"))\n"
	for path, body := range map[string]string{
		leafPath: leafSrc,
		midPath:  midSrc,
		mainPath: mainSrc,
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan serveResult, 1)
	go func() {
		exitCode, err := NewServer(inR, outW).Serve()
		_ = outW.Close()
		done <- serveResult{exitWithoutShutdown: exitCode, err: err}
	}()
	c := newTestClient(t, inW, outR)
	c.request("initialize", map[string]any{})
	_ = c.read()

	// Open main and leaf, leaving mid closed on disk.
	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(mainPath), "languageId": "zhex", "version": 1, "text": mainSrc},
	})
	_ = c.read()
	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(leafPath), "languageId": "zhex", "version": 1, "text": leafSrc},
	})
	_ = c.read()

	// Change leaf's parameter type in memory; main must republish with an error
	// even though mid is not open.
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": pathToURI(leafPath), "version": 2},
		"contentChanges": []map[string]any{{"text": "word value(s: Int) -> Int\n    s\n"}},
	})
	var sawMainError bool
	for i := 0; i < 2; i++ {
		msg := c.read()
		var p publishDiagnosticsParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			t.Fatal(err)
		}
		if p.URI == pathToURI(mainPath) && len(p.Diagnostics) > 0 {
			sawMainError = true
		}
	}
	if !sawMainError {
		t.Fatal("expected editing leaf.zhex to republish main.zhex through closed mid.zhex")
	}

	c.request("shutdown", nil)
	_ = c.read()
	c.notify("exit", nil)
	_ = inW.Close()
	if res := <-done; res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("server exit: %+v", res)
	}
}

func TestStdDefinitionPathWritesFile(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	target := stdDefinitionPath("std/math.zhex", "word min(a: Int, b: Int) -> Int\n    a\n")
	if !filepath.IsAbs(target) {
		t.Fatalf("expected materialized absolute path, got %q", target)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read materialized file %q: %v", target, err)
	}
	if !strings.Contains(string(data), "word min") {
		t.Fatalf("unexpected content in %q: %q", target, string(data))
	}
}
