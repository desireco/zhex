package zhexrt

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// The runtime's json.parse reports its failures exactly as the interpreter's
// does: the surrogate message with the escape's own offset, and the map's
// element limit.
func TestJsonParseFailuresMatchTheInterpreter(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	for _, raw := range []string{
		`{"a": "x\udc00y"}`,
		`{"a": "x\ud800y"}`,
		`{"a": "\ud800\u0041"}`,
	} {
		res := JsonParse(pos, raw)
		if res.Err == nil {
			t.Fatalf("%s parsed; want an unpaired surrogate failure", raw)
		}
		want := strconv.Itoa(strings.Index(raw, `\u`) + 1)
		if res.Err.Code != "json-syntax" || res.Err.Message != "unpaired UTF-16 surrogate at \"\"" || res.Err.Details["offset"] != want {
			t.Fatalf("%s: code %q, message %q, offset %q; want json-syntax, the interpreter's message, offset %s",
				raw, res.Err.Code, res.Err.Message, res.Err.Details["offset"], want)
		}
	}
	if res := JsonParse(pos, `"\ud83c\udf89"`); res.Err != nil || res.Value.Text != "\U0001F389" {
		t.Fatalf("a surrogate pair decodes to its code point: %v, %v", res.Value, res.Err)
	}

	object := func(keys int) string {
		var b strings.Builder
		b.WriteString("{")
		for i := 0; i < keys; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `"k%d":%d`, i, i)
		}
		b.WriteString("}")
		return b.String()
	}
	if res := JsonParse(pos, object(MaxElements)); res.Err != nil || len(res.Value.Object.Entries) != MaxElements {
		t.Fatalf("a map at the element limit parses: %v", res.Err)
	}
	res := JsonParse(pos, object(MaxElements+1))
	if res.Err == nil || res.Err.Code != "json-range" || res.Err.Message != "map exceeds element limit at \"\"" || res.Err.Details["reason"] != "map-limit" {
		t.Fatalf("a map past the element limit fails json-range with reason map-limit: %v", res.Err)
	}
}

// goScanJSON is the syntax-only Go decoder walk the scanner is compared with:
// it returns the failure Go's decoder reports, with the parser's path, and
// ignores the semantic rules (duplicate keys, depth, limits) the caller adds.
func goScanJSON(raw string) *jsonFailure {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	failed := goScanValue(dec, "")
	if failed != nil {
		return failed
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return &jsonFailure{message: err.Error(), code: "json-syntax", offset: dec.InputOffset()}
	}
	return nil
}

func goScanValue(dec *json.Decoder, path string) *jsonFailure {
	token, err := dec.Token()
	if err != nil {
		return goSyntaxFailure(dec, path, err)
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '[':
		for i := 0; dec.More(); i++ {
			if failed := goScanValue(dec, fmt.Sprintf("%s/%d", path, i)); failed != nil {
				return failed
			}
		}
		if _, err := dec.Token(); err != nil {
			return goSyntaxFailure(dec, path, err)
		}
	case '{':
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return goSyntaxFailure(dec, path, err)
			}
			name, ok := key.(string)
			if !ok {
				return &jsonFailure{path: path, message: "invalid object key", code: "json-syntax", offset: dec.InputOffset()}
			}
			if failed := goScanValue(dec, jsonPath(path, name)); failed != nil {
				return failed
			}
		}
		if _, err := dec.Token(); err != nil {
			return goSyntaxFailure(dec, path, err)
		}
	}
	return nil
}

func goSyntaxFailure(dec *json.Decoder, path string, err error) *jsonFailure {
	offset := dec.InputOffset()
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		offset = syntax.Offset
	}
	return &jsonFailure{path: path, message: "invalid JSON: " + err.Error(), code: "json-syntax", offset: offset}
}

// go127Wording reports whether this toolchain's decoder words syntax errors
// the way Go 1.27 does, which is the wording the scanner always writes.
func go127Wording() bool {
	dec := json.NewDecoder(strings.NewReader(`"a\q"`))
	_, err := dec.Token()
	return err != nil && strings.Contains(err.Error(), "invalid escape sequence")
}

func loadJSONSyntaxCases(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "lang", "testdata", "json-syntax-cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		raw, err := strconv.Unquote(line)
		if err != nil {
			t.Fatalf("case %q: %v", line, err)
		}
		cases = append(cases, raw)
	}
	return cases
}

func jsonTestValue(r *rand.Rand, depth int) string {
	kinds := 7
	if depth <= 0 {
		kinds = 5
	}
	switch r.Intn(kinds) {
	case 0:
		return "null"
	case 1:
		return []string{"true", "false"}[r.Intn(2)]
	case 2:
		return []string{"0", "-0", "1", "-17", "1.5", "-2.25e+3", "6E-2"}[r.Intn(7)]
	case 3:
		return []string{`""`, `"abc"`, `"a\nb\tc"`, `"é"`, `"\u00e9"`, `"\ud83c\udf89"`, `"a\"b\\c\/d"`}[r.Intn(7)]
	case 4:
		return []string{"1x", "01", "1.", "-", `"\q"`, `"\u12"`}[r.Intn(6)]
	case 5:
		n := r.Intn(4)
		var b strings.Builder
		b.WriteByte('[')
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(jsonTestValue(r, depth-1))
		}
		b.WriteByte(']')
		return b.String()
	default:
		n := r.Intn(4)
		var b strings.Builder
		b.WriteByte('{')
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `"k%d":`, i)
			b.WriteString(jsonTestValue(r, depth-1))
		}
		b.WriteByte('}')
		return b.String()
	}
}

// jsonScannerTestTexts is the shared malformed cases plus generated valid
// and broken JSON documents.
func jsonScannerTestTexts(t *testing.T) []string {
	t.Helper()
	alphabet := []rune("{}[],:\"\\/bfnrtu0123456789.-+eE \t\n\r\x01é😀")
	r := rand.New(rand.NewSource(438))
	texts := loadJSONSyntaxCases(t)
	for range 250 {
		texts = append(texts, jsonTestValue(r, 4))
	}
	for range 2500 {
		runes := []rune(jsonTestValue(r, 3))
		for mutations := 1 + r.Intn(3); mutations > 0; mutations-- {
			at := 0
			if len(runes) > 0 {
				at = r.Intn(len(runes) + 1)
			}
			switch r.Intn(3) {
			case 0:
				runes = append(runes[:at], runes[min(at+1, len(runes)):]...)
			case 1:
				insert := alphabet[r.Intn(len(alphabet))]
				runes = append(runes[:at], append([]rune{insert}, runes[at:]...)...)
			case 2:
				if len(runes) > 0 {
					runes[min(at, len(runes)-1)] = alphabet[r.Intn(len(alphabet))]
				}
			}
		}
		texts = append(texts, string(runes))
	}
	for range 1000 {
		n := r.Intn(12)
		runes := make([]rune, n)
		for i := range runes {
			runes[i] = alphabet[r.Intn(len(alphabet))]
		}
		texts = append(texts, string(runes))
	}
	return texts
}

// TestJSONScannerMatchesGo compares the runtime's JSON scanner with Go's
// decoder on shared cases and generated texts, valid and broken. Acceptance
// matches on every Go version; where Go 1.27 words the syntax error, the
// scanner's message, offset, and path match it exactly.
func TestJSONScannerMatchesGo(t *testing.T) {
	texts := jsonScannerTestTexts(t)
	wording := go127Wording()
	for _, raw := range texts {
		if !utf8.ValidString(raw) {
			continue
		}
		want := goScanJSON(raw)
		got := ScanJSON(raw)
		if (want == nil) != (got == nil) {
			t.Fatalf("%q: scanner %v, Go %v", raw, got, want)
		}
		if want != nil && got != nil && wording {
			if got.Path != want.path || got.Message != want.message || got.Offset != want.offset {
				t.Fatalf("%q: scanner path=%q message=%q offset=%d; Go path=%q message=%q offset=%d",
					raw, got.Path, got.Message, got.Offset, want.path, want.message, want.offset)
			}
		}
	}
}

// TestJSONRuntimeMatchesScanner: JsonParse and the typed decoder report the
// scanner's message, path, and offset on every Go version. Duplicate keys,
// depth, size, and surrogate failures may answer first.
func TestJSONRuntimeMatchesScanner(t *testing.T) {
	pos := At("f.zhex", 1, 1)
	for _, raw := range jsonScannerTestTexts(t) {
		scan := ScanJSON(raw)
		if scan == nil {
			continue
		}
		wantMessage := fmt.Sprintf("%s at %q", scan.Message, scan.Path)
		wantOffset := strconv.FormatInt(scan.Offset, 10)
		if res := JsonParse(pos, raw); res.Err != nil && res.Err.Code == "json-syntax" && !strings.HasPrefix(res.Err.Message, "unpaired UTF-16 surrogate at ") {
			if res.Err.Message != wantMessage || res.Err.Details["path"] != scan.Path || res.Err.Details["offset"] != wantOffset {
				t.Fatalf("JsonParse(%q): message=%q path=%q offset=%q; scanner message=%q path=%q offset=%d",
					raw, res.Err.Message, res.Err.Details["path"], res.Err.Details["offset"], scan.Message, scan.Path, scan.Offset)
			}
		}
		if _, err := parseJSONDocument(raw); err != nil {
			f, ok := err.(*jsonFailure)
			if !ok {
				t.Fatalf("parseJSONDocument(%q): error type %T", raw, err)
			}
			if f.code == "json-syntax" && f.message != "unpaired UTF-16 surrogate" {
				if f.message != scan.Message || f.path != scan.Path || f.offset != scan.Offset {
					t.Fatalf("parseJSONDocument(%q): message=%q path=%q offset=%d; scanner message=%q path=%q offset=%d",
						raw, f.message, f.path, f.offset, scan.Message, scan.Path, scan.Offset)
				}
			}
		}
	}
}

func TestJSONScannerRejectsInvalidUTF8(t *testing.T) {
	got := ScanJSON("\"\xff\"")
	if got == nil || got.Message != "JSON is not valid UTF-8" || got.Offset != 0 || got.Path != "" {
		t.Fatalf("invalid UTF-8 scan = %+v", got)
	}
}

func TestValidateJSONSurrogatesPairedAndUnpaired(t *testing.T) {
	if err := validateJSONSurrogates(`"\uD83D\uDE00\uD83D\uDE01"`); err != nil {
		t.Fatalf("valid adjacent surrogate pairs rejected: %v", err)
	}
	if err := validateJSONSurrogates(`"\uD83D\uDE00\uDC00"`); err == nil {
		t.Fatal("unpaired low surrogate after valid pair must fail")
	}
}
