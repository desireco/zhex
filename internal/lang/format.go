package lang

import (
	"strings"
)

// Format formats Zhex source code into canonical style. It validates syntax
// first using parse so invalid code returns the normal annotated diagnostic
// without being modified.
func Format(file, source string) (string, error) {
	if _, err := parse(file, source); err != nil {
		return "", annotate(err, source)
	}

	normalized := strings.ReplaceAll(source, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")

	// Scan every line once first. A generic type may span lines inside open
	// delimiters, so type angles are matched over one flattened token
	// stream for the whole file, and each line below formats its own
	// reclassified slice of that stream. Every line break joins the stream
	// as a sentinel: "eol-open" while a delimiter is open (the parse
	// continues there, so a match may cross), "eol" otherwise (a hard stop,
	// keeping single-line types and statement tails as they were).
	type scannedLine struct {
		blank   bool
		text    string // verbatim text for blank and comment-only lines
		lead    string
		comment string
		// verbatim marks a line of a text block's body, emitted exactly as
		// written (a block's text must not change).
		verbatim bool
		start    int // flattened token range [start:end)
		end      int
	}
	scanned := make([]scannedLine, 0, len(rawLines))
	var flat []fmtToken
	var openDelims []rune
	inBlock := false
	for _, rawLine := range rawLines {
		line := strings.TrimSuffix(rawLine, "\r")
		if inBlock {
			s := 0
			for s < len(line) && (line[s] == ' ' || line[s] == '\t') {
				s++
			}
			if !strings.HasPrefix(line[s:], `"""`) {
				// A body line: nothing inside a block changes, not even a
				// blank one, so it is never collapsed away.
				scanned = append(scanned, scannedLine{verbatim: true, text: line})
				flat = append(flat, fmtToken{kind: eolSentinel(len(openDelims))})
				continue
			}
			inBlock = false
			toks, comment := scanFormatLine(line[s+3:])
			toks = append([]fmtToken{{kind: "string", text: `"""`}}, toks...)
			// The closing marks may stand before the marks of the next block.
			inBlock = opensBlockLine(toks[1:])
			for _, tok := range toks {
				switch tok.kind {
				case "(", "[", "{":
					openDelims = append(openDelims, rune(tok.kind[0]))
				case ")", "]", "}":
					if len(openDelims) > 0 {
						openDelims = openDelims[:len(openDelims)-1]
					}
				}
			}
			scanned = append(scanned, scannedLine{lead: line[:s], comment: comment, start: len(flat), end: len(flat) + len(toks)})
			flat = append(flat, toks...)
			flat = append(flat, fmtToken{kind: eolSentinel(len(openDelims))})
			continue
		}
		trimmedRight := strings.TrimRight(line, " \t")
		if trimmedRight == "" {
			scanned = append(scanned, scannedLine{blank: true})
			flat = append(flat, fmtToken{kind: eolSentinel(len(openDelims))})
			continue
		}

		i := 0
		for i < len(trimmedRight) && trimmedRight[i] == ' ' {
			i++
		}
		lead := trimmedRight[:i]
		rest := trimmedRight[i:]

		// Full-line comments (# and ## doc comments) are preserved verbatim
		// apart from trimmed trailing whitespace.
		if strings.HasPrefix(rest, "#") {
			scanned = append(scanned, scannedLine{blank: true, text: lead + rest})
			flat = append(flat, fmtToken{kind: eolSentinel(len(openDelims))})
			continue
		}

		toks, comment := scanFormatLine(rest)
		inBlock = opensBlockLine(toks) // the block's body follows, verbatim
		for _, tok := range toks {
			switch tok.kind {
			case "(", "[", "{":
				openDelims = append(openDelims, rune(tok.kind[0]))
			case ")", "]", "}":
				if len(openDelims) > 0 {
					openDelims = openDelims[:len(openDelims)-1]
				}
			}
		}
		scanned = append(scanned, scannedLine{lead: lead, comment: comment, start: len(flat), end: len(flat) + len(toks)})
		flat = append(flat, toks...)
		flat = append(flat, fmtToken{kind: eolSentinel(len(openDelims))})
	}
	markTypeAngles(flat)

	var out []string
	var delims []rune
	prevExprEnd := false

	for _, sl := range scanned {
		if sl.verbatim {
			out = append(out, sl.text)
			continue
		}
		if sl.blank {
			if sl.text == "" {
				if len(out) > 0 && out[len(out)-1] != "" {
					out = append(out, "")
				}
			} else {
				out = append(out, sl.text)
			}
			continue
		}

		toks := flat[sl.start:sl.end]
		if len(toks) == 0 {
			if sl.comment != "" {
				out = append(out, sl.lead+sl.comment)
			}
			continue
		}

		// Classify unary '-', slice ':', and track open delimiters across lines.
		startInDelim := len(delims) > 0
		for idx := range toks {
			t := &toks[idx]
			switch t.kind {
			case "(", "[", "{":
				delims = append(delims, rune(t.kind[0]))
			case ")", "]", "}":
				if len(delims) > 0 {
					delims = delims[:len(delims)-1]
				}
			case ":":
				if len(delims) > 0 && delims[len(delims)-1] == '[' {
					t.kind = "slice:"
				}
			case "-":
				if idx == 0 {
					if !startInDelim || !prevExprEnd {
						t.kind = "unary-"
					}
				} else if !endsExpression(toks[idx-1]) || toks[idx-1].text == "is" && idx > 1 && endsExpression(toks[idx-2]) {
					t.kind = "unary-"
				}
			}
		}

		if len(delims) > 0 {
			prevExprEnd = endsExpression(toks[len(toks)-1])
		} else {
			prevExprEnd = false
		}

		formatted := formatLineTokens(toks)
		if sl.comment != "" {
			formatted += " " + sl.comment
		}
		out = append(out, sl.lead+formatted)
	}

	// Trim trailing blank lines.
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return "", nil
	}
	return strings.Join(out, "\n") + "\n", nil
}

// FormatSource formats Zhex source code using "<input>" as the file name.
func FormatSource(source string) (string, error) {
	return Format("<input>", source)
}

// opensBlockLine reports a line whose last token opens a text block.
func opensBlockLine(toks []fmtToken) bool {
	if len(toks) == 0 {
		return false
	}
	last := toks[len(toks)-1].text
	return last == `"""` || last == `$"""` || last == `""">` || last == `$""">`
}

type fmtToken struct {
	kind string
	text string
}

// scanFormatLine tokenizes a single non-comment code line, preserving raw
// string literals verbatim and separating any trailing inline # comment.
func scanFormatLine(line string) ([]fmtToken, string) {
	runes := []rune(line)
	var toks []fmtToken
	var comment string
	i := 0
	for i < len(runes) {
		c := runes[i]
		if c == ' ' {
			i++
			continue
		}
		if c == '#' {
			comment = strings.TrimRight(string(runes[i:]), " \t")
			break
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
			toks = append(toks, fmtToken{kind: "name", text: string(runes[start:i])})
			continue
		}
		if c == '.' && i+2 < len(runes) && runes[i+1] == '.' && runes[i+2] == '.' {
			i += 3
			toks = append(toks, fmtToken{kind: "...", text: "..."})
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
			toks = append(toks, fmtToken{kind: "field", text: string(runes[start:i])})
			continue
		}
		if c >= '0' && c <= '9' {
			i++
			// Base prefixes mirror the lexer (#346): the number token
			// carries its prefix and separators verbatim so a formatted
			// line keeps 0x, 0o, 0b, and _ spellings unchanged.
			base := 0
			if c == '0' && i < len(runes) {
				switch p := runes[i]; {
				case p == 'x' || p == 'X':
					base, i = 16, i+1
				case p == 'o' || p == 'O':
					base, i = 8, i+1
				case p == 'b' || p == 'B':
					base, i = 2, i+1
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
			for i < len(runes) && (validDigit(runes[i]) || runes[i] == '_') {
				i++
			}
			text := string(runes[start:i])
			// Normalize an uppercase base prefix to lowercase; the literal
			// itself is never rewritten into another base.
			if base != 0 && len(text) > 1 && text[1] >= 'A' && text[1] <= 'Z' {
				text = text[:1] + strings.ToLower(string(text[1])) + text[2:]
			}
			toks = append(toks, fmtToken{kind: "number", text: text})
			continue
		}
		if opensBlock(runes, i) || c == '$' && opensBlock(runes, i+1) {
			// A text block's opening marks (parse has validated the source,
			// so nothing but spaces or a comment may follow): the block's
			// body is passed through verbatim, so the line ends here.
			if i += 3; c == '$' {
				i++
			}
			if i < len(runes) && runes[i] == '>' {
				i++
			}
			toks = append(toks, fmtToken{kind: "string", text: string(runes[start:i])})
			for i < len(runes) && runes[i] == ' ' {
				i++
			}
			if i < len(runes) && runes[i] == '#' {
				comment = strings.TrimRight(string(runes[i:]), " \t")
			}
			return toks, comment
		}
		if c == '$' {
			// A text with values keeps what stands in its values too. The
			// source is valid, so it has an end.
			end, _ := closeText("", 1, runes, i+1, 0)
			i = end + 1
			toks = append(toks, fmtToken{kind: "string", text: string(runes[start:i])})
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
			if i < len(runes) {
				i++
			}
			toks = append(toks, fmtToken{kind: "string", text: string(runes[start:i])})
			continue
		}
		if i+1 < len(runes) {
			pair := string(runes[i : i+2])
			if pair == "->" || pair == "==" || pair == "!=" || pair == "<=" || pair == ">=" || pair == "|>" || pair == "+=" || pair == "-=" {
				i += 2
				toks = append(toks, fmtToken{kind: pair, text: pair})
				continue
			}
		}
		s := string(c)
		i++
		toks = append(toks, fmtToken{kind: s, text: s})
	}
	return toks, comment
}

// endsExpression reports whether tok can end a value expression, meaning a
// following '-' is binary subtraction rather than unary negation.
func endsExpression(tok fmtToken) bool {
	switch tok.kind {
	case "number", "string", ")", "]", "}", "field":
		return true
	case "name":
		return tok.text == "try" || tok.text == "true" || tok.text == "false" || !Reserved(tok.text)
	}
	return false
}

// markTypeAngles reclassifies generic type argument brackets '<' and '>' as
// "type<" and "type>", leaving comparison operators '<' and '>' untouched.
func markTypeAngles(toks []fmtToken) {
	for i := 0; i < len(toks); i++ {
		if toks[i].kind != "<" {
			continue
		}
		if i == 0 || toks[i-1].kind != "name" || Reserved(toks[i-1].text) {
			continue
		}
		if !isTypePreceder(toks, i-1) {
			continue
		}
		end, ok := matchTypeAngle(toks, i)
		if !ok {
			continue
		}
		if !isTypeFollower(toks, end) {
			continue
		}
		// Reclassify all '<' and '>' inside the matched generic type list.
		for j := i; j <= end; j++ {
			if toks[j].kind == "<" {
				toks[j].kind = "type<"
			} else if toks[j].kind == ">" {
				toks[j].kind = "type>"
			}
		}
		i = end
	}
}

// isTypePreceder reports whether the token immediately before typeNameIdx can
// legally introduce a type expression in Zhex.
func isTypePreceder(toks []fmtToken, typeNameIdx int) bool {
	if typeNameIdx == 0 {
		return false
	}
	prev := toks[typeNameIdx-1]
	switch prev.kind {
	case ":", "->", "<", "type<", ",", "(":
		return true
	case "=":
		// A transparent alias: type Names = List<String>. The type
		// keyword sits two tokens back, the declared name between.
		return typeNameIdx >= 3 && toks[typeNameIdx-3].kind == "name" && toks[typeNameIdx-3].text == "type" && toks[typeNameIdx-2].kind == "name"
	case "name":
		return prev.text == "type"
	}
	return false
}

// eolSentinel names the line-break sentinel for the flattened token stream:
// "eol-open" while a delimiter is open (a match may cross the break there),
// "eol" otherwise (a hard stop).
func eolSentinel(openDelims int) string {
	if openDelims > 0 {
		return "eol-open"
	}
	return "eol"
}

// matchTypeAngle scans from an opening '<' at start to its matching '>',
// ensuring only tokens valid inside Zhex type syntax appear within. A match
// may cross an "eol-open" sentinel — parse only continues across a line
// break inside an open delimiter — and never an "eol" one.
func matchTypeAngle(toks []fmtToken, start int) (int, bool) {
	angleDepth := 0
	parenDepth := 0
	for j := start; j < len(toks); j++ {
		t := toks[j]
		switch t.kind {
		case "<", "type<":
			angleDepth++
		case ">", "type>":
			angleDepth--
			if angleDepth == 0 {
				if parenDepth != 0 {
					return 0, false
				}
				return j, true
			}
		case "(":
			parenDepth++
		case ")":
			if parenDepth == 0 {
				return 0, false
			}
			parenDepth--
		case ",", ":", "->", "eol-open":
			// valid inside type syntax (inline named record fields use `name: Type`)
		case "name":
			// A keyword is type syntax only as a field name (#397).
			if Reserved(t.text) && (j+1 >= len(toks) || toks[j+1].kind != ":") {
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return 0, false
}

// isTypeFollower reports whether the token immediately after a closing '>' at
// closeIdx can legally follow a type expression. An "eol" sentinel is the
// end of the statement, like the end of the stream; past an "eol-open"
// sentinel the expression continues, so the next real token is the follower.
func isTypeFollower(toks []fmtToken, closeIdx int) bool {
	next := closeIdx + 1
	for next < len(toks) && (toks[next].kind == "eol" || toks[next].kind == "eol-open") {
		if toks[next].kind == "eol" {
			return true
		}
		next++
	}
	if next >= len(toks) {
		return true
	}
	switch toks[next].kind {
	case "=", ",", ")", ">", "type>", "->":
		return true
	}
	return false
}

func formatLineTokens(toks []fmtToken) string {
	// Canonical use spacing: slash paths have no spaces around `/`, while
	// optional `as <alias>` and `needs <services>` keep single spaces.
	if len(toks) >= 2 && toks[0].kind == "name" && toks[0].text == "use" {
		var b strings.Builder
		b.WriteString("use ")
		i := 1
		for i < len(toks) {
			if toks[i].kind == "name" && (toks[i].text == "as" || toks[i].text == "needs") && i > 1 && toks[i-1].kind != "/" {
				break
			}
			b.WriteString(toks[i].text)
			i++
		}
		for ; i < len(toks); i++ {
			if toks[i].kind == "," {
				b.WriteString(",")
			} else {
				b.WriteByte(' ')
				b.WriteString(toks[i].text)
			}
		}
		return b.String()
	}
	var b strings.Builder
	for i, tok := range toks {
		if i > 0 && needSpace(toks[i-1], tok) {
			b.WriteByte(' ')
		}
		b.WriteString(tok.text)
	}
	return b.String()
}

func needSpace(prev, curr fmtToken) bool {
	// Tokens that never have a space before them.
	switch curr.kind {
	case ")", "]", "}", ",", "field", "slice:", ":", "type<", "type>":
		return false
	case "(":
		switch prev.kind {
		case "(", "[", "{", "type<", "unary-", "slice:", "field", ")", "]":
			return false
		case "name":
			return Reserved(prev.text)
		default:
			return true
		}
	case "[":
		switch prev.kind {
		case "(", "[", "{", "unary-", "slice:", "field", ")", "]":
			return false
		case "name":
			return Reserved(prev.text)
		default:
			return true
		}
	case "{":
		switch prev.kind {
		case "(", "[", "{", "slice:":
			return false
		default:
			return true
		}
	}

	// Tokens that never have a space after them.
	switch prev.kind {
	case "(", "[", "{", "type<", "unary-", "slice:", "...":
		return false
	}

	return true
}
