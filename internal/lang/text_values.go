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

// lexTextPieces reads one line's part of a $ text from runes[i:]. A one-line
// text ends at its closing quote; a text block's line (block) ends with the
// line. It returns the tokens and the index after what it read.
func lexTextPieces(file string, line int, runes []rune, i int, block bool, open position, depth int) ([]token, int, error) {
	at := func(i int) position { return position{file: file, line: line, column: i + 1} }
	var tokens []token
	var raw []rune
	start := i
	flush := func() error {
		if len(raw) == 0 {
			return nil
		}
		text := string(raw)
		if !block {
			decoded, err := strconv.Unquote(`"` + text + `"`)
			if err != nil || !utf8.ValidString(decoded) {
				return errorAt(at(start), CodeStringEscape, "invalid string escape or UTF-8")
			}
			text = decoded
		}
		tokens = append(tokens, token{"string", text, at(start), at(i)})
		raw = nil
		return nil
	}
	for i < len(runes) {
		c := runes[i]
		switch {
		case c == '"' && !block:
			if err := flush(); err != nil {
				return nil, 0, err
			}
			return tokens, i + 1, nil
		case c == '\\' && !block:
			if i+1 < len(runes) && (runes[i+1] == '{' || runes[i+1] == '}') {
				return nil, 0, withHint(errorAt(at(i), CodeStringEscape, "a brace has no escape with a backslash"), braceHint)
			}
			if len(raw) == 0 {
				start = i
			}
			raw = append(raw, c)
			if i++; i < len(runes) {
				raw = append(raw, runes[i])
				i++
			}
		case (c == '{' || c == '}') && i+1 < len(runes) && runes[i+1] == c:
			if len(raw) == 0 {
				start = i
			}
			raw = append(raw, c)
			i += 2
		case c == '}':
			return nil, 0, withHint(errorAt(at(i), CodeTextValue, "} closes no value in this text"), braceHint)
		case c == '{':
			if err := flush(); err != nil {
				return nil, 0, err
			}
			end, err := closeTextValue(file, line, runes, i, depth)
			if err != nil {
				return nil, 0, err
			}
			inner := runes[i+1 : end]
			skip := 0
			for skip < len(inner) && inner[skip] == ' ' {
				skip++
			}
			if skip == len(inner) {
				return nil, 0, withHint(errorAt(at(i), CodeTextValue, "there is no value between { and }"), "name a value, as in {count}, or write {{}} for the two braces")
			}
			value, err := lexNested(file, string(inner[skip:]), depth+1)
			if err != nil {
				return nil, 0, shiftDiagnostic(err, line, i+1+skip)
			}
			tokens = append(tokens, token{"$value", "{", at(i), at(i + 1)})
			for _, t := range value {
				switch t.kind {
				case "newline", "eof":
					continue
				}
				t.pos = shiftPosition(t.pos, line, i+1+skip)
				t.end = shiftPosition(t.end, line, i+1+skip)
				tokens = append(tokens, t)
			}
			tokens = append(tokens, token{"$end", "}", at(end), at(end + 1)})
			i = end + 1
		default:
			if len(raw) == 0 {
				start = i
			}
			raw = append(raw, c)
			i++
		}
	}
	if !block {
		return nil, 0, errorAt(open, CodeUnterminatedString, "unterminated string")
	}
	if err := flush(); err != nil {
		return nil, 0, err
	}
	return tokens, i, nil
}

// closeTextValue answers the index of the } that closes the { at runes[i].
// Braces and quotes inside the value's own strings do not count.
func closeTextValue(file string, line int, runes []rune, i, depth int) (int, error) {
	at := func(i int) position { return position{file: file, line: line, column: i + 1} }
	if depth >= 256 {
		return 0, errorAt(at(i), CodeNestingLimit, "delimiter nesting limit exceeded")
	}
	open, braces := i, 0
	unclosed := func() error {
		return withHint(errorAt(at(open), CodeTextValue, "the value that begins here has no closing } on this line"),
			"close it on the same line, or write {{ for a { in the text")
	}
	for i++; i < len(runes); i++ {
		switch c := runes[i]; {
		case c == '#':
			return 0, withHint(errorAt(at(i), CodeTextValue, "a comment cannot stand in a value"), "close the value with } before the #, or put the comment on its own line")
		case c == '{':
			braces++
		case c == '}':
			if braces == 0 {
				return i, nil
			}
			braces--
		case c == '"':
			if i+2 < len(runes) && runes[i+1] == '"' && runes[i+2] == '"' {
				return 0, withHint(errorAt(at(i), CodeTextValue, "a text block cannot stand in a value"), "give the block a name with let first, and put the name here")
			}
			end := -1
			if runes[i-1] == '$' {
				var err error
				if end, err = closeText(file, line, runes, i, depth+1); err != nil {
					return 0, err
				}
			} else {
				end = closeString(runes, i)
			}
			if end < 0 {
				return 0, unclosed()
			}
			i = end
		}
	}
	return 0, unclosed()
}

// closeString answers the index of the quote that closes the plain string
// opened at runes[i], or -1.
func closeString(runes []rune, i int) int {
	for i++; i < len(runes); i++ {
		switch runes[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// closeText is closeString for a text with values, opened by the quote at
// runes[i].
func closeText(file string, line int, runes []rune, i, depth int) (int, error) {
	for i++; i < len(runes); i++ {
		switch c := runes[i]; {
		case c == '\\':
			i++
		case c == '"':
			return i, nil
		case c == '{' && i+1 < len(runes) && runes[i+1] == '{':
			i++
		case c == '{':
			end, err := closeTextValue(file, line, runes, i, depth)
			if err != nil {
				return 0, err
			}
			i = end
		}
	}
	return -1, nil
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

// joinPieces joins the pieces as a balanced tree, so that a long text stays
// far from the nesting limit; the pieces are still worked out from left to
// right. A tree that must be a String and would begin with a value begins
// with the empty text, as Int + Int adds.
func (p *parser) joinPieces(pieces []*expression, text bool, pos, end position) *expression {
	join := func(left, right *expression) *expression {
		return p.checkDepth(&expression{kind: "binary", text: "+", pos: pos, end: end, left: left, right: right})
	}
	if len(pieces) == 1 {
		if text && pieces[0].textValue != (position{}) {
			return join(&expression{kind: "string", pos: pos, end: pos}, pieces[0])
		}
		return pieces[0]
	}
	half := (len(pieces) + 1) / 2
	return join(p.joinPieces(pieces[:half], true, pos, end), p.joinPieces(pieces[half:], len(pieces)-half > 1, pos, end))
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

// dollarText reads a $ text that begins at runes[i] on lines[lineIndex]. It
// returns its tokens, the line it ends on and the index after its end there.
func dollarText(file string, lines []string, lineIndex int, runes []rune, i, depth int) ([]token, int, int, error) {
	pos := position{file: file, line: lineIndex + 1, column: i + 1}
	if !opensBlock(runes, i+1) {
		tokens := []token{{"$open", `$"`, pos, position{file: file, line: lineIndex + 1, column: i + 3}}}
		pieces, next, err := lexTextPieces(file, lineIndex+1, runes, i+2, false, pos, depth)
		if err != nil {
			return nil, 0, 0, err
		}
		tokens = append(tokens, pieces...)
		return append(tokens, token{"$close", `"`, position{file: file, line: lineIndex + 1, column: next}, position{file: file, line: lineIndex + 1, column: next + 1}}), lineIndex, next, nil
	}
	marksEnd, joined := blockMarks(runes, i+4)
	if !blockOpensAlone(runes, marksEnd) {
		return nil, 0, 0, withHint(
			errorAt(pos, CodeTextBlock, "a text block must open alone at the end of its line"),
			`use $"abc" for a one-line string`)
	}
	parts, closeLine, closeIndent, err := scanTextBlock(file, lines, lineIndex, i)
	if err != nil {
		return nil, 0, 0, err
	}
	tokens := []token{{"$open", `$"""`, pos, position{file: file, line: lineIndex + 1, column: i + 5}}}
	for n, part := range parts {
		line := lineIndex + 2 + n
		// The columns are those of the file, so the indentation goes back
		// in front of the line while it is read.
		whole, start := []rune(strings.Repeat(" ", closeIndent)+part), closeIndent
		if joined {
			whole = []rune(strings.TrimRight(string(whole), " "))
			for start < len(whole) && whole[start] == ' ' {
				start++
			}
			start = min(start, len(whole))
		}
		if n > 0 {
			separator := lineBreak(position{file: file, line: line, column: 1})
			if joined {
				separator.text = joinedWith(parts[n-1], part)
			}
			tokens = append(tokens, separator)
		}
		pieces, _, err := lexTextPieces(file, line, whole, start, true, pos, depth)
		if err != nil {
			return nil, 0, 0, err
		}
		tokens = append(tokens, pieces...)
	}
	end := position{file: file, line: closeLine + 1, column: closeIndent + 4}
	return append(tokens, token{"$close", `"""`, position{file: file, line: closeLine + 1, column: closeIndent + 1}, end}), closeLine, closeIndent + 3, nil
}

// opensBlock reports three quotes at runes[i].
func opensBlock(runes []rune, i int) bool {
	return i+2 < len(runes) && runes[i] == '"' && runes[i+1] == '"' && runes[i+2] == '"'
}

// blockMarks answers where a block's opening marks end, and whether a > behind
// the quotes, whose end is i, joins its lines (#527).
func blockMarks(runes []rune, i int) (int, bool) {
	if i < len(runes) && runes[i] == '>' {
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

// blockOpensAlone reports that nothing but spaces or a comment follows a
// block's opening marks.
func blockOpensAlone(runes []rune, i int) bool {
	for i < len(runes) && runes[i] == ' ' {
		i++
	}
	return i >= len(runes) || runes[i] == '#'
}
