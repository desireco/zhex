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

	var out []string
	var delims []rune
	prevExprEnd := false

	for _, rawLine := range rawLines {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmedRight := strings.TrimRight(line, " \t")
		if trimmedRight == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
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
			out = append(out, lead+rest)
			continue
		}

		toks, comment := scanFormatLine(rest)
		if len(toks) == 0 {
			if comment != "" {
				out = append(out, lead+comment)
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
				} else if !endsExpression(toks[idx-1]) {
					t.kind = "unary-"
				}
			}
		}

		markTypeAngles(toks)

		if len(delims) > 0 {
			prevExprEnd = endsExpression(toks[len(toks)-1])
		} else {
			prevExprEnd = false
		}

		formatted := formatLineTokens(toks)
		if comment != "" {
			formatted += " " + comment
		}
		out = append(out, lead+formatted)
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
			for i < len(runes) && runes[i] >= '0' && runes[i] <= '9' {
				i++
			}
			toks = append(toks, fmtToken{kind: "number", text: string(runes[start:i])})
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
			if pair == "->" || pair == "==" || pair == "!=" || pair == "<=" || pair == ">=" || pair == "|>" {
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
	case "name":
		return prev.text == "type" || prev.text == "alias"
	}
	return false
}

// matchTypeAngle scans from an opening '<' at start to its matching '>' on the
// same line, ensuring only tokens valid inside Zhex type syntax appear within.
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
		case ",", "->":
			// valid inside type syntax
		case "name":
			if Reserved(t.text) {
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return 0, false
}

// isTypeFollower reports whether the token immediately after a closing '>' at
// closeIdx can legally follow a type expression in Zhex.
func isTypeFollower(toks []fmtToken, closeIdx int) bool {
	if closeIdx+1 >= len(toks) {
		return true
	}
	next := toks[closeIdx+1]
	switch next.kind {
	case "=", ",", ")", ">", "type>":
		return true
	}
	return false
}

func formatLineTokens(toks []fmtToken) string {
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
	case "(", "[", "{", "type<", "unary-", "slice:":
		return false
	}

	return true
}
