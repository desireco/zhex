package lang

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Texts with values (#518): $"..." and $""" take {expression} inside. The
// lexer gives a flat run of tokens, so everything that reads tokens sees the
// names inside too:
//
//	$open, then "string" pieces and $value ... $end groups, then $close
//
// No name can have such a kind as its text, which parser.at compares too.
// The parser joins the pieces with "+", so every target compiles them
// without knowing about them.

const braceHint = "write {{ for { and }} for }"

// lexTextPieces reads one line's part of a $ text from line[bi:] starting at
// 0-based rune column col. A one-line text ends at its closing quote; a text
// block's line (block) ends with the line. It returns the tokens and the byte
// index and rune column after what it read.
func lexTextPieces(file string, lineNum int, line string, bi, col int, block bool, open position, depth int) ([]token, int, int, error) {
	at := func(c int) position { return position{file: file, line: lineNum, column: c + 1} }
	var tokens []token
	var buf []byte
	useBuf := false
	hasEscape := false
	startBi := bi
	startCol := col
	flush := func() error {
		var text string
		if useBuf {
			if len(buf) == 0 {
				return nil
			}
			text = string(buf)
		} else {
			if bi == startBi {
				return nil
			}
			text = line[startBi:bi]
		}
		if !block && hasEscape {
			decoded, err := strconv.Unquote(`"` + text + `"`)
			if err != nil || !utf8.ValidString(decoded) {
				return errorAt(at(startCol), CodeStringEscape, "invalid string escape or UTF-8")
			}
			text = decoded
		}
		tokens = append(tokens, token{"string", text, at(startCol), at(col)})
		buf = buf[:0]
		useBuf = false
		hasEscape = false
		return nil
	}
	for bi < len(line) {
		b := line[bi]
		switch {
		case b == '"' && !block:
			if err := flush(); err != nil {
				return nil, 0, 0, err
			}
			return tokens, bi + 1, col + 1, nil
		case b == '\\' && !block:
			if bi+1 < len(line) && (line[bi+1] == '{' || line[bi+1] == '}') {
				return nil, 0, 0, withHint(errorAt(at(col), CodeStringEscape, "a brace has no escape with a backslash"), braceHint)
			}
			if !useBuf && bi == startBi {
				startCol = col
			}
			hasEscape = true
			if useBuf {
				buf = append(buf, '\\')
			}
			bi++
			col++
			if bi < len(line) {
				w := 1
				if line[bi] >= utf8.RuneSelf {
					_, w = utf8.DecodeRuneInString(line[bi:])
				}
				if useBuf {
					buf = append(buf, line[bi:bi+w]...)
				}
				bi += w
				col++
			}
		case (b == '{' || b == '}') && bi+1 < len(line) && line[bi+1] == b:
			if !useBuf {
				if bi == startBi {
					startCol = col
				} else {
					buf = append(buf[:0], line[startBi:bi]...)
				}
				useBuf = true
			}
			buf = append(buf, b)
			bi += 2
			col += 2
		case b == '}':
			return nil, 0, 0, withHint(errorAt(at(col), CodeTextValue, "} closes no value in this text"), braceHint)
		case b == '{':
			if err := flush(); err != nil {
				return nil, 0, 0, err
			}
			endBi, endCol, err := closeTextValueStr(file, lineNum, line, bi, col, depth)
			if err != nil {
				return nil, 0, 0, err
			}
			inner := line[bi+1 : endBi]
			skip := 0
			for skip < len(inner) && inner[skip] == ' ' {
				skip++
			}
			if skip == len(inner) {
				return nil, 0, 0, withHint(errorAt(at(col), CodeTextValue, "there is no value between { and }"), "name a value, as in {count}, or write {{}} for the two braces")
			}
			value, err := lexNested(file, inner[skip:], depth+1)
			if err != nil {
				return nil, 0, 0, shiftDiagnostic(err, lineNum, col+1+skip)
			}
			tokens = append(tokens, token{"$value", "{", at(col), at(col + 1)})
			for _, t := range value {
				switch t.kind {
				case "newline", "eof":
					continue
				}
				t.pos = shiftPosition(t.pos, lineNum, col+1+skip)
				t.end = shiftPosition(t.end, lineNum, col+1+skip)
				tokens = append(tokens, t)
			}
			tokens = append(tokens, token{"$end", "}", at(endCol), at(endCol + 1)})
			bi = endBi + 1
			col = endCol + 1
			startBi = bi
			startCol = col
		default:
			if !useBuf && bi == startBi {
				startCol = col
			}
			w := 1
			if b >= utf8.RuneSelf {
				_, w = utf8.DecodeRuneInString(line[bi:])
			}
			if useBuf {
				buf = append(buf, line[bi:bi+w]...)
			}
			bi += w
			col++
		}
	}
	if !block {
		return nil, 0, 0, errorAt(open, CodeUnterminatedString, "unterminated string")
	}
	if err := flush(); err != nil {
		return nil, 0, 0, err
	}
	return tokens, bi, col, nil
}

// closeTextValueStr answers the byte index and 0-based rune column of the } that
// closes the { at line[bi]. Braces and quotes inside the value's own strings
// do not count.
func closeTextValueStr(file string, lineNum int, line string, bi, col, depth int) (int, int, error) {
	at := func(c int) position { return position{file: file, line: lineNum, column: c + 1} }
	if depth >= 256 {
		return 0, 0, errorAt(at(col), CodeNestingLimit, "delimiter nesting limit exceeded")
	}
	openCol, braces := col, 0
	unclosed := func() error {
		return withHint(errorAt(at(openCol), CodeTextValue, "the value that begins here has no closing } on this line"),
			"close it on the same line, or write {{ for a { in the text")
	}
	bi++
	col++
	for bi < len(line) {
		b := line[bi]
		if b >= utf8.RuneSelf {
			_, w := utf8.DecodeRuneInString(line[bi:])
			bi += w
			col++
			continue
		}
		switch b {
		case '#':
			return 0, 0, withHint(errorAt(at(col), CodeTextValue, "a comment cannot stand in a value"), "close the value with } before the #, or put the comment on its own line")
		case '{':
			braces++
			bi++
			col++
		case '}':
			if braces == 0 {
				return bi, col, nil
			}
			braces--
			bi++
			col++
		case '"':
			if bi+2 < len(line) && line[bi+1] == '"' && line[bi+2] == '"' {
				return 0, 0, withHint(errorAt(at(col), CodeTextValue, "a text block cannot stand in a value"), "give the block a name with let first, and put the name here")
			}
			var endBi, endCol int
			if line[bi-1] == '$' {
				var err error
				if endBi, endCol, err = closeTextStr(file, lineNum, line, bi, col, depth+1); err != nil {
					return 0, 0, err
				}
			} else {
				endBi, endCol = closeStringStr(line, bi, col)
			}
			if endBi < 0 {
				return 0, 0, unclosed()
			}
			bi = endBi + 1
			col = endCol + 1
		default:
			bi++
			col++
		}
	}
	return 0, 0, unclosed()
}

// closeStringStr answers the byte index and 0-based rune column of the quote that
// closes the plain string opened at line[bi], or -1.
func closeStringStr(line string, bi, col int) (int, int) {
	bi++
	col++
	for bi < len(line) {
		b := line[bi]
		if b == '\\' {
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
		if b == '"' {
			return bi, col
		}
		if b < utf8.RuneSelf {
			bi++
		} else {
			_, w := utf8.DecodeRuneInString(line[bi:])
			bi += w
		}
		col++
	}
	return -1, 0
}

// closeTextStr is closeStringStr for a text with values, opened by the quote at
// line[bi].
func closeTextStr(file string, lineNum int, line string, bi, col, depth int) (int, int, error) {
	bi++
	col++
	for bi < len(line) {
		b := line[bi]
		if b == '\\' {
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
		if b == '"' {
			return bi, col, nil
		}
		if b == '{' && bi+1 < len(line) && line[bi+1] == '{' {
			bi += 2
			col += 2
			continue
		}
		if b == '{' {
			endBi, endCol, err := closeTextValueStr(file, lineNum, line, bi, col, depth)
			if err != nil {
				return 0, 0, err
			}
			bi = endBi + 1
			col = endCol + 1
			continue
		}
		if b < utf8.RuneSelf {
			bi++
		} else {
			_, w := utf8.DecodeRuneInString(line[bi:])
			bi += w
		}
		col++
	}
	return -1, 0, nil
}

// closeText answers the rune index of the quote that closes a $ text opened at
// runes[i], or -1. Used by the formatter.
func closeText(file string, line int, runes []rune, i, depth int) (int, error) {
	endBi, endCol, err := closeTextStr(file, line, string(runes[i:]), 0, 0, depth)
	if err != nil || endBi < 0 {
		return -1, err
	}
	return i + endCol, nil
}

func shiftPosition(p position, line, columns int) position {
	if p.line != 1 {
		return p
	}
	p.line, p.column = line, p.column+columns
	return p
}

// shiftDiagnostic moves an error of a value's own source to where the value
// stands in the file.
func shiftDiagnostic(err error, line, columns int) error {
	if d, ok := err.(*diagnostic); ok {
		d.pos = shiftPosition(d.pos, line, columns)
		d.spanStart = shiftPosition(d.spanStart, line, columns)
		d.spanEnd = shiftPosition(d.spanEnd, line, columns)
	}
	return err
}

// textWithValues parses a $ text whose text-open token is next, and joins
// its pieces with "+".
func (p *parser) textWithValues() *expression {
	open := p.take()
	var pieces []*expression
	for !p.at("$close") {
		if p.current().kind == "string" {
			t := p.take()
			if n := len(pieces); n > 0 && pieces[n-1].kind == "string" && pieces[n-1].textValue == (position{}) {
				pieces[n-1].text += t.text
				pieces[n-1].end = t.end
				continue
			}
			pieces = append(pieces, &expression{kind: "string", text: t.text, pos: t.pos, end: t.end})
			continue
		}
		p.require("$value")
		first := p.current().pos
		x := p.oneLineCatch(p.expression(0))
		x = p.inlinePipeFlow(x, false)
		if p.current().kind != "$end" {
			panic(errorAt(p.current().pos, CodeExpectedToken, "expected } after the value, found %q", foundText(p.current())))
		}
		p.take()
		x.textValue = first
		pieces = append(pieces, x)
	}
	close := p.take()
	if len(pieces) == 0 {
		return &expression{kind: "string", pos: open.pos, end: close.end}
	}
	x := p.joinPieces(pieces, true, open.pos, close.end)
	x.pos, x.end = open.pos, close.end
	return x
}

func (p *parser) joinTextPair(left, right *expression, pos, end position) *expression {
	return p.checkDepth(&expression{kind: "binary", text: "+", pos: pos, end: end, left: left, right: right})
}

// joinPieces joins the pieces as a balanced tree, so that a long text stays
// far from the nesting limit; the pieces are still worked out from left to
// right. A tree that must be a String and would begin with a value begins
// with the empty text, as Int + Int adds.
func (p *parser) joinPieces(pieces []*expression, text bool, pos, end position) *expression {
	if len(pieces) == 1 {
		if text && pieces[0].textValue != (position{}) {
			return p.joinTextPair(&expression{kind: "string", pos: pos, end: pos}, pieces[0], pos, end)
		}
		return pieces[0]
	}
	half := (len(pieces) + 1) / 2
	return p.joinTextPair(p.joinPieces(pieces[:half], true, pos, end), p.joinPieces(pieces[half:], len(pieces)-half > 1, pos, end), pos, end)
}

// textValueError refuses a value in a text that is neither a String nor an
// Int, at the value itself. x is a "+" with its operand types.
func textValueError(x *expression, left, right valueType) error {
	for _, side := range []struct {
		value *expression
		typ   valueType
	}{{x.left, left}, {x.right, right}} {
		if side.value.textValue == (position{}) || side.typ == stringType || side.typ == intType {
			continue
		}
		hint := tryHint(side.typ)
		if hint == "" {
			hint = "make a String of it first, such as with a word or an if that answers one"
		}
		return withHint(errorAt(side.value.textValue, CodeTextValue, "%s", narrated(fmt.Sprintf("a value in a text must have type String or Int, found %s", side.typ), narrate(side.value))), hint)
	}
	return nil
}

// lineBreak stands between the lines of a text block.
func lineBreak(pos position) token { return token{"string", "\n", pos, pos} }

// dollarText reads a $ text that begins at line[bi] (rune column col) on
// lineIndex. It returns its tokens, the line it ends on with its byte bounds
// in source, and the byte index and rune column after its end there.
func dollarText(file, source string, lineIndex, lineStart, lineEnd int, line string, bi, col, depth int) ([]token, int, int, int, int, int, error) {
	pos := position{file: file, line: lineIndex + 1, column: col + 1}
	if !opensBlockStr(line, bi+1) {
		tokens := []token{{"$open", `$"`, pos, position{file: file, line: lineIndex + 1, column: col + 3}}}
		pieces, nextBi, nextCol, err := lexTextPieces(file, lineIndex+1, line, bi+2, col+2, false, pos, depth)
		if err != nil {
			return nil, 0, 0, 0, 0, 0, err
		}
		tokens = append(tokens, pieces...)
		return append(tokens, token{"$close", `"`, position{file: file, line: lineIndex + 1, column: nextCol}, position{file: file, line: lineIndex + 1, column: nextCol + 1}}), lineIndex, lineStart, lineEnd, nextBi, nextCol, nil
	}
	marksEnd, joined := blockMarksStr(line, bi+4)
	if !blockOpensAloneStr(line, marksEnd) {
		return nil, 0, 0, 0, 0, 0, withHint(
			errorAt(pos, CodeTextBlock, "a text block must open alone at the end of its line"),
			`use $"abc" for a one-line string`)
	}
	parts, closeLine, closeStart, closeEnd, closeIndent, err := scanTextBlock(file, source, lineIndex, lineEnd, col)
	if err != nil {
		return nil, 0, 0, 0, 0, 0, err
	}
	tokens := []token{{"$open", `$"""`, pos, position{file: file, line: lineIndex + 1, column: col + 5}}}
	for n, part := range parts {
		lineNum := lineIndex + 2 + n
		text := part
		startBi, startCol := 0, closeIndent
		if joined {
			text = strings.TrimRight(text, " ")
			for startBi < len(text) && text[startBi] == ' ' {
				startBi++
			}
			startCol = closeIndent + startBi
		}
		if n > 0 {
			separator := lineBreak(position{file: file, line: lineNum, column: 1})
			if joined {
				separator.text = joinedWith(parts[n-1], part)
			}
			tokens = append(tokens, separator)
		}
		pieces, _, _, err := lexTextPieces(file, lineNum, text, startBi, startCol, true, pos, depth)
		if err != nil {
			return nil, 0, 0, 0, 0, 0, err
		}
		tokens = append(tokens, pieces...)
	}
	end := position{file: file, line: closeLine + 1, column: closeIndent + 4}
	return append(tokens, token{"$close", `"""`, position{file: file, line: closeLine + 1, column: closeIndent + 1}, end}), closeLine, closeStart, closeEnd, closeIndent + 3, closeIndent + 3, nil
}

// opensBlock reports three quotes at runes[i].
func opensBlock(runes []rune, i int) bool {
	return i+2 < len(runes) && runes[i] == '"' && runes[i+1] == '"' && runes[i+2] == '"'
}

// opensBlockStr reports three quotes at s[i].
func opensBlockStr(s string, i int) bool {
	return i+2 < len(s) && s[i] == '"' && s[i+1] == '"' && s[i+2] == '"'
}

// blockMarksStr answers where a block's opening marks end, and whether a >
// behind the quotes, whose end is i, joins its lines (#527).
func blockMarksStr(s string, i int) (int, bool) {
	if i < len(s) && s[i] == '>' {
		return i + 1, true
	}
	return i, false
}

// joinedWith is what stands between two lines of a joined block: a space
// inside a paragraph, and a line break beside an empty line. So a paragraph,
// an empty line and a paragraph give one\n\ntwo, and two empty lines between
// them one\n\n\ntwo.
func joinedWith(before, after string) string {
	if before == "" || after == "" {
		return "\n"
	}
	return " "
}

// joinLines is the text of a joined block without values.
func joinLines(lines []string) string {
	var out strings.Builder
	for i, line := range lines {
		if i > 0 {
			out.WriteString(joinedWith(lines[i-1], line))
		}
		out.WriteString(strings.Trim(line, " "))
	}
	return out.String()
}

// blockOpensAloneStr reports that nothing but spaces or a comment follows a
// block's opening marks.
func blockOpensAloneStr(s string, i int) bool {
	for i < len(s) && s[i] == ' ' {
		i++
	}
	return i >= len(s) || s[i] == '#'
}
