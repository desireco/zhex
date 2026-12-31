package lang

import (
	"math"
	"strings"
	"zhex/internal/zhexrt"
)

func (r *runtime) textIntBuiltin(x *expression, args []value) (value, error) {
	switch x.text {
	case "int.to-string":
		return value{text: zhexrt.Str(args[0].number)}, nil
	case "int.mod-floor":
		n, modulus := args[0].number, args[1].number
		if modulus.IsZero() {
			return value{}, errorAt(x.pos, CodeDivisionZero, "int.mod-floor modulus is zero")
		}
		_, wrapped := zhexrt.DivMod(n, modulus)
		// Floored semantics: a nonzero result takes the modulus's sign, so
		// /'s truncation needs one adjustment; |wrapped| < |modulus| keeps
		// the sum in Int range.
		if !wrapped.IsZero() && wrapped.Negative() != modulus.Negative() {
			wrapped, _ = zhexrt.AddOvf(wrapped, modulus)
		}
		return value{number: wrapped}, nil
	case "int.and", "int.or", "int.xor":
		// Two's-complement bit operations over the full width — pure limb
		// logic, no failure modes.
		var bits func(a, b i128) i128
		switch x.text {
		case "int.and":
			bits = zhexrt.And
		case "int.or":
			bits = zhexrt.Or
		default:
			bits = zhexrt.Xor
		}
		return value{number: bits(args[0].number, args[1].number)}, nil
	case "int.popcount":
		return value{number: zhexrt.Popcount(args[0].number)}, nil
	case "int.count-trailing-zeros":
		return value{number: zhexrt.CountTrailingZeros(args[0].number)}, nil
	case "int.shift-left", "int.shift-right":
		// The js engine build carries the owner's 64-bit ruling (#231 rule
		// 3): a count of 64 or more fails int-shift-width at runtime there,
		// before the shared 128-bit body runs (shiftwidth_js.go).
		if shiftCountWide(args[1].number) {
			return value{}, errorAt(x.pos, CodeIntShiftWidth, "shift count of 64 or more exceeds this build's 64-bit Int width")
		}
		shift := zhexrt.ShiftRight
		if x.text == "int.shift-left" {
			shift = zhexrt.ShiftLeft
		}
		number, err := rtFail(func() i128 { return shift(rtPos(x.pos), args[0].number, args[1].number) })
		if err != nil {
			return value{}, err
		}
		return value{number: number}, nil
	case "text.reverse":
		return value{text: zhexrt.TextReverse(args[0].text)}, nil
	case "text.to-int":
		number, ok := zhexrt.Parse(args[0].text)
		if !ok {
			return value{result: &inputResult{err: errorAt(x.pos, CodeTextToInt, "%q is not a signed 128-bit decimal integer", args[0].text)}}, nil
		}
		return value{result: &inputResult{value: value{number: number}}}, nil
	case "text.length":
		return value{number: zhexrt.TextLength(args[0].text)}, nil
	case "text.line-count":
		return value{number: zhexrt.TextLineCount(args[0].text)}, nil

	case "text.word-count":
		return value{number: zhexrt.TextWordCount(args[0].text)}, nil
	case "text.upper":
		return value{text: zhexrt.TextUpper(args[0].text)}, nil
	case "text.lower":
		return value{text: zhexrt.TextLower(args[0].text)}, nil
	case "text.trim":
		return value{text: zhexrt.TextTrim(args[0].text)}, nil
	case "text.contains":
		return value{boolean: zhexrt.TextContains(args[0].text, args[1].text)}, nil
	case "text.index-of":
		return value{number: zhexrt.TextIndexOf(args[0].text, args[1].text)}, nil
	case "text.code-at":
		return value{number: zhexrt.TextCodeAt(args[0].text, args[1].number)}, nil
	case "text.slice":
		// An omitted end means the end of the text; the slice clamps.
		end := zhexrt.I64(math.MaxInt64)
		if len(args) == 3 {
			end = args[2].number
		}
		return value{text: zhexrt.TextSlice(rtPos(x.pos), args[0].text, args[1].number, end)}, nil
	case "text.replace":
		replaced, err := rtFail(func() string { return zhexrt.TextReplace(rtPos(x.pos), args[0].text, args[1].text, args[2].text) })
		if err != nil {
			return value{}, err
		}
		return value{text: replaced}, nil
	case "text.between":
		found, err := rtFail(func() zhexrt.Option[string] {
			return zhexrt.TextBetween(rtPos(x.pos), args[0].text, args[1].text, args[2].text)
		})
		if err != nil {
			return value{}, err
		}
		if !found.Some {
			return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
		}
		return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{{text: found.Value}}}}, nil
	case "text.replace-once":
		res, err := rtFail(func() zhexrt.Result[string] {
			return zhexrt.TextReplaceOnce(rtPos(x.pos), args[0].text, args[1].text, args[2].text)
		})
		if err != nil {
			return value{}, err
		}
		return rtStringResult(res), nil
	case "text.split", "text.lines":
		parts, err := rtFail(func() *zhexrt.List[string] {
			if x.text == "text.lines" {
				return zhexrt.TextLines(rtPos(x.pos), args[0].text)
			}
			return zhexrt.TextSplit(rtPos(x.pos), args[0].text, args[1].text)
		})
		if err != nil {
			return value{}, err
		}
		items := make([]value, len(parts.Items))
		for i, part := range parts.Items {
			items[i] = value{text: part}
		}
		return value{list: &listValue{items: items}}, nil
	case "text.join":
		parts := make([]string, len(args[0].list.items))
		for i, item := range args[0].list.items {
			parts[i] = item.text
		}
		return value{text: zhexrt.TextJoin(&zhexrt.List[string]{Items: parts}, args[1].text)}, nil
	case "text.to-code-points":
		points, err := rtFail(func() *zhexrt.List[zhexrt.Int] { return zhexrt.TextToCodePoints(rtPos(x.pos), args[0].text) })
		if err != nil {
			return value{}, err
		}
		items := make([]value, len(points.Items))
		for i, cp := range points.Items {
			items[i] = value{number: cp}
		}
		return value{list: &listValue{items: items}}, nil
	case "text.from-code-points":
		codes := make([]zhexrt.Int, len(args[0].list.items))
		for i, item := range args[0].list.items {
			codes[i] = item.number
		}
		text, err := rtFail(func() string { return zhexrt.TextFromCodePoints(rtPos(x.pos), &zhexrt.List[zhexrt.Int]{Items: codes}) })
		if err != nil {
			return value{}, err
		}
		return value{text: text}, nil
	case "text.starts-with":
		return value{boolean: zhexrt.TextStartsWith(args[0].text, args[1].text)}, nil
	case "text.ends-with":
		return value{boolean: zhexrt.TextEndsWith(args[0].text, args[1].text)}, nil
	case "text.repeat":
		text, err := rtFail(func() string { return zhexrt.TextRepeat(rtPos(x.pos), args[0].text, args[1].number) })
		if err != nil {
			return value{}, err
		}
		return value{text: text}, nil
	case "text.pad-left", "text.pad-right":
		pad := func(fn func(zhexrt.Pos, string, zhexrt.Int, string) string) (string, error) {
			return rtFail(func() string { return fn(rtPos(x.pos), args[0].text, args[1].number, args[2].text) })
		}
		var padded string
		var err error
		if x.text == "text.pad-left" {
			padded, err = pad(zhexrt.TextPadLeft)
		} else {
			padded, err = pad(zhexrt.TextPadRight)
		}
		if err != nil {
			return value{}, err
		}
		return value{text: padded}, nil
	case "text.wrap":
		// The pre-check mirrors zhexrt.TextWrap's so the shared body
		// cannot panic here; past it, the greedy law lives in one place.
		if int64(strings.Count(args[0].text, " "))+1 > maxCollectionElements {
			return value{}, errorAt(x.pos, CodeCollectionLimit, "text.wrap exceeds element limit")
		}
		wrapped := zhexrt.TextWrap(rtPos(x.pos), args[0].text, args[1].number)
		items := make([]value, len(wrapped.Items))
		for i, line := range wrapped.Items {
			items[i] = value{text: line}
		}
		return value{list: &listValue{items: items}}, nil
	case "text.insert":
		inserted, err := rtFail(func() string { return zhexrt.TextInsert(rtPos(x.pos), args[0].text, args[1].number, args[2].text) })
		if err != nil {
			return value{}, err
		}
		return value{text: inserted}, nil
	case "text.remove":
		return value{text: zhexrt.TextRemove(args[0].text, args[1].number, args[2].number)}, nil
	case "text.sentences":
		// The pre-check mirrors zhexrt.TextSentences' so the shared body
		// cannot panic here; past it, the boundary law lives in one place.
		if int64(zhexrt.SentenceCount(args[0].text)) > maxCollectionElements {
			return value{}, errorAt(x.pos, CodeCollectionLimit, "text.sentences exceeds element limit")
		}
		sentences := zhexrt.TextSentences(rtPos(x.pos), args[0].text)
		items := make([]value, len(sentences.Items))
		for i, sentence := range sentences.Items {
			items[i] = value{text: sentence}
		}
		return value{list: &listValue{items: items}}, nil
	}
	return value{}, errorAt(x.pos, CodeUnsupportedCode, "unknown built-in operation %q", x.text)
}
