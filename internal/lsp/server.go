package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"zhex/internal/lang"
)

// Server implements a Language Server Protocol (LSP) server for Zhex over a
// JSON-RPC 2.0 Content-Length framed byte stream (typically stdin/stdout).
type Server struct {
	in       *bufio.Reader
	out      io.Writer
	docs     map[string]string         // uri -> current source text
	infos    map[string]*lang.FileInfo // uri -> latest inspected file info
	shutdown bool
}

// NewServer constructs an LSP server reading from in and writing to out.
func NewServer(in io.Reader, out io.Writer) *Server {
	return &Server{
		in:    bufio.NewReader(in),
		out:   out,
		docs:  make(map[string]string),
		infos: make(map[string]*lang.FileInfo),
	}
}

// Serve runs the JSON-RPC message loop until the client sends exit or the
// input stream reaches EOF. It reports whether the client sent exit without
// a prior shutdown, which the LSP specification turns into exit status 1.
func (s *Server) Serve() (exitWithoutShutdown bool, err error) {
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

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcNullResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result"`
}

type rpcNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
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
				if err != nil || n < 0 {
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
		s.docs[p.TextDocument.URI] = p.TextDocument.Text
		return false, s.analyzeAndPublish(p.TextDocument.URI)

	case "textDocument/didChange":
		var p didChangeParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, nil
		}
		if len(p.ContentChanges) > 0 {
			s.docs[p.TextDocument.URI] = p.ContentChanges[len(p.ContentChanges)-1].Text
		}
		return false, s.analyzeAndPublish(p.TextDocument.URI)

	case "textDocument/didSave":
		var p didSaveParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, nil
		}
		if p.Text != nil {
			s.docs[p.TextDocument.URI] = *p.Text
		}
		return false, s.analyzeAndPublish(p.TextDocument.URI)

	case "textDocument/didClose":
		var p didCloseParams
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return false, nil
		}
		delete(s.docs, p.TextDocument.URI)
		delete(s.infos, p.TextDocument.URI)
		return false, s.sendNotification("textDocument/publishDiagnostics", publishDiagnosticsParams{
			URI:         p.TextDocument.URI,
			Diagnostics: []lspDiagnostic{},
		})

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

func (s *Server) resolverFor(entryPath string) func(string) (lang.ModuleSource, bool) {
	dir := filepath.Dir(entryPath)
	return func(name string) (lang.ModuleSource, bool) {
		modPath := filepath.Join(dir, name+".zhex")
		cleanTarget := filepath.Clean(modPath)
		// Prefer open in-memory documents over disk.
		for uri, text := range s.docs {
			if filepath.Clean(uriToPath(uri)) == cleanTarget {
				return lang.ModuleSource{Path: modPath, Source: text}, true
			}
		}
		data, err := os.ReadFile(modPath)
		if err != nil {
			return lang.ModuleSource{}, false
		}
		return lang.ModuleSource{Path: modPath, Source: string(data)}, true
	}
}

// textForPath returns the current text for path, preferring open in-memory
// documents over disk, then embedded standard modules ("" when none reads).
func (s *Server) textForPath(path string) string {
	if source, ok := lang.StdSourceByPath(path); ok {
		return source
	}
	clean := filepath.Clean(path)
	for uri, text := range s.docs {
		if filepath.Clean(uriToPath(uri)) == clean {
			return text
		}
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
		diags = append(diags, buildLSPDiagnostic(path, text, err))
	} else if info != nil {
		for _, warning := range info.Warnings() {
			diags = append(diags, buildLSPDiagnosticInfo(path, text, warning))
		}
	}
	return s.sendNotification("textDocument/publishDiagnostics", publishDiagnosticsParams{
		URI:         uri,
		Diagnostics: diags,
	})
}

func buildLSPDiagnostic(entryPath, entrySource string, err error) lspDiagnostic {
	info, ok := lang.UnwrapDiagnostic(err)
	if !ok {
		return lspDiagnostic{
			Range:    lspRange{Start: lspPosition{Line: 0, Character: 0}, End: lspPosition{Line: 0, Character: 0}},
			Severity: 1,
			Source:   "zhex",
			Message:  err.Error(),
		}
	}
	return buildLSPDiagnosticInfo(entryPath, entrySource, info)
}

// buildLSPDiagnosticInfo turns one structured diagnostic into its LSP form:
// errors are severity 1, warnings severity 2 with the "unnecessary" tag.
func buildLSPDiagnosticInfo(entryPath, entrySource string, info lang.DiagnosticInfo) lspDiagnostic {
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
		modName := useModuleName(info.File)
		diag := lspDiagnostic{
			Severity:        severity,
			Tags:            tags,
			Code:            info.Code,
			CodeDescription: desc,
			Source:          "zhex",
			Message:         fmt.Sprintf("%s:%d:%d: %s", filepath.Base(info.File), info.Line, info.Column, msg),
		}
		if line := findUseLine(entrySource, modName); line >= 0 {
			endChar := 0
			lines := strings.Split(entrySource, "\n")
			if line < len(lines) {
				useLine := strings.TrimSuffix(lines[line], "\r")
				endChar = charForCol(useLine, utf8.RuneCountInString(useLine)+1)
			}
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
		rest, ok := strings.CutPrefix(trimmed, "use ")
		if !ok {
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
// directory so LSP clients can open the returned file:// URI directly instead
// of resolving a nonexistent workspace-relative path.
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
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(target, []byte(source), 0o644); err != nil {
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

func isUseLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "use" || strings.HasPrefix(trimmed, "use ") || strings.HasPrefix(trimmed, "use\t")
}

func utf16Len(s string) int {
	units := 0
	for _, r := range s {
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return units
}

func completionPrefix(source string, line, character int) string {
	lines := strings.Split(source, "\n")
	if line < 0 || line >= len(lines) {
		return ""
	}
	text := strings.TrimSuffix(lines[line], "\r")
	allowSlash := isUseLine(text)
	end := runeColFor(text, character) - 1
	if end <= 0 {
		return ""
	}
	runes := []rune(text)
	start := end
	for start > 0 {
		r := runes[start-1]
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' || (allowSlash && r == '/') {
			start--
			continue
		}
		break
	}
	return string(runes[start:end])
}

// sourceLine returns lineNo (1-based) of source, or "" when out of range. It
// scans to the line instead of splitting the document: every converted
// position calls it, and a symbol list four times per symbol.
func sourceLine(source string, lineNo int) string {
	if lineNo < 1 {
		return ""
	}
	start := 0
	for ; lineNo > 1; lineNo-- {
		next := strings.IndexByte(source[start:], '\n')
		if next < 0 {
			return ""
		}
		start += next + 1
	}
	line := source[start:]
	if next := strings.IndexByte(line, '\n'); next >= 0 {
		line = line[:next]
	}
	return strings.TrimSuffix(line, "\r")
}

// runeColFor converts a 0-based UTF-16 character offset in line to the
// language's 1-based rune column: LSP positions count UTF-16 code units while
// the language counts runes, so an astral character occupies two units. An
// offset inside a surrogate pair resolves to the astral rune containing it,
// and offsets past the line's end clamp to one past its last rune.
func runeColFor(line string, character int) int {
	if character <= 0 {
		return 1
	}
	units := 0
	col := 1
	for _, r := range line {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > character {
			break
		}
		units += w
		col++
	}
	return col
}

// charForCol converts a 1-based rune column on line to a 0-based UTF-16
// character offset, the mirror of runeColFor. An unavailable line keeps the
// plain rune arithmetic (an empty line can only host column 1), and columns
// past the line's end clamp to its UTF-16 length.
func charForCol(line string, col int) int {
	if col <= 1 {
		return 0
	}
	if line == "" {
		return max0(col - 1)
	}
	units := 0
	seen := 0
	for _, r := range line {
		if seen == col-1 {
			break
		}
		seen++
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return units
}

func uriToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return uri
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p))
}

func pathToURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func lspSymbolKind(kind string) int {
	switch kind {
	case "function":
		return 12
	case "constant":
		return 14
	case "struct":
		return 23
	case "enum":
		return 10
	case "field":
		return 8
	case "enum-member":
		return 22
	case "type":
		return 26
	default:
		return 13 // Variable
	}
}

func lspCompletionKind(kind string) int {
	switch kind {
	case "function":
		return 3
	case "constant":
		return 21
	case "struct":
		return 22
	case "enum":
		return 13
	case "type":
		return 25
	case "module":
		return 9
	case "keyword":
		return 14
	case "variable":
		return 6
	case "field":
		return 5
	default:
		return 1 // Text
	}
}

// LSP protocol types (subset used by zhex lsp).

type initializeResult struct {
	Capabilities serverCapabilities `json:"capabilities"`
	ServerInfo   *serverInfo        `json:"serverInfo,omitempty"`
}

type serverInfo struct {
	Name string `json:"name"`
}

type serverCapabilities struct {
	TextDocumentSync           int                `json:"textDocumentSync"`
	HoverProvider              bool               `json:"hoverProvider"`
	DefinitionProvider         bool               `json:"definitionProvider"`
	DocumentSymbolProvider     bool               `json:"documentSymbolProvider"`
	CompletionProvider         *completionOptions `json:"completionProvider,omitempty"`
	DocumentFormattingProvider bool               `json:"documentFormattingProvider"`
}

type completionOptions struct {
	TriggerCharacters []string `json:"triggerCharacters,omitempty"`
}

type textDocumentIdentifier struct {
	URI string `json:"uri"`
}

type textDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

type didOpenParams struct {
	TextDocument textDocumentItem `json:"textDocument"`
}

type contentChangeEvent struct {
	Text string `json:"text"`
}

type didChangeParams struct {
	TextDocument   textDocumentIdentifier `json:"textDocument"`
	ContentChanges []contentChangeEvent   `json:"contentChanges"`
}

type didSaveParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
	Text         *string                `json:"text,omitempty"`
}

type didCloseParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type textDocumentPositionParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
	Position     lspPosition            `json:"position"`
}

type completionParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
	Position     lspPosition            `json:"position"`
}

type documentSymbolParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
}

type documentFormattingParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
}

type markupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type lspHover struct {
	Contents markupContent `json:"contents"`
	Range    *lspRange     `json:"range,omitempty"`
}

type lspLocation struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}

type lspDocumentSymbol struct {
	Name           string              `json:"name"`
	Detail         string              `json:"detail,omitempty"`
	Kind           int                 `json:"kind"`
	Range          lspRange            `json:"range"`
	SelectionRange lspRange            `json:"selectionRange"`
	Children       []lspDocumentSymbol `json:"children,omitempty"`
}

type lspCompletionItem struct {
	Label         string         `json:"label"`
	Kind          int            `json:"kind,omitempty"`
	Detail        string         `json:"detail,omitempty"`
	Documentation *markupContent `json:"documentation,omitempty"`
	TextEdit      *lspTextEdit   `json:"textEdit,omitempty"`
}

type lspTextEdit struct {
	Range   lspRange `json:"range"`
	NewText string   `json:"newText"`
}

type codeDescription struct {
	Href string `json:"href"`
}

type lspDiagnostic struct {
	Range           lspRange         `json:"range"`
	Severity        int              `json:"severity"`
	Tags            []int            `json:"tags,omitempty"`
	Code            string           `json:"code,omitempty"`
	CodeDescription *codeDescription `json:"codeDescription,omitempty"`
	Source          string           `json:"source"`
	Message         string           `json:"message"`
}

type publishDiagnosticsParams struct {
	URI         string          `json:"uri"`
	Diagnostics []lspDiagnostic `json:"diagnostics"`
}
