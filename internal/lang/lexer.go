package lang

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type token struct {
	kind, text string
	pos        position
	end        position // exclusive, one past the last rune; unset for indent/dedent/newline/eof
}

var singleCharTokens = [128]string{
	'(': "(", ')': ")", '[': "[", ']': "]", '{': "{", '}': "}",
	'+': "+", '-': "-", '*': "*", '/': "/", '%': "%",
	'<': "<", '>': ">", '=': "=", ':': ":", ',': ",",
}

func lex(file, source string) ([]token, error) { return lexNested(file, source, 0) }

// lexNested is lex for a value inside a text, depth texts deep.
func lexNested(file, source string, depth int) ([]token, error) {
	tokens := make([]token, 0, len(source)/4+4)
	type delimiter struct {
		open byte
		pos  position
	}
	var delimiters []delimiter
	indent := 0
	lineIndex := 0
	lineStart := 0
	for {
		lineEnd := len(source)
		if nl := strings.IndexByte(source[lineStart:], '\n'); nl >= 0 {
			lineEnd = lineStart + nl
		}
		lineNum := lineIndex + 1
		rawLine := source[lineStart:lineEnd]
		pos := position{file: file, line: lineNum, column: 1}
		if !utf8.ValidString(rawLine) {
			return nil, errorAt(pos, CodeSourceUTF8, "source must be valid UTF-8")
		}
		line := trimCR(rawLine)
		bi := 0
		for bi < len(line) && line[bi] == ' ' {
			bi++
		}
		if bi < len(line) && line[bi] == '\t' {
			return nil, errorAt(position{file: file, line: lineNum, column: bi + 1}, CodeTabCharacter, "tabs are not allowed outside strings")
		}
		if bi == len(line) || line[bi] == '#' {
			if lineEnd == len(source) {
				break
			}
			lineStart = lineEnd + 1
			lineIndex++
			continue
		}
		if len(delimiters) == 0 {
			if bi%4 != 0 || bi > indent+4 {
				return nil, errorAt(pos, CodeIndentation, "indentation must use four spaces per level")
			}
			if bi > indent {
				tokens = append(tokens, token{kind: "indent", pos: pos})
			}
			for level := indent; level > bi; level -= 4 {
				tokens = append(tokens, token{kind: "dedent", pos: pos})
			}
			indent = bi
		}
		col := bi // leading spaces are 1-byte ASCII, so byte index == rune column
		for bi < len(line) {
			pos = position{file: file, line: lineNum, column: col + 1}
			b := line[bi]
			if b == ' ' {
				bi++
				col++
				continue
			}
			if b == '#' {
				break
			}
			if b == '\t' {
				return nil, errorAt(pos, CodeTabCharacter, "tabs are not allowed outside strings")
			}
			startBi := bi
			if nameStartByte(b) {
				bi++
				for bi < len(line) {
					if namePartByte(line[bi]) {
						bi++
						continue
					}
					if (line[bi] == '-' || line[bi] == '.') && bi+1 < len(line) && nameStartByte(line[bi+1]) {
						bi += 2
						continue
					}
					break
				}
				col += bi - startBi
				tokens = append(tokens, token{"name", line[startBi:bi], pos, position{file: file, line: lineNum, column: col + 1}})
				continue
			}
			// A dot that starts a name continues a postfix field chain
			// (bytes[0].x); a dot anywhere else is an unexpected character.
			if b == '.' {
				if bi+2 < len(line) && line[bi+1] == '.' && line[bi+2] == '.' {
					bi += 3
					col += 3
					end := position{file: file, line: lineNum, column: col + 1}
					tokens = append(tokens, token{kind: "...", text: "...", pos: pos, end: end})
					continue
				}
				if bi+1 < len(line) && nameStartByte(line[bi+1]) {
					bi += 2
					for bi < len(line) {
						if namePartByte(line[bi]) {
							bi++
							continue
						}
						if (line[bi] == '-' || line[bi] == '.') && bi+1 < len(line) && nameStartByte(line[bi+1]) {
							bi += 2
							continue
						}
						break
					}
					col += bi - startBi
					tokens = append(tokens, token{"field", line[startBi+1 : bi], pos, position{file: file, line: lineNum, column: col + 1}})
					continue
				}
			}
			if b >= '0' && b <= '9' {
				startCol := col
				bi++
				// Base prefixes: 0x/0X hex, 0o/0O octal, 0b/0B binary
				// (#346); everything else is plain decimal.
				base := 0
				if b == '0' && bi < len(line) {
					switch line[bi] {
					case 'x', 'X':
						base = 16
					case 'o', 'O':
						base = 8
					case 'b', 'B':
						base = 2
					}
					if base != 0 {
						bi++
					}
				}
				// For a prefixed literal the leading 0 is the prefix, not a
				// digit; decimal counts it (the loop below never re-counts b),
				// so digits stays 0 past a prefix and firstWasUnderscore
				// distinguishes a separator directly after the prefix.
				digits, lastWasUnderscore, firstWasUnderscore, doubleUnderscore := 0, false, false, false
				if base == 0 {
					digits = 1
				}
				for bi < len(line) {
					ch := line[bi]
					if validDigitByte(base, ch) {
						digits++
						lastWasUnderscore = false
						bi++
						continue
					}
					if ch == '_' {
						if lastWasUnderscore {
							doubleUnderscore = true
						}
						if digits == 0 && !firstWasUnderscore {
							firstWasUnderscore = true
						}
						lastWasUnderscore = true
						bi++
						continue
					}
					break
				}
				col = startCol + (bi - startBi)
				text := line[startBi:bi]
				const (
					sepHint  = "write separators between digits, as in 1_000_000, 0o600, or 0b1010_0101"
					baseHint = "write hex as 0xFF, octal as 0o600, or binary as 0b1010_0101"
				)
				switch {
				case bi < len(line) && isAlphanumericByte(line[bi]):
					return nil, badIntLiteral(file, lineNum, col+1, baseHint, "invalid digit %q in integer literal %q", line[bi:bi+1], line[startBi:bi+1])
				case doubleUnderscore:
					return nil, badIntLiteral(file, lineNum, startCol+1, sepHint, "integer literal %q has consecutive digit separators", text)
				case firstWasUnderscore:
					return nil, badIntLiteral(file, lineNum, startCol+1, sepHint, "integer literal %q has a separator right after the base prefix", text)
				case base != 0 && digits == 0:
					return nil, badIntLiteral(file, lineNum, startCol+1, baseHint, "integer literal %q has no digits after the base prefix", text)
				case lastWasUnderscore:
					return nil, badIntLiteral(file, lineNum, startCol+1, sepHint, "integer literal %q ends with a digit separator", text)
				}
				tokens = append(tokens, token{"number", text, pos, position{file: file, line: lineNum, column: col + 1}})
				continue
			}
			if b == '$' && bi+1 < len(line) && line[bi+1] == '"' {
				text, endLine, endStart, endLineEnd, nextBi, nextCol, err := dollarText(file, source, lineIndex, lineStart, lineEnd, line, bi, col, depth)
				if err != nil {
					return nil, err
				}
				tokens = append(tokens, text...)
				if endLine != lineIndex {
					lineIndex = endLine
					lineNum = lineIndex + 1
					lineStart = endStart
					lineEnd = endLineEnd
					line = trimCR(source[lineStart:lineEnd])
				}
				bi = nextBi
				col = nextCol
				continue
			}
			if opensBlockStr(line, bi) {
				marksEnd, joined := blockMarksStr(line, bi+3)
				// A text block opens at """ when nothing but spaces or a
				// comment follows on its line (#507).
				if !blockOpensAloneStr(line, marksEnd) {
					return nil, withHint(
						errorAt(pos, CodeTextBlock, "a text block must open alone at the end of its line"),
						`use "abc" for a one-line string`)
				}
				parts, closeLine, closeStart, closeEnd, closeIndent, err := scanTextBlock(file, source, lineIndex, lineEnd, col)
				if err != nil {
					return nil, err
				}
				value := strings.Join(parts, "\n")
				if joined {
					value = joinLines(parts)
				}
				tokens = append(tokens, token{"string", value, pos, position{file: file, line: closeLine + 1, column: closeIndent + 4}})
				// What follows the closing marks belongs to the program, so
				// the rest of the closing line is lexed as ordinary source.
				lineIndex = closeLine
				lineNum = lineIndex + 1
				lineStart = closeStart
				lineEnd = closeEnd
				line = trimCR(source[lineStart:lineEnd])
				bi = closeIndent + 3
				col = closeIndent + 3
				continue
			}
			if b == '"' {
				bi++
				col++
				hasEscape := false
				for bi < len(line) && line[bi] != '"' {
					ch := line[bi]
					if ch == '\\' {
						hasEscape = true
						bi++
						col++
						if bi < len(line) {
							if line[bi] < utf8.RuneSelf {
								bi++
							} else {
								_, w := utf8.DecodeRuneInString(line[bi:])
								bi += w
							}
							col++
						}
						continue
					}
					if ch < utf8.RuneSelf {
						bi++
					} else {
						_, w := utf8.DecodeRuneInString(line[bi:])
						bi += w
					}
					col++
				}
				if bi >= len(line) {
					return nil, errorAt(pos, CodeUnterminatedString, "unterminated string")
				}
				var decoded string
				if !hasEscape {
					decoded = line[startBi+1 : bi]
				} else {
					var err error
					decoded, err = strconv.Unquote(line[startBi : bi+1])
					if err != nil || !utf8.ValidString(decoded) {
						return nil, errorAt(pos, CodeStringEscape, "invalid string escape or UTF-8")
					}
				}
				bi++
				col++
				tokens = append(tokens, token{"string", decoded, pos, position{file: file, line: lineNum, column: col + 1}})
				continue
			}
			if bi+1 < len(line) {
				if pair := twoCharToken(b, line[bi+1]); pair != "" {
					bi += 2
					col += 2
					end := position{file: file, line: lineNum, column: col + 1}
					tokens = append(tokens, token{kind: pair, text: pair, pos: pos, end: end})
					continue
				}
			}
			if b < utf8.RuneSelf {
				if tok := singleCharTokens[b]; tok != "" {
					switch b {
					case '(', '[', '{':
						if len(delimiters) >= 256 {
							return nil, errorAt(pos, CodeNestingLimit, "delimiter nesting limit exceeded")
						}
						delimiters = append(delimiters, delimiter{open: b, pos: pos})
					case ')', ']', '}':
						if len(delimiters) > 0 {
							last := delimiters[len(delimiters)-1]
							expected := matchingDelimiterByte(last.open)
							if b != expected {
								return nil, errorAt(pos, CodeExpectedToken, "expected %s, found %q", singleCharTokens[expected], tok)
							}
							delimiters = delimiters[:len(delimiters)-1]
						}
					}
					bi++
					col++
					end := position{file: file, line: lineNum, column: col + 1}
					tokens = append(tokens, token{kind: tok, text: tok, pos: pos, end: end})
					continue
				}
			}
			r, _ := utf8.DecodeRuneInString(line[bi:])
			return nil, errorAt(pos, CodeUnexpectedCharacter, "unexpected character %q", r)
		}
		if len(delimiters) == 0 {
			if bi < len(line) {
				col += utf8.RuneCountInString(line[bi:])
			}
			tokens = append(tokens, token{kind: "newline", pos: position{file: file, line: lineNum, column: col + 1}})
		}
		if lineEnd == len(source) {
			break
		}
		lineStart = lineEnd + 1
		lineIndex++
	}
	if len(delimiters) > 0 {
		last := delimiters[len(delimiters)-1]
		return nil, errorAt(last.pos, CodeUnclosedDelimiter, "unclosed delimiter %q", singleCharTokens[last.open])
	}
	end := position{file: file, line: lineIndex + 1, column: 1}
	for ; indent > 0; indent -= 4 {
		tokens = append(tokens, token{kind: "dedent", pos: end})
	}
	tokens = append(tokens, token{kind: "eof", pos: end})
	return tokens, nil
}

func trimCR(line string) string {
	if len(line) > 0 && line[len(line)-1] == '\r' {
		return line[:len(line)-1]
	}
	return line
}

func twoCharToken(a, b byte) string {
	switch a {
	case '-':
		switch b {
		case '>':
			return "->"
		case '=':
			return "-="
		}
	case '=':
		if b == '=' {
			return "=="
		}
	case '!':
		if b == '=' {
			return "!="
		}
	case '<':
		if b == '=' {
			return "<="
		}
	case '>':
		if b == '=' {
			return ">="
		}
	case '|':
		if b == '>' {
			return "|>"
		}
	case '+':
		if b == '=' {
			return "+="
		}
	}
	return ""
}

func validDigitByte(base int, b byte) bool {
	switch base {
	case 16:
		return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
	case 8:
		return b >= '0' && b <= '7'
	case 2:
		return b == '0' || b == '1'
	default:
		return b >= '0' && b <= '9'
	}
}

func badIntLiteral(file string, line, col int, hint, format string, args ...any) error {
	return withHint(errorAt(position{file: file, line: line, column: col}, CodeIntegerLiteral, format, args...), hint)
}

func matchingDelimiterByte(open byte) byte {
	switch open {
	case '(':
		return ')'
	case '[':
		return ']'
	case '{':
		return '}'
	}
	return 0
}

func nameStartByte(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_' }
func namePartByte(b byte) bool  { return nameStartByte(b) || b >= '0' && b <= '9' }
func isAlphanumericByte(b byte) bool {
	return b >= '0' && b <= '9' || nameStartByte(b) && b != '_'
}

func nameStart(c rune) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' }
func namePart(c rune) bool  { return nameStart(c) || c >= '0' && c <= '9' }

// scanTextBlock reads a text block's lines after an opening """ on line
// opener at column openerCol+1 (#507). The block ends at the first line
// that has nothing but spaces or tabs before """; the spaces in front of
// the closing marks are taken from the front of every line, and nothing
// inside is escaped. It returns the lines of the text, the closing line's
// index and byte bounds in source, and the closing indentation.
func scanTextBlock(file, source string, opener, openerEnd, openerCol int) ([]string, int, int, int, int, error) {
	closeLine, closeStart, closeEnd, closeIndent := -1, 0, 0, 0
	if openerEnd < len(source) {
		curStart := openerEnd + 1
		for j := opener + 1; ; j++ {
			curEnd := len(source)
			if nl := strings.IndexByte(source[curStart:], '\n'); nl >= 0 {
				curEnd = curStart + nl
			}
			raw := source[curStart:curEnd]
			if !utf8.ValidString(raw) {
				return nil, 0, 0, 0, 0, errorAt(position{file: file, line: j + 1, column: 1}, CodeSourceUTF8, "source must be valid UTF-8")
			}
			l := trimCR(raw)
			s, tab := 0, -1
			for s < len(l) && (l[s] == ' ' || l[s] == '\t') {
				if l[s] == '\t' && tab < 0 {
					tab = s
				}
				s++
			}
			if s < len(l) && strings.HasPrefix(l[s:], `"""`) {
				closeLine, closeStart, closeEnd, closeIndent = j, curStart, curEnd, s
				if tab >= 0 {
					return nil, 0, 0, 0, 0, errorAt(position{file: file, line: j + 1, column: tab + 1}, CodeTabCharacter, "tabs are not allowed outside strings")
				}
				break
			}
			if curEnd == len(source) {
				break
			}
			curStart = curEnd + 1
		}
	}
	if closeLine < 0 {
		return nil, 0, 0, 0, 0, withHint(
			errorAt(position{file: file, line: opener + 1, column: openerCol + 1}, CodeUnterminatedTextBlock, "unterminated text block"),
			`close the block with a line holding only spaces and """`)
	}
	parts := make([]string, 0, closeLine-opener-1)
	curStart := openerEnd + 1
	for j := opener + 1; j < closeLine; j++ {
		curEnd := len(source)
		if nl := strings.IndexByte(source[curStart:], '\n'); nl >= 0 {
			curEnd = curStart + nl
		}
		l := trimCR(source[curStart:curEnd])
		curStart = curEnd + 1
		if allSpaces(l) {
			parts = append(parts, "") // a line of only spaces is an empty line
			continue
		}
		region := closeIndent
		if region > len(l) {
			region = len(l)
		}
		for k := 0; k < region; k++ {
			if l[k] == '\t' {
				return nil, 0, 0, 0, 0, errorAt(position{file: file, line: j + 1, column: k + 1}, CodeTabCharacter, "tabs are not allowed outside strings")
			}
			if l[k] != ' ' {
				return nil, 0, 0, 0, 0, withHint(
					errorAt(position{file: file, line: j + 1, column: 1}, CodeTextBlock, "a text-block line is less indented than the closing marks"),
					fmt.Sprintf("every line of the block needs the %d spaces before the closing \"\"\", and this line has %d", closeIndent, k))
			}
		}
		parts = append(parts, l[closeIndent:])
	}
	return parts, closeLine, closeStart, closeEnd, closeIndent, nil
}

func allSpaces(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' {
			return false
		}
	}
	return true
}
