package main

import (
	"html"
	"html/template"
	"strings"
	"unicode"
	"unicode/utf8"

	"zhex/internal/lang"
)

// highlight marks up Zhex source with the design system's token classes.
// Every token's text and everything between tokens is HTML-escaped; only
// the spans themselves are added, so the result is safe trusted HTML.
func highlight(source string) template.HTML {
	runes := []rune(source)
	words := map[string]bool{}
	var out strings.Builder
	writeToken := func(class, text string) {
		out.WriteString(`<span class="` + class + `">` + html.EscapeString(text) + `</span>`)
	}
	identAt := func(i int) (string, int, bool) {
		if i >= len(runes) || (runes[i] != '_' && !unicode.IsLetter(runes[i])) {
			return "", i, false
		}
		j := i + 1
		for j < len(runes) && (runes[j] == '_' || runes[j] == '-' || runes[j] == '.' || unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j])) {
			j++
		}
		return string(runes[i:j]), j, true
	}
	skipBlank := func(i int) int {
		for i < len(runes) && (runes[i] == ' ' || runes[i] == '\t') {
			i++
		}
		return i
	}
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case r == '#':
			j := i
			for j < len(runes) && runes[j] != '\n' {
				j++
			}
			writeToken("tok-comment", string(runes[i:j]))
			i = j
		case r == '$' && i+1 < len(runes) && runes[i+1] == '"':
			// A text with values (#518): strings, and between the braces
			// of a value highlighted program.
			end, text := textEnd(runes, i+1), i
			for j := i + 2; j < end; j++ {
				switch {
				case runes[j] == '\\' && !threeQuotes(runes, i+1):
					j++
				case runes[j] == '{' && j+1 < end && runes[j+1] == '{':
					j++
				case runes[j] == '{':
					close := min(valueEnd(runes, j), end)
					writeToken("tok-string", string(runes[text:j]))
					out.WriteString("{" + string(highlight(string(runes[j+1:close]))))
					text = close
					if close < end {
						out.WriteString("}")
						text++
					}
					j = close
				}
			}
			if text < end {
				writeToken("tok-string", string(runes[text:end]))
			}
			i = end
		case threeQuotes(runes, i) && textBlockOpenerAt(runes, i):
			// A text block is one string token: from the opening marks
			// through the first line holding nothing but whitespace before
			// """ (#507). Nothing inside is highlighted as program.
			j := blockEnd(runes, i)
			writeToken("tok-string", string(runes[i:j]))
			i = j
		case r == '"':
			j := i + 1
			for j < len(runes) && runes[j] != '"' && runes[j] != '\n' {
				j++
				// An escape skips its next rune, which the source may lack:
				// a string ending in a backslash must not index past the end.
				if j < len(runes) && runes[j-1] == '\\' {
					j++
				}
			}
			if j < len(runes) && runes[j] == '"' {
				j++
			}
			writeToken("tok-string", string(runes[i:j]))
			i = j
		case unicode.IsDigit(r):
			j := i + 1
			for j < len(runes) && unicode.IsDigit(runes[j]) {
				j++
			}
			writeToken("tok-number", string(runes[i:j]))
			i = j
		case unicode.IsLetter(r) || r == '_':
			text, j, _ := identAt(i)
			switch {
			case text == "flow":
				writeToken("tok-flow", text)
			case lang.Reserved(text):
				writeToken("tok-keyword", text)
				if text == "word" {
					if name, _, ok := identAt(skipBlank(j)); ok {
						words[name] = true
					}
				}
			case strings.ContainsRune(text, '.') || lang.HostWord(text):
				writeToken("tok-function", text)
			default:
				if k := skipBlank(j); k < len(runes) && runes[k] == '(' {
					writeToken("tok-function", text)
				} else if words[text] {
					writeToken("tok-function", text)
				} else if head, _ := utf8.DecodeRuneInString(text); unicode.IsUpper(head) {
					writeToken("tok-type", text)
				} else {
					writeToken("tok-variable", text)
				}
			}
			i = j
		default:
			out.WriteString(html.EscapeString(string(r)))
			i++
		}
	}
	return template.HTML(out.String())
}

// textBlockOpenerAt reports whether the """ at runes[i] opens a text block:
// nothing but spaces or a comment may follow it on its line.
func textBlockOpenerAt(runes []rune, i int) bool {
	j := i + 3
	if j < len(runes) && runes[j] == '>' {
		j++
	}
	for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t') {
		j++
	}
	return j >= len(runes) || runes[j] == '\n' || runes[j] == '#'
}
