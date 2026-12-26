package main

// Where the strings of a program end, for the highlighter. A string that is
// not finished ends with its line, and a block with the source.

func threeQuotes(runes []rune, i int) bool {
	return i+2 < len(runes) && runes[i] == '"' && runes[i+1] == '"' && runes[i+2] == '"'
}

// blockEnd answers the index after a text block's closing marks: those on the
// first line holding nothing but whitespace before them (#507). The opening
// marks are at runes[i].
func blockEnd(runes []rune, i int) int {
	for j := i + 3; j < len(runes); j++ {
		if runes[j] != '\n' {
			continue
		}
		k := j + 1
		for k < len(runes) && (runes[k] == ' ' || runes[k] == '\t') {
			k++
		}
		if threeQuotes(runes, k) {
			return k + 3
		}
	}
	return len(runes)
}

// textEnd answers the index after a text with values (#518) whose first quote
// is at runes[i].
func textEnd(runes []rune, i int) int {
	if threeQuotes(runes, i) && textBlockOpenerAt(runes, i) {
		return blockEnd(runes, i)
	}
	for j := i + 1; j < len(runes) && runes[j] != '\n'; j++ {
		switch {
		case runes[j] == '\\':
			j++
		case runes[j] == '"':
			return j + 1
		case runes[j] == '{' && j+1 < len(runes) && runes[j+1] == '{':
			j++
		case runes[j] == '{':
			if j = valueEnd(runes, j); j >= len(runes) || runes[j] == '\n' {
				return j
			}
		}
	}
	return lineEnd(runes, i)
}

// valueEnd answers the index of the } that closes the { at runes[i], or the
// end of the line.
func valueEnd(runes []rune, i int) int {
	depth := 0
	for j := i + 1; j < len(runes) && runes[j] != '\n'; j++ {
		switch {
		case runes[j] == '{':
			depth++
		case runes[j] == '}' && depth == 0:
			return j
		case runes[j] == '}':
			depth--
		case runes[j] == '"' && runes[j-1] == '$':
			j = textEnd(runes, j) - 1
		case runes[j] == '"':
			for j++; j < len(runes) && runes[j] != '"' && runes[j] != '\n'; j++ {
				if runes[j] == '\\' {
					j++
				}
			}
			if j >= len(runes) || runes[j] == '\n' {
				return min(j, len(runes))
			}
		}
	}
	return lineEnd(runes, i)
}

func lineEnd(runes []rune, i int) int {
	for i < len(runes) && runes[i] != '\n' {
		i++
	}
	return i
}
