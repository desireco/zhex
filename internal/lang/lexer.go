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

func lex(file, source string) ([]token, error) { return lexNested(file, source, 0) }

// lexNested is lex for a value inside a text, depth texts deep.
func lexNested(file, source string, depth int) ([]token, error) {
	var tokens []token
	type delimiter struct {
		open rune
		pos  position
	}
	var delimiters []delimiter
	indent := 0
	lines := strings.Split(source, "\n")
	for lineIndex := 0; lineIndex < len(lines); lineIndex++ {
		line := lines[lineIndex]
		pos := position{file: file, line: lineIndex + 1, column: 1}
		if !utf8.ValidString(line) {
			return nil, errorAt(pos, CodeSourceUTF8, "source must be valid UTF-8")
		}
		line = strings.TrimSuffix(line, "\r")
		runes := []rune(line)
		i := 0
		for i < len(runes) && runes[i] == ' ' {
			i++
		}
		if i < len(runes) && runes[i] == '\t' {
			return nil, errorAt(position{file: file, line: lineIndex + 1, column: i + 1}, CodeTabCharacter, "tabs are not allowed outside strings")
		}
		if i == len(runes) || runes[i] == '#' {
			continue
		}
		if len(delimiters) == 0 {
			if i%4 != 0 || i > indent+4 {
				return nil, errorAt(pos, CodeIndentation, "indentation must use four spaces per level")
			}
			if i > indent {
				tokens = append(tokens, token{kind: "indent", pos: pos})
			}
			for level := indent; level > i; level -= 4 {
				tokens = append(tokens, token{kind: "dedent", pos: pos})
			}
			indent = i
		}
		for i < len(runes) {
			pos = position{file: file, line: lineIndex + 1, column: i + 1}
			c := runes[i]
			if c == ' ' {
				i++
				continue
			}
			if c == '#' {
				break
			}
			if c == '\t' {
				return nil, errorAt(pos, CodeTabCharacter, "tabs are not allowed outside strings")
			}
			start := i
			if nameStart(c) {
				i++
				for i < len(runes) {
					if namePart(runes[i]) {
						i++
						continue
					}
					if (runes[i] == '-' || runes[i] == '.') && i+1 < len(runes) && nameStart(runes[i+1]) {
						i += 2
						continue
					}
					break
				}
				tokens = append(tokens, token{"name", string(runes[start:i]), pos, position{file: file, line: lineIndex + 1, column: i + 1}})
				continue
			}
			// A dot that starts a name continues a postfix field chain
			// (bytes[0].x); a dot anywhere else is an unexpected character.
			if c == '.' && i+2 < len(runes) && runes[i+1] == '.' && runes[i+2] == '.' {
				i += 3
				end := position{file: file, line: lineIndex + 1, column: i + 1}
				tokens = append(tokens, token{kind: "...", text: "...", pos: pos, end: end})
				continue
			}
			if c == '.' && i+1 < len(runes) && nameStart(runes[i+1]) {
				i += 2
				for i < len(runes) {
					if namePart(runes[i]) {
						i++
						continue
					}
					if (runes[i] == '-' || runes[i] == '.') && i+1 < len(runes) && nameStart(runes[i+1]) {
						i += 2
						continue
					}
					break
				}
				tokens = append(tokens, token{"field", string(runes[start+1 : i]), pos, position{file: file, line: lineIndex + 1, column: i + 1}})
				continue
			}
			if c >= '0' && c <= '9' {
				i++
				// Base prefixes: 0x/0X hex, 0o/0O octal, 0b/0B binary
				// (#346); everything else is plain decimal.
				base := 0
				if c == '0' && i < len(runes) {
					switch p := runes[i]; {
					case p == 'x' || p == 'X':
						base = 16
					case p == 'o' || p == 'O':
						base = 8
					case p == 'b' || p == 'B':
						base = 2
					}
					if base != 0 {
						i++
					}
				}
				validDigit := func(r rune) bool {
					switch base {
					case 16:
						return r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
					case 8:
						return r >= '0' && r <= '7'
					case 2:
						return r == '0' || r == '1'
					default:
						return r >= '0' && r <= '9'
					}
				}
				// For a prefixed literal the leading 0 is the prefix, not a
				// digit; decimal counts it (the loop below never re-counts c),
				// so digits stays 0 past a prefix and firstWasUnderscore
				// distinguishes a separator directly after the prefix.
				digits, lastWasUnderscore, firstWasUnderscore, doubleUnderscore := 0, false, false, false
				if base == 0 {
					digits = 1
				}
				for i < len(runes) {
					r := runes[i]
					if validDigit(r) {
						digits++
						lastWasUnderscore = false
						i++
						continue
					}
					if r == '_' {
						if lastWasUnderscore {
							doubleUnderscore = true
						}
						if digits == 0 && !firstWasUnderscore {
							firstWasUnderscore = true
						}
						lastWasUnderscore = true
						i++
						continue
					}
					break
				}
				text := string(runes[start:i])
				bad := func(col int, hint, format string, args ...any) error {
					return withHint(errorAt(position{file: file, line: lineIndex + 1, column: col}, CodeIntegerLiteral, format, args...), hint)
				}
				const (
					sepHint  = "write separators between digits, as in 1_000_000, 0o600, or 0b1010_0101"
					baseHint = "write hex as 0xFF, octal as 0o600, or binary as 0b1010_0101"
				)
				switch {
				case i < len(runes) && isAlphanumeric(runes[i]):
					return nil, bad(i+1, baseHint, "invalid digit %q in integer literal %q", string(runes[i]), string(runes[start:i+1]))
				case doubleUnderscore:
					return nil, bad(start+1, sepHint, "integer literal %q has consecutive digit separators", text)
				case firstWasUnderscore:
					return nil, bad(start+1, sepHint, "integer literal %q has a separator right after the base prefix", text)
				case base != 0 && digits == 0:
					return nil, bad(start+1, baseHint, "integer literal %q has no digits after the base prefix", text)
				case lastWasUnderscore:
					return nil, bad(start+1, sepHint, "integer literal %q ends with a digit separator", text)
				}
				tokens = append(tokens, token{"number", text, pos, position{file: file, line: lineIndex + 1, column: i + 1}})
				continue
			}
			if c == '$' && i+1 < len(runes) && runes[i+1] == '"' {
				text, endLine, next, err := dollarText(file, lines, lineIndex, runes, i, depth)
				if err != nil {
					return nil, err
				}
				tokens = append(tokens, text...)
				if endLine != lineIndex {
					lineIndex = endLine
					line = strings.TrimSuffix(lines[lineIndex], "\r")
					runes = []rune(line)
				}
				i = next
				continue
			}
			if opensBlock(runes, i) {
				marksEnd, joined := blockMarks(runes, i+3)
				// A text block opens at """ when nothing but spaces or a
				// comment follows on its line (#507).
				if !blockOpensAlone(runes, marksEnd) {
					return nil, withHint(
						errorAt(pos, CodeTextBlock, "a text block must open alone at the end of its line"),
						`use "abc" for a one-line string`)
				}
				parts, closeLine, closeIndent, err := scanTextBlock(file, lines, lineIndex, i)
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
				line = strings.TrimSuffix(lines[lineIndex], "\r")
				runes = []rune(line)
				i = closeIndent + 3
				continue
			}
			if c == '"' {
				i++
				for i < len(runes) && runes[i] != '"' {
					if runes[i] == '\\' {
						i++
					}
					i++
				}
				if i >= len(runes) {
					return nil, errorAt(pos, CodeUnterminatedString, "unterminated string")
				}
				i++
				decoded, err := strconv.Unquote(string(runes[start:i]))
				if err != nil || !utf8.ValidString(decoded) {
					return nil, errorAt(pos, CodeStringEscape, "invalid string escape or UTF-8")
				}
				tokens = append(tokens, token{"string", decoded, pos, position{file: file, line: lineIndex + 1, column: i + 1}})
				continue
			}
			if i+1 < len(runes) {
				pair := string(runes[i : i+2])
				if pair == "->" || pair == "==" || pair == "!=" || pair == "<=" || pair == ">=" || pair == "|>" || pair == "+=" || pair == "-=" {
					i += 2
					end := position{file: file, line: lineIndex + 1, column: i + 1}
					tokens = append(tokens, token{kind: pair, text: pair, pos: pos, end: end})
					continue
				}
			}
			if strings.ContainsRune("()[]{}+-*/%<>=:,", c) {
				if strings.ContainsRune("([{", c) {
					if len(delimiters) >= 256 {
						return nil, errorAt(pos, CodeNestingLimit, "delimiter nesting limit exceeded")
					}
					delimiters = append(delimiters, delimiter{open: c, pos: pos})
				} else if strings.ContainsRune(")]}", c) && len(delimiters) > 0 {
					last := delimiters[len(delimiters)-1]
					expected := matchingDelimiter(last.open)
					if c != expected {
						return nil, errorAt(pos, CodeExpectedToken, "expected %s, found %q", string(expected), string(c))
					}
					delimiters = delimiters[:len(delimiters)-1]
				}
				i++
				end := position{file: file, line: lineIndex + 1, column: i + 1}
				tokens = append(tokens, token{kind: string(c), text: string(c), pos: pos, end: end})
				continue
			}
			return nil, errorAt(pos, CodeUnexpectedCharacter, "unexpected character %q", c)
		}
		if len(delimiters) == 0 {
			tokens = append(tokens, token{kind: "newline", pos: position{file: file, line: lineIndex + 1, column: len(runes) + 1}})
		}
	}
	if len(delimiters) > 0 {
		last := delimiters[len(delimiters)-1]
		return nil, errorAt(last.pos, CodeUnclosedDelimiter, "unclosed delimiter %q", string(last.open))
	}
	end := position{file: file, line: len(lines), column: 1}
	for ; indent > 0; indent -= 4 {
		tokens = append(tokens, token{kind: "dedent", pos: end})
	}
	tokens = append(tokens, token{kind: "eof", pos: end})
	return tokens, nil
}

func matchingDelimiter(open rune) rune {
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

func nameStart(c rune) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' }
func namePart(c rune) bool  { return nameStart(c) || c >= '0' && c <= '9' }

// scanTextBlock reads a text block's lines after an opening """ on line
// opener at column openerCol+1 (#507). The block ends at the first line
// that has nothing but spaces or tabs before """; the spaces in front of
// the closing marks are taken from the front of every line, and nothing
// inside is escaped. It returns the lines of the text, the closing line's
// index, and the closing indentation.
func scanTextBlock(file string, lines []string, opener int, openerCol int) ([]string, int, int, error) {
	closeLine, closeIndent := -1, 0
	for j := opener + 1; j < len(lines); j++ {
		if !utf8.ValidString(lines[j]) {
			return nil, 0, 0, errorAt(position{file: file, line: j + 1, column: 1}, CodeSourceUTF8, "source must be valid UTF-8")
		}
		l := strings.TrimSuffix(lines[j], "\r")
		s, tab := 0, -1
		for s < len(l) && (l[s] == ' ' || l[s] == '\t') {
			if l[s] == '\t' && tab < 0 {
				tab = s
			}
			s++
		}
		if s == len(l) {
			continue // a line of only spaces is content, never the closing line
		}
		if strings.HasPrefix(l[s:], `"""`) {
			closeLine, closeIndent = j, s
			if tab >= 0 {
				return nil, 0, 0, errorAt(position{file: file, line: j + 1, column: tab + 1}, CodeTabCharacter, "tabs are not allowed outside strings")
			}
			break
		}
	}
	if closeLine < 0 {
		return nil, 0, 0, withHint(
			errorAt(position{file: file, line: opener + 1, column: openerCol + 1}, CodeUnterminatedTextBlock, "unterminated text block"),
			`close the block with a line holding only spaces and """`)
	}
	var parts []string
	for j := opener + 1; j < closeLine; j++ {
		l := strings.TrimSuffix(lines[j], "\r")
		if strings.Trim(l, " ") == "" {
			parts = append(parts, "") // a line of only spaces is an empty line
			continue
		}
		runes := []rune(l)
		region := closeIndent
		if region > len(runes) {
			region = len(runes)
		}
		for k := 0; k < region; k++ {
			if runes[k] == '\t' {
				return nil, 0, 0, errorAt(position{file: file, line: j + 1, column: k + 1}, CodeTabCharacter, "tabs are not allowed outside strings")
			}
			if runes[k] != ' ' {
				return nil, 0, 0, withHint(
					errorAt(position{file: file, line: j + 1, column: 1}, CodeTextBlock, "a text-block line is less indented than the closing marks"),
					fmt.Sprintf("every line of the block needs the %d spaces before the closing \"\"\", and this line has %d", closeIndent, k))
			}
		}
		parts = append(parts, l[closeIndent:])
	}
	return parts, closeLine, closeIndent, nil
}

// isAlphanumeric reports whether r is an ASCII letter or digit — the
// characters that may follow a scanned integer literal only as an invalid
// extra digit (0o8, 0xG).
func isAlphanumeric(c rune) bool {
	return c >= '0' && c <= '9' || nameStart(c) && c != '_'
}
