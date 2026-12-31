package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"zhex/internal/lang"
	"zhex/internal/pkgmod"
)

// maxMessageSize caps incoming JSON-RPC Content-Length frames so a malformed
// header cannot trigger an unbounded allocation.
const maxMessageSize = 64 << 20 // 64 MiB

type diskUsesEntry struct {
	modTime time.Time
	size    int64
	uses    []string
}

// Server implements a Language Server Protocol (LSP) server for Zhex over a
// JSON-RPC 2.0 Content-Length framed byte stream (typically stdin/stdout).
type Server struct {
	in             *bufio.Reader
	out            io.Writer
	docs           map[string]string         // uri -> current source text
	docByPath      map[string]string         // clean path -> current source text
	infos          map[string]*lang.FileInfo // uri -> latest inspected file info
	pkgSession     *pkgmod.Session           // persisted root, manifest, and verified hash cache
	diskUses       map[string]diskUsesEntry  // clean path -> cached parsed use targets keyed by mtime/size
	debounceDelay  time.Duration             // 0 = synchronous (default for tests)
	pendingChanges map[string]bool           // uris awaiting debounced analysis
	shutdown       bool
}

// NewServer constructs an LSP server reading from in and writing to out.
func NewServer(in io.Reader, out io.Writer) *Server {
	return &Server{
		in:             bufio.NewReader(in),
		out:            out,
		docs:           make(map[string]string),
		docByPath:      make(map[string]string),
		infos:          make(map[string]*lang.FileInfo),
		pkgSession:     pkgmod.NewSession(),
		diskUses:       make(map[string]diskUsesEntry),
		pendingChanges: make(map[string]bool),
	}
}

// SetDebounceDelay configures how long rapid textDocument/didChange bursts are
// coalesced before re-analyzing documents. A delay of 0 (the default) analyzes
// each notification synchronously.
func (s *Server) SetDebounceDelay(d time.Duration) {
	if d < 0 {
		d = 0
	}
	s.debounceDelay = d
}

// Serve runs the JSON-RPC message loop until the client sends exit or the
// input stream reaches EOF. It reports whether the client sent exit without
// a prior shutdown, which the LSP specification turns into exit status 1.
func (s *Server) Serve() (exitWithoutShutdown bool, err error) {
	if s.debounceDelay > 0 {
		return s.serveDebounced()
	}
	for {
		payload, err := s.readMessage()
		if err != nil {
			if err == io.EOF {
				return false, nil
			}
			return false, err
		}
		var msg rpcMessage
		if err := json.Unmarshal(payload, &msg); err != nil {
			if err := s.sendError(nil, -32700, "parse error: "+err.Error()); err != nil {
				return false, err
			}
			continue
		}
		stop, err := s.dispatch(&msg)
		if err != nil {
			return false, err
		}
		if stop {
			return !s.shutdown, nil
		}
	}
}

func (s *Server) serveDebounced() (exitWithoutShutdown bool, err error) {
	type readResult struct {
		payload []byte
		err     error
	}
	msgs := make(chan readResult)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			payload, err := s.readMessage()
			select {
			case msgs <- readResult{payload: payload, err: err}:
			case <-done:
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer == nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timerC = nil
	}
	resetTimer := func() {
		if timer == nil {
			timer = time.NewTimer(s.debounceDelay)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(s.debounceDelay)
		}
		timerC = timer.C
	}
	defer stopTimer()

	for {
		select {
		case <-timerC:
			timerC = nil
			if err := s.flushPendingChanges(); err != nil {
				return false, err
			}
		case res := <-msgs:
			if res.err != nil {
				if res.err == io.EOF {
					return false, nil
				}
				return false, res.err
			}
			var msg rpcMessage
			if err := json.Unmarshal(res.payload, &msg); err != nil {
				if err := s.sendError(nil, -32700, "parse error: "+err.Error()); err != nil {
					return false, err
				}
				continue
			}
			switch msg.Method {
			case "textDocument/didChange":
				var p didChangeParams
				if err := json.Unmarshal(msg.Params, &p); err == nil {
					if len(p.ContentChanges) > 0 {
						s.setDoc(p.TextDocument.URI, p.ContentChanges[len(p.ContentChanges)-1].Text)
						delete(s.infos, p.TextDocument.URI)
					}
					s.pendingChanges[p.TextDocument.URI] = true
					resetTimer()
				}
				continue
			case "textDocument/didOpen":
				var p didOpenParams
				if err := json.Unmarshal(msg.Params, &p); err == nil {
					delete(s.pendingChanges, p.TextDocument.URI)
				}
			case "textDocument/didSave":
				var p didSaveParams
				if err := json.Unmarshal(msg.Params, &p); err == nil {
					delete(s.pendingChanges, p.TextDocument.URI)
					if len(s.pendingChanges) == 0 {
						stopTimer()
					}
				}
			case "textDocument/didClose":
				var p didCloseParams
				if err := json.Unmarshal(msg.Params, &p); err == nil {
					delete(s.pendingChanges, p.TextDocument.URI)
					if len(s.pendingChanges) == 0 {
						stopTimer()
					}
				}
			case "textDocument/hover", "textDocument/definition", "textDocument/documentSymbol", "textDocument/completion":
				stopTimer()
				if err := s.flushPendingChanges(); err != nil {
					return false, err
				}
			case "shutdown", "exit":
				stopTimer()
				clear(s.pendingChanges)
			}
			stop, err := s.dispatch(&msg)
			if err != nil {
				return false, err
			}
			if stop {
				return !s.shutdown, nil
			}
		}
	}
}

func (s *Server) flushPendingChanges() error {
	if len(s.pendingChanges) == 0 {
		return nil
	}
	changed := make([]string, 0, len(s.pendingChanges))
	for uri := range s.pendingChanges {
		changed = append(changed, uri)
	}
	clear(s.pendingChanges)
	sort.Strings(changed)
	for _, uri := range changed {
		if err := s.analyzeAndPublish(uri); err != nil {
			return err
		}
	}
	return s.republishImportersSet(changed)
}

func (s *Server) readMessage() ([]byte, error) {
	contentLength := -1
	for {
		line, err := s.in.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if contentLength < 0 {
				continue
			}
			break
		}
		if name, val, ok := strings.Cut(line, ":"); ok {
			if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil || n < 0 || n > maxMessageSize {
					return nil, fmt.Errorf("invalid Content-Length %q", val)
				}
				contentLength = n
			}
		}
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(s.in, body); err != nil {
		return nil, err
	}
	return body, nil
}

func (s *Server) writeJSON(v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	if _, err := io.WriteString(s.out, header); err != nil {
		return err
	}
	_, err = s.out.Write(body)
	return err
}

func (s *Server) sendResult(id json.RawMessage, result any) error {
	if result == nil {
		return s.writeJSON(rpcNullResponse{JSONRPC: "2.0", ID: id, Result: nil})
	}
	return s.writeJSON(rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
}

func (s *Server) sendError(id json.RawMessage, code int, message string) error {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return s.writeJSON(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: message},
	})
}

func (s *Server) sendNotification(method string, params any) error {
	return s.writeJSON(rpcNotification{JSONRPC: "2.0", Method: method, Params: params})
}

func (s *Server) dispatch(msg *rpcMessage) (bool, error) {
	switch msg.Method {
	case "initialize":
		return false, s.sendResult(msg.ID, initializeResult{
			Capabilities: serverCapabilities{
				TextDocumentSync:           1, // Full
				HoverProvider:              true,
				DefinitionProvider:         true,
				DocumentSymbolProvider:     true,
				CompletionProvider:         &completionOptions{TriggerCharacters: []string{".", "/"}},
				DocumentFormattingProvider: true,
			},
			ServerInfo: &serverInfo{Name: "zhex-lsp"},
		})

	case "initialized":
		return false, nil

	case "shutdown":
		s.shutdown = true
		return false, s.sendResult(msg.ID, nil)

	case "exit":
		return true, nil

	case "textDocument/didOpen":
		var p didOpenParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, nil
		}
		s.setDoc(p.TextDocument.URI, p.TextDocument.Text)
		return false, s.analyzeAndPublish(p.TextDocument.URI)

	case "textDocument/didChange":
		var p didChangeParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, nil
		}
		if len(p.ContentChanges) > 0 {
			s.setDoc(p.TextDocument.URI, p.ContentChanges[len(p.ContentChanges)-1].Text)
			delete(s.infos, p.TextDocument.URI)
		}
		if err := s.analyzeAndPublish(p.TextDocument.URI); err != nil {
			return false, err
		}
		return false, s.republishImporters(p.TextDocument.URI)

	case "textDocument/didSave":
		var p didSaveParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, nil
		}
		if p.Text != nil {
			s.setDoc(p.TextDocument.URI, *p.Text)
			delete(s.infos, p.TextDocument.URI)
		}
		savedPath := filepath.Clean(uriToPath(p.TextDocument.URI))
		if filepath.Base(savedPath) == "zhex.mod" {
			s.pkgSession.Invalidate()
		}
		delete(s.diskUses, savedPath)
		if err := s.analyzeAndPublish(p.TextDocument.URI); err != nil {
			return false, err
		}
		return false, s.republishImporters(p.TextDocument.URI)

	case "textDocument/didClose":
		var p didCloseParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, nil
		}
		s.deleteDoc(p.TextDocument.URI)
		delete(s.infos, p.TextDocument.URI)
		if err := s.sendNotification("textDocument/publishDiagnostics", publishDiagnosticsParams{
			URI:         p.TextDocument.URI,
			Diagnostics: []lspDiagnostic{},
		}); err != nil {
			return false, err
		}
		return false, s.republishImporters(p.TextDocument.URI)

	case "textDocument/hover":
		var p textDocumentPositionParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, s.sendError(msg.ID, -32602, "invalid params")
		}
		return false, s.handleHover(msg.ID, p)

	case "textDocument/definition":
		var p textDocumentPositionParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, s.sendError(msg.ID, -32602, "invalid params")
		}
		return false, s.handleDefinition(msg.ID, p)

	case "textDocument/documentSymbol":
		var p documentSymbolParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, s.sendError(msg.ID, -32602, "invalid params")
		}
		return false, s.handleDocumentSymbol(msg.ID, p)

	case "textDocument/completion":
		var p completionParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, s.sendError(msg.ID, -32602, "invalid params")
		}
		return false, s.handleCompletion(msg.ID, p)

	case "textDocument/formatting":
		var p documentFormattingParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, s.sendError(msg.ID, -32602, "invalid params")
		}
		return false, s.handleFormatting(msg.ID, p)

	default:
		if len(msg.ID) > 0 && string(msg.ID) != "null" {
			return false, s.sendError(msg.ID, -32601, "method not found: "+msg.Method)
		}
		return false, nil
	}
}

func (s *Server) setDoc(uri, text string) {
	s.docs[uri] = text
	s.docByPath[filepath.Clean(uriToPath(uri))] = text
}

func (s *Server) deleteDoc(uri string) {
	delete(s.docs, uri)
	delete(s.docByPath, filepath.Clean(uriToPath(uri)))
}

func (s *Server) openDoc(path string) (string, bool) {
	text, ok := s.docByPath[filepath.Clean(path)]
	return text, ok
}

// resolverFor wraps pkgmod.Session.Resolver with an in-memory overlay from
// open LSP documents so unsaved edits, subfolder transitive imports,
// project-root/src modules, and zhex.mod packages all resolve consistently
// without re-hashing unchanged external packages on every keystroke.
func (s *Server) resolverFor(entryPath string) func(string) (lang.ModuleSource, bool) {
	dir := filepath.Dir(entryPath)
	modRoot, _ := s.pkgSession.FindRoot(dir)
	base := s.pkgSession.Resolver(dir)
	return s.overlayResolver(base, dir, modRoot, s.docByPath)
}

func (s *Server) overlayResolver(base func(string) (lang.ModuleSource, bool), curDir, modRoot string, docs map[string]string) func(string) (lang.ModuleSource, bool) {
	return func(name string) (lang.ModuleSource, bool) {
		src, ok := base(name)
		if !ok {
			if src.Err != nil {
				return src, false
			}
			// Check open unsaved documents for sibling, project-root, or src/ modules.
			relFile := filepath.FromSlash(name) + ".zhex"
			candidates := []string{filepath.Join(curDir, relFile)}
			if modRoot != "" {
				candidates = append(candidates,
					filepath.Join(modRoot, relFile),
					filepath.Join(modRoot, "src", relFile),
				)
			}
			for _, candidate := range candidates {
				if text, found := docs[filepath.Clean(candidate)]; found {
					return lang.ModuleSource{
						Path:    candidate,
						Source:  text,
						Resolve: s.overlayResolver(s.pkgSession.Resolver(filepath.Dir(candidate)), filepath.Dir(candidate), modRoot, docs),
					}, true
				}
			}
			return lang.ModuleSource{}, false
		}
		if src.Path != "" && !src.External {
			if text, found := docs[filepath.Clean(src.Path)]; found {
				src.Source = text
			}
		}
		if src.Resolve != nil && !src.External {
			src.Resolve = s.overlayResolver(src.Resolve, filepath.Dir(src.Path), modRoot, docs)
		}
		return src, true
	}
}

// textForPath returns the current text for path, preferring open in-memory
// documents over disk, then embedded standard modules ("" when none reads).
func (s *Server) textForPath(path string) string {
	if source, ok := lang.StdSourceByPath(path); ok {
		return source
	}
	if text, ok := s.openDoc(path); ok {
		return text
	}
	if data, err := os.ReadFile(path); err == nil {
		return string(data)
	}
	return ""
}

func (s *Server) ensureInfo(uri string) (*lang.FileInfo, string, bool) {
	text, ok := s.docs[uri]
	if !ok {
		return nil, "", false
	}
	if info, ok := s.infos[uri]; ok && info != nil {
		return info, text, true
	}
	path := uriToPath(uri)
	info, _ := lang.Inspect(path, text, s.resolverFor(path))
	s.infos[uri] = info
	return info, text, info != nil
}

func (s *Server) analyzeAndPublish(uri string) error {
	text, ok := s.docs[uri]
	if !ok {
		return nil
	}
	path := uriToPath(uri)
	info, err := lang.Inspect(path, text, s.resolverFor(path))
	s.infos[uri] = info

	diags := []lspDiagnostic{}
	if err != nil {
		diags = append(diags, buildLSPDiagnosticWithRoot(path, text, err, s.pkgSession.FindRoot))
	} else if info != nil {
		for _, warning := range info.Warnings() {
			diags = append(diags, buildLSPDiagnosticInfoWithRoot(path, text, warning, s.pkgSession.FindRoot))
		}
	}
	return s.sendNotification("textDocument/publishDiagnostics", publishDiagnosticsParams{
		URI:         uri,
		Diagnostics: diags,
	})
}

// republishImporters re-analyzes other open documents that directly or
// transitively import changedURI (including through closed files on disk), so
// edits or closes in a dependency refresh its importers without spamming
// unrelated open documents.
func (s *Server) republishImporters(changedURI string) error {
	return s.republishImportersSet([]string{changedURI})
}

func (s *Server) republishImportersSet(changedURIs []string) error {
	if len(changedURIs) == 0 {
		return nil
	}
	docs := s.docByPath
	changedSet := make(map[string]bool, len(changedURIs))
	targets := make(map[string]bool, len(changedURIs))
	for _, uri := range changedURIs {
		changedSet[uri] = true
		targets[filepath.Clean(uriToPath(uri))] = true
	}
	importsCache := make(map[string][]string)

	var uris []string
	for uri, text := range s.docs {
		if changedSet[uri] {
			continue
		}
		entryPath := filepath.Clean(uriToPath(uri))
		visited := map[string]bool{entryPath: true}
		if s.importsTransitively(entryPath, text, targets, docs, importsCache, visited) {
			uris = append(uris, uri)
		}
	}
	sort.Strings(uris)
	for _, uri := range uris {
		if err := s.analyzeAndPublish(uri); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) diskUseTargets(path string) ([]string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		delete(s.diskUses, path)
		return nil, false
	}
	modTime, size := info.ModTime(), info.Size()
	if entry, ok := s.diskUses[path]; ok && entry.size == size && entry.modTime.Equal(modTime) {
		return entry.uses, true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		delete(s.diskUses, path)
		return nil, false
	}
	uses := parseUseTargets(string(data))
	s.diskUses[path] = diskUsesEntry{
		modTime: modTime,
		size:    size,
		uses:    uses,
	}
	return uses, true
}

func (s *Server) importsTransitively(path, source string, targets map[string]bool, docs map[string]string, importsCache map[string][]string, visited map[string]bool) bool {
	cands, cached := importsCache[path]
	if !cached {
		uses := parseUseTargets(source)
		cands = expandLocalImportCandidates(path, uses, s.pkgSession.FindRoot)
		importsCache[path] = cands
	}
	return s.importsTransitivelyFromCands(cands, targets, docs, importsCache, visited)
}

func (s *Server) importsTransitivelyFromCands(cands []string, targets map[string]bool, docs map[string]string, importsCache map[string][]string, visited map[string]bool) bool {
	for _, cand := range cands {
		if targets[cand] {
			return true
		}
		if visited[cand] {
			continue
		}
		visited[cand] = true
		if nextSrc, ok := docs[cand]; ok {
			if s.importsTransitively(cand, nextSrc, targets, docs, importsCache, visited) {
				return true
			}
			continue
		}
		nextCands, cached := importsCache[cand]
		if !cached {
			uses, ok := s.diskUseTargets(cand)
			if !ok {
				continue
			}
			nextCands = expandLocalImportCandidates(cand, uses, s.pkgSession.FindRoot)
			importsCache[cand] = nextCands
		}
		if s.importsTransitivelyFromCands(nextCands, targets, docs, importsCache, visited) {
			return true
		}
	}
	return false
}

func parseUseTargets(source string) []string {
	if !hasUseLine(source) {
		return nil
	}
	var out []string
	for _, raw := range strings.Split(source, "\n") {
		modName := parseUseTarget(strings.TrimSuffix(raw, "\r"))
		if modName == "" || strings.HasPrefix(modName, "std/") {
			continue
		}
		out = append(out, modName)
	}
	return out
}

func expandLocalImportCandidates(entryPath string, uses []string, findRoot func(string) (string, bool)) []string {
	if len(uses) == 0 {
		return nil
	}
	entryDir := filepath.Dir(entryPath)
	modRoot, hasRoot := findRoot(entryDir)
	out := make([]string, 0, len(uses)*3)
	for _, modName := range uses {
		rel := filepath.FromSlash(modName) + ".zhex"
		out = append(out, filepath.Clean(filepath.Join(entryDir, rel)))
		if hasRoot {
			out = append(out,
				filepath.Clean(filepath.Join(modRoot, rel)),
				filepath.Clean(filepath.Join(modRoot, "src", rel)),
			)
		}
	}
	return out
}

func parseUseTarget(line string) string {
	trimmed := strings.TrimSpace(line)
	rest, ok := strings.CutPrefix(trimmed, "use")
	if !ok || rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return ""
	}
	rest, _, _ = strings.Cut(strings.TrimSpace(rest), "#")
	rest = strings.NewReplacer(" / ", "/", " /", "/", "/ ", "/").Replace(strings.TrimSpace(rest))
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func buildLSPDiagnostic(entryPath, entrySource string, err error) lspDiagnostic {
	return buildLSPDiagnosticWithRoot(entryPath, entrySource, err, pkgmod.FindRoot)
}

func buildLSPDiagnosticWithRoot(entryPath, entrySource string, err error, findRoot func(string) (string, bool)) lspDiagnostic {
	info, ok := lang.UnwrapDiagnostic(err)
	if !ok {
		return lspDiagnostic{
			Range:    lspRange{Start: lspPosition{Line: 0, Character: 0}, End: lspPosition{Line: 0, Character: 0}},
			Severity: 1,
			Source:   "zhex",
			Message:  err.Error(),
		}
	}
	return buildLSPDiagnosticInfoWithRoot(entryPath, entrySource, info, findRoot)
}

func buildLSPDiagnosticInfo(entryPath, entrySource string, info lang.DiagnosticInfo) lspDiagnostic {
	return buildLSPDiagnosticInfoWithRoot(entryPath, entrySource, info, pkgmod.FindRoot)
}

// buildLSPDiagnosticInfoWithRoot turns one structured diagnostic into its LSP
// form: errors are severity 1, warnings severity 2 with the "unnecessary" tag.
func buildLSPDiagnosticInfoWithRoot(entryPath, entrySource string, info lang.DiagnosticInfo, findRoot func(string) (string, bool)) lspDiagnostic {
	severity, tags := 1, []int(nil)
	if info.Severity == "warning" {
		severity, tags = 2, []int{1} // DiagnosticTag.Unnecessary
	}
	msg := info.Message
	if info.Hint != "" {
		msg += "\nHint: " + info.Hint
	}

	var desc *codeDescription
	if info.URL != "" {
		desc = &codeDescription{Href: info.URL}
	}

	sameFile := info.File == "" || filepath.Clean(info.File) == filepath.Clean(entryPath)
	if !sameFile {
		diag := lspDiagnostic{
			Severity:        severity,
			Tags:            tags,
			Code:            info.Code,
			CodeDescription: desc,
			Source:          "zhex",
			Message:         fmt.Sprintf("%s:%d:%d: %s", filepath.Base(info.File), info.Line, info.Column, msg),
		}
		if line := findCrossFileUseLineWithRoot(entryPath, entrySource, info.File, findRoot); line >= 0 {
			useLine := sourceLine(entrySource, line+1)
			endChar := charForCol(useLine, utf8.RuneCountInString(useLine)+1)
			diag.Range = lspRange{
				Start: lspPosition{Line: line, Character: 0},
				End:   lspPosition{Line: line, Character: endChar},
			}
		}
		return diag
	}

	line := info.Line - 1
	if line < 0 {
		line = 0
	}
	lineText := sourceLine(entrySource, info.Line)
	startChar := charForCol(lineText, info.Column)
	endChar := charForCol(lineText, info.Column+1)
	if info.SpanStartColumn > 0 && info.SpanEndColumn > info.SpanStartColumn {
		startChar = charForCol(lineText, info.SpanStartColumn)
		endChar = charForCol(lineText, info.SpanEndColumn)
	}
	return lspDiagnostic{
		Range: lspRange{
			Start: lspPosition{Line: line, Character: startChar},
			End:   lspPosition{Line: line, Character: endChar},
		},
		Severity:        severity,
		Tags:            tags,
		Code:            info.Code,
		CodeDescription: desc,
		Source:          "zhex",
		Message:         msg,
	}
}

// findCrossFileUseLine locates the 0-based `use` line in entrySource that
// imports modFile, checking relative subfolder paths, zhex.mod project paths,
// and finally the base/std module name.
func findCrossFileUseLine(entryPath, entrySource, modFile string) int {
	return findCrossFileUseLineWithRoot(entryPath, entrySource, modFile, pkgmod.FindRoot)
}

func findCrossFileUseLineWithRoot(entryPath, entrySource, modFile string, findRoot func(string) (string, bool)) int {
	if _, ok := lang.StdSourceByPath(filepath.ToSlash(modFile)); ok {
		return findUseLine(entrySource, useModuleName(modFile))
	}
	entryDir := filepath.Dir(entryPath)
	candidates := []string{}
	if rel, err := filepath.Rel(entryDir, modFile); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		candidates = append(candidates, strings.TrimSuffix(filepath.ToSlash(rel), ".zhex"))
	}
	if modRoot, ok := findRoot(entryDir); ok {
		if rel, err := filepath.Rel(modRoot, modFile); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			slash := strings.TrimSuffix(filepath.ToSlash(rel), ".zhex")
			candidates = append(candidates, slash)
			if trimmed, ok := strings.CutPrefix(slash, "src/"); ok {
				candidates = append(candidates, trimmed)
			}
		}
	}
	candidates = append(candidates, useModuleName(modFile))
	for _, cand := range candidates {
		if line := findUseLine(entrySource, cand); line >= 0 {
			return line
		}
	}
	return -1
}

// useModuleName is the spelling a module file takes in an entry's use
// directive: std/<name> for an embedded standard module, else its base name.
func useModuleName(file string) string {
	base := strings.TrimSuffix(filepath.Base(file), ".zhex")
	if _, ok := lang.StdSourceByPath(filepath.ToSlash(file)); ok {
		return "std/" + base
	}
	return base
}

// findUseLine returns the 0-based line of the use directive importing modName
// in either spelling (use <name> or use std/<name>), or -1 when absent.
func findUseLine(source, modName string) int {
	for i, raw := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		rest, ok := strings.CutPrefix(trimmed, "use")
		if !ok || rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		rest = strings.TrimSpace(rest)
		rest = strings.NewReplacer(" / ", "/", " /", "/", "/ ", "/").Replace(rest)
		if rest == modName || strings.HasPrefix(rest, modName+" ") || strings.HasPrefix(rest, modName+"#") || strings.HasPrefix(rest, modName+"\t") {
			return i
		}
	}
	return -1
}

func (s *Server) handleHover(id json.RawMessage, p textDocumentPositionParams) error {
	info, text, ok := s.ensureInfo(p.TextDocument.URI)
	if !ok {
		return s.sendResult(id, nil)
	}
	h, found := info.HoverAt(p.Position.Line+1, runeColFor(sourceLine(text, p.Position.Line+1), p.Position.Character))
	if !found {
		return s.sendResult(id, nil)
	}
	res := lspHover{
		Contents: markupContent{
			Kind:  "markdown",
			Value: h.Contents,
		},
	}
	if h.StartLine > 0 && h.EndLine > 0 {
		res.Range = &lspRange{
			Start: lspPosition{Line: h.StartLine - 1, Character: charForCol(sourceLine(text, h.StartLine), h.StartColumn)},
			End:   lspPosition{Line: h.EndLine - 1, Character: charForCol(sourceLine(text, h.EndLine), h.EndColumn)},
		}
	}
	return s.sendResult(id, res)
}

func (s *Server) handleDefinition(id json.RawMessage, p textDocumentPositionParams) error {
	info, text, ok := s.ensureInfo(p.TextDocument.URI)
	if !ok {
		return s.sendResult(id, nil)
	}
	loc, found := info.DefinitionAt(p.Position.Line+1, runeColFor(sourceLine(text, p.Position.Line+1), p.Position.Character))
	if !found || loc.File == "" {
		return s.sendResult(id, nil)
	}
	targetPath := loc.File
	targetText := text
	if stdSrc, ok := lang.StdSourceByPath(loc.File); ok {
		targetText = stdSrc
		targetPath = stdDefinitionPath(loc.File, stdSrc)
	} else if filepath.Clean(loc.File) != filepath.Clean(uriToPath(p.TextDocument.URI)) {
		targetText = s.textForPath(loc.File)
	}
	lineText := sourceLine(targetText, loc.Line)
	startChar := charForCol(lineText, loc.Column)
	endChar := startChar
	if loc.EndCol > loc.Column {
		endChar = charForCol(lineText, loc.EndCol)
	}
	line := max0(loc.Line - 1)
	return s.sendResult(id, lspLocation{
		URI: pathToURI(targetPath),
		Range: lspRange{
			Start: lspPosition{Line: line, Character: startChar},
			End:   lspPosition{Line: line, Character: endChar},
		},
	})
}

// stdDefinitionPath materializes an embedded std/<name>.zhex file into a cache
// directory atomically so LSP clients can open the returned file:// URI directly
// instead of resolving a nonexistent workspace-relative path.
func stdDefinitionPath(virtualPath, source string) string {
	var bases []string
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		bases = append(bases, filepath.Join(dir, "zhex"))
	}
	bases = append(bases, filepath.Join(os.TempDir(), "zhex-std"))
	for _, base := range bases {
		target := filepath.Join(base, filepath.FromSlash(virtualPath))
		if existing, err := os.ReadFile(target); err == nil && string(existing) == source {
			return target
		}
		dir := filepath.Dir(target)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			continue
		}
		tmp, err := os.CreateTemp(dir, ".std-*.tmp")
		if err != nil {
			continue
		}
		tmpName := tmp.Name()
		if _, err := tmp.WriteString(source); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			continue
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpName)
			continue
		}
		_ = os.Chmod(tmpName, 0o644)
		if err := os.Rename(tmpName, target); err != nil {
			_ = os.Remove(tmpName)
			continue
		}
		return target
	}
	return virtualPath
}

func (s *Server) handleDocumentSymbol(id json.RawMessage, p documentSymbolParams) error {
	info, text, ok := s.ensureInfo(p.TextDocument.URI)
	if !ok {
		return s.sendResult(id, []lspDocumentSymbol{})
	}
	syms := info.Symbols()
	out := make([]lspDocumentSymbol, 0, len(syms))
	for _, sym := range syms {
		out = append(out, toLSPDocumentSymbol(sym, text))
	}
	return s.sendResult(id, out)
}

func toLSPDocumentSymbol(sym lang.SymbolInfo, source string) lspDocumentSymbol {
	selLine := sym.SelectionLine
	if selLine <= 0 {
		selLine = sym.StartLine
	}
	selStart := sym.SelectionCol
	if selStart <= 0 {
		selStart = sym.StartColumn
	}
	selEnd := sym.SelectionEnd
	if selEnd < selStart {
		selEnd = selStart
	}
	ds := lspDocumentSymbol{
		Name:   sym.Name,
		Detail: sym.Detail,
		Kind:   lspSymbolKind(sym.Kind),
		Range: lspRange{
			Start: lspPosition{Line: max0(sym.StartLine - 1), Character: charForCol(sourceLine(source, sym.StartLine), sym.StartColumn)},
			End:   lspPosition{Line: max0(sym.EndLine - 1), Character: charForCol(sourceLine(source, sym.EndLine), sym.EndColumn)},
		},
		SelectionRange: lspRange{
			Start: lspPosition{Line: max0(selLine - 1), Character: charForCol(sourceLine(source, selLine), selStart)},
			End:   lspPosition{Line: max0(selLine - 1), Character: charForCol(sourceLine(source, selLine), selEnd)},
		},
	}
	if len(sym.Children) > 0 {
		ds.Children = make([]lspDocumentSymbol, 0, len(sym.Children))
		for _, ch := range sym.Children {
			ds.Children = append(ds.Children, toLSPDocumentSymbol(ch, source))
		}
	}
	return ds
}

func (s *Server) handleCompletion(id json.RawMessage, p completionParams) error {
	info, text, ok := s.ensureInfo(p.TextDocument.URI)
	if !ok {
		return s.sendResult(id, []lspCompletionItem{})
	}
	lineText := sourceLine(text, p.Position.Line+1)
	prefix := completionPrefix(text, p.Position.Line, p.Position.Character)
	items := info.CompletionsAt(p.Position.Line+1, runeColFor(lineText, p.Position.Character), prefix)
	var stdEdit *lspTextEdit
	if isUseLine(lineText) && (prefix == "std" || strings.HasPrefix(prefix, "std/")) {
		start := p.Position.Character - utf16Len(prefix)
		if start < 0 {
			start = 0
		}
		stdEdit = &lspTextEdit{
			Range: lspRange{
				Start: lspPosition{Line: p.Position.Line, Character: start},
				End:   p.Position,
			},
		}
	}
	out := make([]lspCompletionItem, 0, len(items))
	for _, item := range items {
		ci := lspCompletionItem{
			Label:  item.Label,
			Kind:   lspCompletionKind(item.Kind),
			Detail: item.Detail,
		}
		if stdEdit != nil {
			edit := *stdEdit
			edit.NewText = item.Label
			ci.TextEdit = &edit
		}
		if item.Doc != "" {
			ci.Documentation = &markupContent{Kind: "markdown", Value: item.Doc}
		}
		out = append(out, ci)
	}
	return s.sendResult(id, out)
}

func (s *Server) handleFormatting(id json.RawMessage, p documentFormattingParams) error {
	text, ok := s.docs[p.TextDocument.URI]
	if !ok {
		return s.sendResult(id, []lspTextEdit{})
	}
	path := uriToPath(p.TextDocument.URI)
	formatted, err := lang.Format(path, text)
	if err != nil || formatted == text {
		return s.sendResult(id, []lspTextEdit{})
	}
	lines := strings.Split(text, "\n")
	endLine := len(lines) - 1
	lastLine := strings.TrimSuffix(lines[endLine], "\r")
	endChar := charForCol(lastLine, utf8.RuneCountInString(lastLine)+1)
	return s.sendResult(id, []lspTextEdit{
		{
			Range: lspRange{
				Start: lspPosition{Line: 0, Character: 0},
				End:   lspPosition{Line: endLine, Character: endChar},
			},
			NewText: formatted,
		},
	})
}
