package zhexrt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Command-line options read into a record (#548). The interpreter and the
// native target share the reading and the help text; each puts the values
// into its own kind of record.

// OptionField is one field of an options record.
type OptionField struct {
	Name string
	Kind string // "String", "Int" or "Bool"
	Many bool   // a List<String>: the option may be repeated
	Doc  string
}

// ProgramArgs is console.args: a new list on every call.
func ProgramArgs() *List[string] { return &List[string]{Items: slices.Clone(Args)} }

// OptionsGiven holds the texts given for each field, in the fields' order,
// and the words that are not options.
type OptionsGiven struct {
	Values [][]string
	Rest   []string
}

// ParseOptions reads args by the fields. Every value it accepts is right for
// its field, so the callers convert without a check.
func ParseOptions(pos Pos, args []string, fields []OptionField) (OptionsGiven, *Error) {
	given := OptionsGiven{Values: make([][]string, len(fields)), Rest: []string{}}
	fail := func(option, reason, format string, parts ...any) (OptionsGiven, *Error) {
		return OptionsGiven{}, &Error{Pos: pos, Code: "option-invalid", Operation: "console.options", Message: fmt.Sprintf(format, parts...), Details: map[string]string{"option": option, "reason": reason}}
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			given.Rest = append(given.Rest, args[i+1:]...)
			break
		}
		if !looksLikeOption(arg) {
			given.Rest = append(given.Rest, arg)
			continue
		}
		option, value, joined := strings.Cut(arg, "=")
		at := slices.IndexFunc(fields, func(f OptionField) bool { return "--"+f.Name == option })
		if at < 0 {
			if name, no := strings.CutPrefix(option, "--no-"); no && slices.ContainsFunc(fields, func(f OptionField) bool { return f.Name == name && f.Kind == "Bool" }) {
				return fail(option, "unknown", "unknown option %s; write --%s=false", option, name)
			}
			if near := nearestOption(option, fields); near != "" {
				return fail(option, "unknown", "unknown option %s; did you mean %s?", option, near)
			}
			return fail(option, "unknown", "unknown option %s", option)
		}
		field := fields[at]
		if given.Values[at] != nil && !field.Many {
			return fail(option, "repeated", "%s is given twice", option)
		}
		if field.Kind == "Bool" {
			if !joined {
				value = "true"
			} else if value != "true" && value != "false" {
				return fail(option, "wrong-value", "%s takes true or false, found %q", option, value)
			}
		} else if !joined {
			if i+1 == len(args) {
				return fail(option, "missing-value", "%s needs a value", option)
			}
			value = args[i+1]
			if strings.HasPrefix(value, "--") {
				return fail(option, "missing-value", "%s needs a value; write %s=%s when the value is %s", option, option, value, value)
			}
			i++
		}
		if field.Kind == "Int" {
			if _, ok := Parse(value); !ok {
				return fail(option, "wrong-value", "%s needs a whole number, found %q", option, value)
			}
		}
		given.Values[at] = append(given.Values[at], value)
	}
	return given, nil
}

// looksLikeOption is false for words, a lone hyphen and negative numbers.
func looksLikeOption(arg string) bool {
	return len(arg) > 1 && arg[0] == '-' && !(arg[1] >= '0' && arg[1] <= '9')
}

// nearestOption is the field a mistyped option most likely means, or "".
func nearestOption(option string, fields []OptionField) string {
	name := strings.TrimLeft(option, "-")
	names := make([]string, len(fields))
	for i, field := range fields {
		if field.Name == name {
			return "--" + name
		}
		names[i] = field.Name
	}
	if near, ok := ClosestName(name, names); ok {
		return "--" + near
	}
	return ""
}

// ReadOptions is console.options for a native program: fill makes the pair of
// the filled record and the remaining words.
func ReadOptions[T, P any](pos Pos, args *List[string], defaults *T, fields []OptionField, fill func(record *T, given [][]string, rest *List[string]) P) Result[P] {
	given, err := ParseOptions(pos, args.Items, fields)
	if err != nil {
		return Result[P]{Err: err}
	}
	record := *defaults
	return Ok(fill(&record, given.Values, &List[string]{Items: given.Rest}))
}

func OptionText(given []string, field string) string {
	if given == nil {
		return field
	}
	return given[0]
}

func OptionInt(given []string, field Int) Int {
	if given == nil {
		return field
	}
	number, _ := Parse(given[0])
	return number
}

func OptionBool(given []string, field bool) bool {
	if given == nil {
		return field
	}
	return given[0] == "true"
}

func OptionMaybeText(given []string, field Option[string]) Option[string] {
	if given == nil {
		return field
	}
	return Some(given[0])
}

func OptionMaybeInt(given []string, field Option[Int]) Option[Int] {
	if given == nil {
		return field
	}
	return Some(OptionInt(given, Int{}))
}

// OptionTexts always gives a list of its own.
func OptionTexts(given []string, field *List[string]) *List[string] {
	if given == nil {
		given = slices.Clone(field.Items)
	}
	return &List[string]{Items: given}
}

// OptionDefault says a default in the help, or "" when there is nothing to
// say: an empty text or list, an absent Option, a Bool that is false.
func OptionDefault(v any) string {
	switch v := v.(type) {
	case string:
		return shownDefault(v)
	case Int:
		return Str(v)
	case bool:
		if v {
			return "true"
		}
	case Option[string]:
		if v.Some {
			return shownDefault(v.Value)
		}
	case Option[Int]:
		if v.Some {
			return Str(v.Value)
		}
	case *List[string]:
		return shownDefault(strings.Join(v.Items, ", "))
	}
	return ""
}

func shownDefault(text string) string {
	if strings.ContainsFunc(text, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return strconv.Quote(text)
	}
	return text
}

// OptionsUsage is console.usage: one entry per field, its documentation
// beside it.
func OptionsUsage(name string, fields []OptionField, defaults []string) string {
	heads := make([]string, len(fields))
	width := 0
	for i, field := range fields {
		heads[i] = "--" + field.Name
		switch field.Kind {
		case "String":
			heads[i] += " <text>"
		case "Int":
			heads[i] += " <number>"
		}
		width = max(width, len(heads[i]))
	}
	var out strings.Builder
	out.WriteString("usage: " + name + " [options]\n")
	for i, field := range fields {
		doc := field.Doc
		if field.Many {
			doc += " (may be repeated)"
		}
		if defaults[i] != "" {
			doc += " (default: " + defaults[i] + ")"
		}
		lines := strings.Split(strings.TrimSpace(doc), "\n")
		for j, line := range lines {
			head := ""
			if j == 0 {
				head = heads[i]
			}
			out.WriteString("\n" + strings.TrimRight(fmt.Sprintf("  %-*s  %s", width, head, line), " "))
		}
	}
	return out.String()
}
