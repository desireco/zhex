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
	"time"

	"zhex/internal/pkgmod"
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

func TestLSPPersistsPkgSessionUntilDidSave(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	t.Setenv("ZHEX_MOD_CACHE", cache)

	// Install a fake cached package directly in cache.
	pkgDir := pkgmod.PackageDir(cache, "github.com/test/zhex-lib", "v0.1.0")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkgFile := filepath.Join(pkgDir, "lib.zhex")
	if err := os.WriteFile(pkgFile, []byte("word val() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := pkgmod.HashDir(pkgDir)
	if err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := pkgmod.Save(appDir, &pkgmod.Manifest{
		Module: "github.com/test/app",
		Uses:   []pkgmod.Dependency{{Name: "lib", Source: "github.com/test/zhex-lib", Version: "v0.1.0", Hash: hash}},
	}); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(appDir, "main.zhex")
	mainSrc := "use lib\nprint(lib.val())\n"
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
		"textDocument": map[string]any{"uri": pathToURI(mainPath), "languageId": "zhex", "version": 1, "text": mainSrc},
	})
	var p1 publishDiagnosticsParams
	if err := json.Unmarshal(c.read().Params, &p1); err != nil {
		t.Fatal(err)
	}
	if len(p1.Diagnostics) != 0 {
		t.Fatalf("expected clean initial diagnostics, got %+v", p1.Diagnostics)
	}

	// Tamper with package on disk without saving: cached hash must stay trusted on didChange.
	if err := os.WriteFile(pkgFile, []byte("word val() -> Int\n    9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": pathToURI(mainPath), "version": 2},
		"contentChanges": []map[string]any{{"text": "use lib\nprint(lib.val() + 1)\n"}},
	})
	var p2 publishDiagnosticsParams
	if err := json.Unmarshal(c.read().Params, &p2); err != nil {
		t.Fatal(err)
	}
	if len(p2.Diagnostics) != 0 {
		t.Fatalf("expected didChange to reuse verified hash cache, got %+v", p2.Diagnostics)
	}

	// didSave on a regular .zhex file keeps pkgSession's verified hash cache.
	c.notify("textDocument/didSave", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(mainPath)},
	})
	var p3 publishDiagnosticsParams
	if err := json.Unmarshal(c.read().Params, &p3); err != nil {
		t.Fatal(err)
	}
	if len(p3.Diagnostics) != 0 {
		t.Fatalf("expected non-zhex.mod didSave to preserve verified hash cache, got %+v", p3.Diagnostics)
	}

	// didSave on zhex.mod invalidates pkgSession -> tampered package is caught with hash mismatch.
	modPath := filepath.Join(appDir, "zhex.mod")
	c.notify("textDocument/didSave", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(modPath)},
	})
	// Re-analyzing main now catches the tampered package.
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": pathToURI(mainPath), "version": 3},
		"contentChanges": []map[string]any{{"text": "use lib\nprint(lib.val() + 2)\n"}},
	})
	var p4 publishDiagnosticsParams
	if err := json.Unmarshal(c.read().Params, &p4); err != nil {
		t.Fatal(err)
	}
	if len(p4.Diagnostics) != 1 || !strings.Contains(p4.Diagnostics[0].Message, "hash mismatch") {
		t.Fatalf("expected hash mismatch after zhex.mod didSave invalidation, got %+v", p4.Diagnostics)
	}

	c.request("shutdown", nil)
	_ = c.read()
	c.notify("exit", nil)
	_ = inW.Close()
	if res := <-done; res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("server exit: %+v", res)
	}
}

func TestLSPDidSaveSelectiveDiskUsesAndIncrementalDocByPath(t *testing.T) {
	dir := t.TempDir()
	pathA := filepath.Join(dir, "a.zhex")
	pathB := filepath.Join(dir, "b.zhex")
	if err := os.WriteFile(pathA, []byte("use b\nword f() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, []byte("word g() -> Int\n    2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	uriA := pathToURI(pathA)
	uriB := pathToURI(pathB)

	var out bytes.Buffer
	s := NewServer(strings.NewReader(""), &out)
	if _, ok := s.diskUseTargets(pathA); !ok {
		t.Fatal("expected diskUseTargets(a) ok")
	}
	if _, ok := s.diskUseTargets(pathB); !ok {
		t.Fatal("expected diskUseTargets(b) ok")
	}

	// didOpen populates docByPath.
	openParams, _ := json.Marshal(didOpenParams{
		TextDocument: textDocumentItem{URI: uriA, LanguageID: "zhex", Version: 1, Text: "use b\n"},
	})
	if _, err := s.dispatch(&rpcMessage{Method: "textDocument/didOpen", Params: openParams}); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.openDoc(pathA); !ok || got != "use b\n" {
		t.Fatalf("openDoc(a) after didOpen = (%q, %v), want (\"use b\\n\", true)", got, ok)
	}

	// didChange updates docByPath.
	chgParams, _ := json.Marshal(didChangeParams{
		TextDocument:   textDocumentIdentifier{URI: uriA},
		ContentChanges: []contentChangeEvent{{Text: "let x = 1\n"}},
	})
	if _, err := s.dispatch(&rpcMessage{Method: "textDocument/didChange", Params: chgParams}); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.openDoc(pathA); !ok || got != "let x = 1\n" {
		t.Fatalf("openDoc(a) after didChange = (%q, %v), want (\"let x = 1\\n\", true)", got, ok)
	}

	// didSave on a.zhex evicts only a.zhex from diskUses, preserving b.zhex.
	saveParams, _ := json.Marshal(didSaveParams{TextDocument: textDocumentIdentifier{URI: uriA}})
	if _, err := s.dispatch(&rpcMessage{Method: "textDocument/didSave", Params: saveParams}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.diskUses[filepath.Clean(pathA)]; ok {
		t.Fatal("expected saved file a.zhex to be evicted from diskUses")
	}
	if _, ok := s.diskUses[filepath.Clean(pathB)]; !ok {
		t.Fatal("expected unsaved file b.zhex to stay cached in diskUses")
	}

	// didClose removes a.zhex from docByPath (and keeps uriB unaffected).
	openB, _ := json.Marshal(didOpenParams{
		TextDocument: textDocumentItem{URI: uriB, LanguageID: "zhex", Version: 1, Text: "let y = 2\n"},
	})
	if _, err := s.dispatch(&rpcMessage{Method: "textDocument/didOpen", Params: openB}); err != nil {
		t.Fatal(err)
	}
	closeA, _ := json.Marshal(didCloseParams{TextDocument: textDocumentIdentifier{URI: uriA}})
	if _, err := s.dispatch(&rpcMessage{Method: "textDocument/didClose", Params: closeA}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.openDoc(pathA); ok {
		t.Fatal("expected closed file a.zhex to be removed from docByPath")
	}
	if got, ok := s.openDoc(pathB); !ok || got != "let y = 2\n" {
		t.Fatalf("openDoc(b) after closing a = (%q, %v), want (\"let y = 2\\n\", true)", got, ok)
	}
}

func TestLSPDiskUsesCacheKeyedByMtimeAndSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mid.zhex")
	if err := os.WriteFile(path, []byte("use a\nword f() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewServer(strings.NewReader(""), &bytes.Buffer{})
	uses1, ok := s.diskUseTargets(path)
	if !ok || len(uses1) != 1 || uses1[0] != "a" {
		t.Fatalf("first diskUseTargets = (%v, %v), want ([a], true)", uses1, ok)
	}
	// Overwrite with different size (and advance mtime explicitly for coarse FS clocks).
	if err := os.WriteFile(path, []byte("use b\nuse c\nword f() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, future, future)
	uses2, ok := s.diskUseTargets(path)
	if !ok || len(uses2) != 2 || uses2[0] != "b" || uses2[1] != "c" {
		t.Fatalf("updated diskUseTargets = (%v, %v), want ([b c], true)", uses2, ok)
	}
	// Delete file -> entry evicted.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.diskUseTargets(path); ok {
		t.Fatal("expected deleted file to return ok=false")
	}
	if _, exists := s.diskUses[path]; exists {
		t.Fatal("expected deleted file to be evicted from diskUses cache")
	}
}

func TestLSPDebounceCoalescesRapidDidChangeAndFlushesOnHover(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.zhex")
	leafPath := filepath.Join(dir, "leaf.zhex")
	leafSrc := "word greet(s: String) -> String\n    \"hi \" + s\n"
	mainSrc := "use leaf\nprint(leaf.greet(\"a\"))\n"
	if err := os.WriteFile(leafPath, []byte(leafSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan serveResult, 1)
	go func() {
		srv := NewServer(inR, outW)
		srv.SetDebounceDelay(40 * time.Millisecond)
		exitCode, err := srv.Serve()
		_ = outW.Close()
		done <- serveResult{exitWithoutShutdown: exitCode, err: err}
	}()
	c := newTestClient(t, inW, outR)
	c.request("initialize", map[string]any{})
	_ = c.read()

	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(mainPath), "languageId": "zhex", "version": 1, "text": mainSrc},
	})
	_ = c.read()

	// Fire 5 rapid didChange bursts; only the final valid state should publish.
	for i := 1; i <= 4; i++ {
		c.notify("textDocument/didChange", map[string]any{
			"textDocument":   map[string]any{"uri": pathToURI(mainPath), "version": i + 1},
			"contentChanges": []map[string]any{{"text": fmt.Sprintf("print(missing_%d)\n", i)}},
		})
	}
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": pathToURI(mainPath), "version": 6},
		"contentChanges": []map[string]any{{"text": "let answer = 42\nprint(answer)\n"}},
	})
	var pub publishDiagnosticsParams
	if err := json.Unmarshal(c.read().Params, &pub); err != nil {
		t.Fatal(err)
	}
	if pub.URI != pathToURI(mainPath) || len(pub.Diagnostics) != 0 {
		t.Fatalf("expected single coalesced clean publishDiagnostics for final text, got %+v", pub)
	}

	// Send didChange with new binding and immediately request hover -> flushes before hover.
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": pathToURI(mainPath), "version": 7},
		"contentChanges": []map[string]any{{"text": "let total = 7\nprint(total)\n"}},
	})
	c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(mainPath)},
		"position":     map[string]any{"line": 1, "character": 7},
	})
	// Flush publishes diagnostics before responding to hover.
	var sawDiag, sawHover bool
	for i := 0; i < 2; i++ {
		msg := c.read()
		switch msg.Method {
		case "textDocument/publishDiagnostics":
			sawDiag = true
		default:
			var h lspHover
			if err := json.Unmarshal(msg.Result, &h); err == nil && strings.Contains(h.Contents.Value, "Int") {
				sawHover = true
			}
		}
	}
	if !sawDiag || !sawHover {
		t.Fatalf("expected flushed diagnostics and hover for Int, sawDiag=%v sawHover=%v", sawDiag, sawHover)
	}

	c.request("shutdown", nil)
	_ = c.read()
	c.notify("exit", nil)
	_ = inW.Close()
	if res := <-done; res.err != nil || res.exitWithoutShutdown {
		t.Fatalf("server exit: %+v", res)
	}
}
