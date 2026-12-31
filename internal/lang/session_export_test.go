package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Session.Export reconstructs engine-side session state as Zhex source; the
// #65 prototype's repl.save writes it and repl.load Enters it back.

func TestSessionExportHeaderUsesAndWordAndTypeSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "math.zhex"), []byte("word gcd(a: Int, b: Int) -> Int\n    if b == 0\n        a\n    else\n        gcd(b, a % b)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, func(name string) (ModuleSource, bool) {
		source, err := os.ReadFile(filepath.Join(dir, name+".zhex"))
		if err != nil {
			return ModuleSource{}, false
		}
		return ModuleSource{Path: filepath.Join(dir, name+".zhex"), Source: string(source)}, true
	})
	for _, entry := range []string{
		"type Point = record\n    x: Int\n    y: Int\n",
		"use math\n",
		"word double(n: Int) -> Int\n    n * 2\n",
		"word double(n: Int) -> Int\n    n + n\n",
	} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	want := "# zhex session v1\n" +
		"use math\n" +
		"type Point = record\n    x: Int\n    y: Int\n" +
		"word double(n: Int) -> Int\n    n + n\n"
	if out != want {
		t.Fatalf("export %q, want %q", out, want)
	}
}

// A doc'd word exports its ## lines above the definition without swallowing
// the previous word's body, and a fresh session that Enters the export
// reproduces the doc.
func TestSessionExportIncludesWordDocLines(t *testing.T) {
	s := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := s.Enter("word first() -> Int\n    1\n## documents second\nword second() -> Int\n    2\n"); err != nil {
		t.Fatal(err)
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	want := "word first() -> Int\n    1\n## documents second\nword second() -> Int\n    2\n"
	if !strings.Contains(out, want) || strings.Count(out, "## documents second") != 1 {
		t.Fatalf("export %q misses %q", out, want)
	}
	fresh := NewSession(strings.NewReader(""), &strings.Builder{}, nil, nil)
	if _, err := fresh.Enter(out); err != nil {
		t.Fatal(err)
	}
	words := fresh.Words()
	for _, candidate := range []string{"first() -> Int", "second() -> Int\n    documents second"} {
		found := false
		for _, word := range words {
			if word == candidate {
				found = true
			}
		}
		if !found {
			t.Fatalf("words %q misses %q", words, candidate)
		}
	}
}

func TestSessionExportBindingLiterals(t *testing.T) {
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	for _, entry := range []string{
		"type Point = record\n    x: Int\n    y: Int = 0\n",
		"type Status = choice\n    Pending\n    Failed(reason: String)\n",
		"var count = 4\n",
		"let flag = true\n",
		"let name = \"Ada \\\"Ace\\\"\"\n",
		"let nums: List<Int> = [1, -2]\n",
		"let empty: List<String> = []\n",
		"let scores: Map<String, Int> = {\"a\": 1, \"b\": 2}\n",
		"let bare: Map<String, Int> = {}\n",
		"let spot = Point(x: 2, y: 3)\n",
		"let defaulted = Point(x: 9)\n",
		"let state = Status.Failed(\"late\")\n",
		"let waiting = Status.Pending\n",
		"let some: Option<Int> = Option.Some(7)\n",
		"let none: Option<Int> = Option.None\n",
		"let tree = Json.Object({\"k\": Json.Number(\"1.5\"), \"z\": Json.List([Json.Null, Json.Bool(true)])})\n",
		"var grid = array.new([2, 2], 0) try\n",
		"grid[0, 1] = 5\n",
		"let day = date.parse(\"2026-11-14\") try\n",
		"let clock = time.parse(\"12:34:56.5\") try\n",
		"let span = duration.new(1500)\n",
		"let moment = instant.parse(\"2026-11-14T10:00:00.25Z\") try\n",
		"let zone = timezone.load(\"UTC\") try\n",
		"let stamp = zoned.new(day, clock, zone)\n",
		"var b = buffer.new()\n",
		"buffer.add-line(b, \"one\")\n",
		"buffer.add-line(b, \"\")\n",
	} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	// Bindings export sorted by name; buffers and arrays carry follow-up
	// statements next to their binding.
	want := "# zhex session v1\n" +
		"type Point = record\n    x: Int\n    y: Int = 0\n" +
		"type Status = choice\n    Pending\n    Failed(reason: String)\n" +
		"var b: Buffer = buffer.new()\n" +
		"buffer.add-line(b, \"one\")\n" +
		"buffer.add-line(b, \"\")\n" +
		"let bare: Map<String, Int> = {}\n" +
		"let clock: Time = time.parse(\"12:34:56.5\") try\n" +
		"var count: Int = 4\n" +
		"let day: Date = date.parse(\"2026-11-14\") try\n" +
		"let defaulted: Point = Point(x: 9, y: 0)\n" +
		"let empty: List<String> = []\n" +
		"let flag: Bool = true\n" +
		"var grid: Array<Int> = array.new([2, 2], 0) try\n" +
		"grid[0, 1] = 5\n" +
		"let moment: Instant = instant.parse(\"2026-11-14T10:00:00.25Z\") try\n" +
		"let name: String = \"Ada \\\"Ace\\\"\"\n" +
		"let none: Option<Int> = Option.None\n" +
		"let nums: List<Int> = [1, -2]\n" +
		"let scores: Map<String, Int> = {\"a\": 1, \"b\": 2}\n" +
		"let some: Option<Int> = Option.Some(7)\n" +
		"let span: Duration = duration.new(1500)\n" +
		"let spot: Point = Point(x: 2, y: 3)\n" +
		"let stamp: ZonedDateTime = zoned.new(date.parse(\"2026-11-14\") try, time.parse(\"12:34:56.5\") try, timezone.load(\"UTC\") try)\n" +
		"let state: Status = Status.Failed(\"late\")\n" +
		"let tree: Json = Json.Object({\"k\": Json.Number(\"1.5\"), \"z\": Json.List([Json.Null, Json.Bool(true)])})\n" +
		"let waiting: Status = Status.Pending\n" +
		"let zone: TimeZone = timezone.load(\"UTC\") try\n"
	if out != want {
		t.Fatalf("export:\n%q\nwant:\n%q", out, want)
	}
}

func TestSessionExportSkipsUnserializableBindings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(path, []byte("line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	for _, entry := range []string{
		"word double(n: Int) -> Int\n    n * 2\n",
		"let unit-value = print(\"x\")\n",
		"let boom = error.new(\"app\", \"bad\")\n",
		"let doubled = double _\n",
		"let data = file.open(" + zstring(path) + ") try\n",
		"let keep = 5\n",
	} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	for _, skipped := range []string{"unit-value", "boom", "doubled", "data"} {
		if !strings.Contains(out, "# note: skipped "+skipped+":") {
			t.Fatalf("export missing note for %s:\n%s", skipped, out)
		}
	}
	if !strings.Contains(out, "let keep: Int = 5\n") {
		t.Fatalf("export lost serializable binding:\n%s", out)
	}
}

func TestSessionExportRoundTripRestoresState(t *testing.T) {
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	for _, entry := range []string{
		"type Point = record\n    x: Int\n    y: Int\n",
		"word norm(p: Point) -> Int\n    p.x + p.y\n",
		"var count = 1\n",
		"let spot = Point(x: 20, y: 22)\n",
		"let b = buffer.new()\n",
		"buffer.add-line(b, \"alpha\")\n",
		"buffer.add-line(b, \"beta\")\n",
		"var log = buffer.new()\n",
		"buffer.add-line(log, \"old\")\n",
		"var cells = array.new([1, 2], 7) try\n",
		"cells[0, 1] = 9\n",
		"let tree = Json.List([Json.Number(\"2\"), Json.Text(\"x\")])\n",
		"let day = date.parse(\"2026-01-02\") try\n",
	} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
	}
	source, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	fresh := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := fresh.Enter(source); err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if _, err := fresh.Enter("count = count + 1\nnorm(spot)\n"); err != nil {
		t.Fatal(err)
	}
	if echo, err := fresh.Enter("count"); err != nil || echo != "2" {
		t.Fatalf("var did not round-trip: %q, %v", echo, err)
	}
	if echo, err := fresh.Enter("norm(spot)"); err != nil || echo != "42" {
		t.Fatalf("word+record did not round-trip: %q, %v", echo, err)
	}
	if echo, err := fresh.Enter("buffer.to-text(b) try"); err != nil || echo != "alpha\nbeta" {
		t.Fatalf("buffer did not round-trip: %q, %v", echo, err)
	}
	// A var Buffer or Array keeps its var-ness: rebinding after load succeeds.
	if _, err := fresh.Enter("log = buffer.new()\nbuffer.add-line(log, \"next\")\n"); err != nil {
		t.Fatalf("var buffer lost mutability: %v", err)
	}
	if echo, err := fresh.Enter("buffer.to-text(log) try"); err != nil || echo != "next" {
		t.Fatalf("rebound buffer wrong: %q, %v", echo, err)
	}
	if _, err := fresh.Enter("cells = array.new([1, 2], 3) try\n"); err != nil {
		t.Fatalf("var array lost mutability: %v", err)
	}
	if echo, err := fresh.Enter("cells[0, 1]"); err != nil || echo != "3" {
		t.Fatalf("rebound array wrong: %q, %v", echo, err)
	}
	if echo, err := fresh.Enter("json.encode(tree) try"); err != nil || echo != "[2,\"x\"]" {
		t.Fatalf("json tree did not round-trip: %q, %v", echo, err)
	}
	if echo, err := fresh.Enter("date.to-string(day)"); err != nil || echo != "2026-01-02" {
		t.Fatalf("date did not round-trip: %q, %v", echo, err)
	}
}

func TestSessionExportEmpty(t *testing.T) {
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	if out != "# zhex session v1\n" {
		t.Fatalf("empty export %q", out)
	}
}

func TestSessionExportRestoresBytesBindings(t *testing.T) {
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	for _, entry := range []string{
		"let raw = bytes.from-list([0, 255, 65, 128]) try\n",
		"let empty = bytes.empty()\n",
		"let text = bytes.from-utf8(\"café\")\n",
	} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
	}
	source, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	want := "let empty: Bytes = bytes.from-list([]) try\n" +
		"let raw: Bytes = bytes.from-list([0, 255, 65, 128]) try\n" +
		"let text: Bytes = bytes.from-list([99, 97, 102, 195, 169]) try\n"
	if !strings.Contains(source, want) {
		t.Fatalf("export missing Bytes literals:\n%s\nwant substring:\n%s", source, want)
	}
	var out bytes.Buffer
	fresh := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := fresh.Enter(source); err != nil {
		t.Fatalf("load failed: %v", err)
	}
	for _, expr := range []struct{ code, want string }{
		{"raw", "bytes(4)"},
		{"empty", "bytes(0)"},
		{"text", "bytes(5)"},
		{"bytes.to-list(raw)[1]", "255"},
		{"bytes.to-utf8-lossy(text)", "café"},
	} {
		echo, err := fresh.Enter(expr.code + "\n")
		if err != nil || echo != expr.want {
			t.Fatalf("%s: echo=%q err=%v, want %q", expr.code, echo, err, expr.want)
		}
	}
}

func TestSessionExportLargeBytesAndEmptyBytesArray(t *testing.T) {
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	if _, err := s.Enter("let emptyArr: Array<Bytes> = array.new([0], bytes.empty()) try\n"); err != nil {
		t.Fatal(err)
	}
	// Inject a Bytes value exceeding maxCollectionElements (1_000_000) directly
	// to exercise chunked bytes.concat export without building a 1M list in Zhex.
	large := make([]byte, maxCollectionElements+5)
	large[0] = 0x00
	large[maxCollectionElements-1] = 0x7f
	large[maxCollectionElements] = 0x80
	large[len(large)-1] = 0xff
	if _, err := s.Enter("var big = bytes.empty()\n"); err != nil {
		t.Fatal(err)
	}
	b := s.scope.bindings["big"]
	s.frame[b] = value{data: large}

	source, err := s.Export()
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if !strings.Contains(source, "array.new([0], bytes.empty()) try") {
		t.Fatalf("export missing empty Array<Bytes> fill:\n%s", source[:min(len(source), 400)])
	}
	if !strings.Contains(source, "bytes.concat([") {
		t.Fatal("export of >1M Bytes must chunk via bytes.concat")
	}
	fresh := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	if _, err := fresh.Enter(source); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	for _, tc := range []struct{ expr, want string }{
		{"array.length(emptyArr)", "0"},
		{"bytes.length(big)", "1000005"},
		{"bytes.at(big, 0)", "0"},
		{"bytes.at(big, 999999)", "127"},
		{"bytes.at(big, 1000000)", "128"},
		{"bytes.at(big, -1)", "255"},
	} {
		echo, err := fresh.Enter(tc.expr + "\n")
		if err != nil || echo != tc.want {
			t.Fatalf("%s: echo=%q err=%v, want %q", tc.expr, echo, err, tc.want)
		}
	}
}

// TestSessionExportBinaryBufferRoundTrip (#342): a byte-backed Buffer
// exports losslessly. Valid UTF-8 stays readable as add-line segments (the
// empty-line marker and a trailing newline included, an untouched buffer
// emits nothing), bytes that are not UTF-8 append in bounded chunks
// through buffer.append-bytes, var-ness survives the load, and a Buffer
// nested inside another value still skips its binding.
func TestSessionExportBinaryBufferRoundTrip(t *testing.T) {
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, nil)
	for _, entry := range []string{
		"var raw = buffer.new()\n",
		"buffer.append-bytes(raw, bytes.from-list([0, 255, 65, 128, 10]) try)\n",
		"let marked = buffer.new()\nbuffer.add-line(marked, \"\")\n",
		"let trailing = buffer.new()\nbuffer.append(trailing, \"a\\n\")\n",
		"let untouched = buffer.new()\n",
		"var wide = buffer.new()\nlet chunk = bytes.from-list([255]) try\nvar parts: List<Bytes> = []\nfor i in range(0, 5000)\n    list.append(parts, chunk)\nbuffer.append-bytes(wide, bytes.concat(parts) try)\n",
		"let nested: List<Buffer> = [raw]\n",
	} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"let marked: Buffer = buffer.new()\nbuffer.add-line(marked, \"\")\n",
		"var raw: Buffer = buffer.new()\nbuffer.append-bytes(raw, bytes.from-list([0, 255, 65, 128, 10]) try)\n",
		"let trailing: Buffer = buffer.new()\nbuffer.add-line(trailing, \"a\")\nbuffer.add-line(trailing, \"\")\n",
		"let untouched: Buffer = buffer.new()\n",
		"var wide: Buffer = buffer.new()\nbuffer.append-bytes(wide, bytes.from-list([" + strings.Repeat("255, ", 4095) + "255]) try)\n" +
			"buffer.append-bytes(wide, bytes.from-list([" + strings.Repeat("255, ", 903) + "255]) try)\n",
		"# note: skipped nested:",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("export missing %q", want[:80])
		}
	}
	if got := strings.Count(out, "buffer.append-bytes(wide,"); got != 2 {
		t.Fatalf("wide buffer exported in %d chunks, want 2", got)
	}
	if strings.Contains(out, "buffer.append-bytes(trailing") || strings.Contains(out, "buffer.add-line(raw") {
		t.Fatal("text and binary reconstructions crossed")
	}

	var loaded bytes.Buffer
	fresh := NewSession(strings.NewReader(""), &loaded, nil, nil)
	if _, err := fresh.Enter(out); err != nil {
		t.Fatalf("load failed: %v", err)
	}
	for _, probe := range []struct{ code, want string }{
		{"buffer.byte-length(raw)", "5"},
		{"bytes.to-list(buffer.to-bytes(raw))[1]", "255"},
		{"buffer.line-count(marked)", "1"},
		{"buffer.to-text(marked) try", ""},
		{"buffer.to-text(trailing) try", "a\n"},
		{"buffer.line-count(trailing)", "2"},
		{"buffer.byte-length(untouched)", "0"},
		{"buffer.line-count(untouched)", "0"},
		{"buffer.byte-length(wide)", "5000"},
		{"buffer.to-text-lossy(wide) == text.repeat(\"\\uFFFD\", 5000)", "true"},
		{"buffer.to-text(raw) catch \"binary\"", "binary"},
	} {
		echo, err := fresh.Enter(probe.code + "\n")
		if err != nil || echo != probe.want {
			t.Fatalf("%s: echo=%q err=%v, want %q", probe.code, echo, err, probe.want)
		}
	}
	// var buffers keep their mutability; the nested binding did not load.
	if _, err := fresh.Enter("raw = buffer.new()\nbuffer.append(raw, \"rebound\")\n"); err != nil {
		t.Fatalf("var buffer lost mutability: %v", err)
	}
	if echo, err := fresh.Enter("buffer.to-text(raw) try"); err != nil || echo != "rebound" {
		t.Fatalf("rebound buffer wrong: %q, %v", echo, err)
	}
	if _, err := fresh.Enter("nested\n"); err == nil {
		t.Fatal("a nested Buffer must not load")
	}
}

func TestSessionExportAliasSetAndLocalZoned(t *testing.T) {
	resolve := mapResolver(map[string]string{
		"ui/screen.zhex": "word width() -> Int\n    80\n",
	})
	s := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, resolve)
	for _, entry := range []string{
		"use ui/screen as scr\n",
		"let w = scr.width()\n",
		"var tags: Set<String> = set.new()\nset.add(tags, \"a\")\nset.add(tags, \"b\")\n",
		"let nums: Set<Int> = set.new()\nset.add(nums, 7)\n",
		"let utc = zoned.new(date.parse(\"2026-01-02\") try, time.parse(\"03:04:05\") try, timezone.load(\"UTC\") try)\n",
	} {
		if _, err := s.Enter(entry); err != nil {
			t.Fatalf("%q: %v", entry, err)
		}
	}
	out, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "use ui/screen as scr\n") {
		t.Fatalf("export lost alias:\n%s", out)
	}
	if !strings.Contains(out, "var tags: Set<String> = set.new()\nset.add(tags, \"a\")\nset.add(tags, \"b\")\n") {
		t.Fatalf("export missing Set<String>:\n%s", out)
	}
	fresh := NewSession(strings.NewReader(""), &bytes.Buffer{}, nil, resolve)
	if _, err := fresh.Enter(out); err != nil {
		t.Fatalf("load exported session failed: %v\n%s", err, out)
	}
	for _, tc := range []struct{ code, want string }{
		{"w", "80"},
		{"scr.width()", "80"},
		{"set.length(tags)", "2"},
		{"set.contains(tags, \"b\")", "true"},
		{"set.contains(nums, 7)", "true"},
	} {
		echo, err := fresh.Enter(tc.code + "\n")
		if err != nil || echo != tc.want {
			t.Fatalf("%s: echo=%q err=%v, want %q", tc.code, echo, err, tc.want)
		}
	}
	// A ZonedDateTime with Go's un-loadable "Local" location skips cleanly
	// instead of emitting an unloadable timezone.load("Local") try.
	localVal := value{moment: s.frame[s.scope.bindings["utc"]].moment.Local()}
	if _, ok := s.literal(localVal, zonedType); ok {
		t.Fatal("expected ZonedDateTime with Local location to skip serialization")
	}
}
