package lsp

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

func isUseLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "use" || strings.HasPrefix(trimmed, "use ") || strings.HasPrefix(trimmed, "use\t")
}

func hasUseLine(source string) bool {
	for _, raw := range strings.Split(source, "\n") {
		if isUseLine(strings.TrimSuffix(raw, "\r")) {
			return true
		}
	}
	return false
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
	text := sourceLine(source, line+1)
	if text == "" {
		return ""
	}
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
