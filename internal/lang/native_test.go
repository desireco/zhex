package lang

import (
	"strings"
	"testing"
)

// compileNative is the emission seam's test helper: check a program and
// return its Go source (or the checker/fence error).
func compileNative(t *testing.T, source string) (string, error) {
	t.Helper()
	return CompileNativeSource("native.zhex", source, nil)
}

// TestNativeEmitsReadableGo pins the artifact's shape: a word becomes a
// Go function with a concrete signature, arithmetic names the zhexrt
// operations, and the entry runs through zhexrt.Run — the readable-output
// acceptance criterion of #185.
func TestNativeEmitsReadableGo(t *testing.T) {
	source := "word double(n: Int) -> Int\n    n * 2\n\nword quad(n: Int) -> Int\n    double(double(n))\n\nprint(int.to-string(quad(21)))\n"
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func double(n zhexrt.Int, __site zhexrt.Pos) zhexrt.Int {",
		"func quad(n zhexrt.Int, __site zhexrt.Pos) zhexrt.Int {",
		"zhexrt.Mul(_",
		"zhexrt.Print(_",
		"func main() {\n\tzhexrt.Run(zhexMain)\n}",
		"zhexrt.EnterWord(",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}

// TestNativeFenceNamesTheConstruct: out-of-subset constructs fail with
// the pinned not-available-in-build code and a diagnostic naming them.
func TestNativeFenceNamesTheConstruct(t *testing.T) {
	for _, tc := range []struct{ name, source, construct string }{
		{"xml.decode", "type C = record\n    n: Int\nlet c = xml.decode(\"<c n=\\\"1\\\"/>\", C(0)) try\n", "xml.decode"},
		{"free space", "let free = file.free-space(\".\") try\n", "file.free-space"},
		{"generic choices", "type Maybe<T> = choice\n    None\n    Some(value: T)\nlet m = Maybe.Some(1)\n", "generic choice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileNative(t, tc.source)
			if err == nil {
				t.Fatalf("%s compiled; expected a not-available-in-build fence", tc.name)
			}
			if !strings.Contains(err.Error(), "not available in this build") || !strings.Contains(err.Error(), tc.construct) {
				t.Fatalf("fence mismatch: %v", err)
			}
		})
	}
}

// TestNativeTypedJSONEmission (#287): each record type gets one write and one
// read function, and a program without typed JSON gets none of it.
func TestNativeTypedJSONEmission(t *testing.T) {
	typed := `type Item = record
    type: String

type State = record
    queue: List<Item>
    notes: Map<String, Option<Int>>

let state = State([], {})
let text = json.encode(state) try
let back = json.decode(text, state) try
`
	goSource, err := compileNative(t, typed)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"func jsonWrite_State(w *zhexrt.JsonWriter, v *State) {",
		"func jsonWrite_Item(w *zhexrt.JsonWriter, v *Item) {",
		"func jsonRead_State(d *zhexrt.JsonDecoder, n *zhexrt.JsonNode, def **State) *State {",
		"func jsonRead_Item(d *zhexrt.JsonDecoder, n *zhexrt.JsonNode, def **Item) *Item {",
		`zhexrt.JsonWriteMember(w, "type", v.type_, zhexrt.JsonWriteString)`,
		`zhexrt.JsonReadList("List<Item>", jsonRead_Item)`,
		`zhexrt.JsonReadMap("Map<String, Option<Int>>", zhexrt.JsonReadOption(zhexrt.JsonReadInt))`,
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	for _, source := range []string{
		"type State = record\n    n: Int\nprint(State(1).n)\n",
		"let tree = json.parse(\"[1]\") try\nprint(json.encode(tree) try)\n",
	} {
		goSource, err := compileNative(t, source)
		if err != nil {
			t.Fatal(err)
		}
		for _, unwanted := range []string{"jsonWrite_", "jsonRead_", "JsonDecodeValue", "JsonEncodeValue"} {
			if strings.Contains(goSource, unwanted) {
				t.Fatalf("emitted Go has %q without typed JSON:\n%s", unwanted, goSource)
			}
		}
	}
}

// TestNativeTemporalEmission pins the temporal family's Go surface: all six
// built-in types map to zhexrt named types, every word routes to its shared
// runtime call, and nothing is fenced.
func TestNativeTemporalEmission(t *testing.T) {
	source := `word describe(d: Date, t: Time, dur: Duration, i: Instant, z: TimeZone, zt: ZonedDateTime) -> String
    date.to-string(d) + "|" + time.to-string(t) + "|" + duration.to-string(dur) + "|" + instant.to-string(i) + "|" + timezone.name(z) + "|" + zoned.to-string(zt)

let zone = timezone.load("UTC") try
let d = date.new(2024, 1, 1)
let t = time.new(12, 0, 0)
let dur = duration.parse("1h") try
let i = instant.parse("2024-01-01T00:00:00Z") try
let zt = zoned.new(d, t, zone)
print(describe(d, t, dur, i, zone, zt))
print(instant.to-string(zoned.instant(zt)))
print(date.to-string(date.add-days(date.parse("2024-02-29") try, 1)))
print(time.to-string(time.parse("12:34:56") try))
print(duration.to-string(duration.between(i, instant.add-duration(i, dur))))
print(int.to-string(duration.to-milliseconds(duration.new(1000000))))
print(zoned.to-string(zoned.in-zone(zoned.add-days(zoned.add-duration(zt, dur), 1), zone)))
print(instant.to-string(instant.now()))
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.Date", "zhexrt.Time", "zhexrt.Duration", "zhexrt.Instant", "zhexrt.TimeZone", "zhexrt.ZonedDateTime",
		"zhexrt.DateNew(", "zhexrt.DateParse(", "zhexrt.DateToString(", "zhexrt.DateAddDays(",
		"zhexrt.TimeNew(", "zhexrt.TimeParse(", "zhexrt.TimeToString(",
		"zhexrt.DurationNew(", "zhexrt.DurationParse(", "zhexrt.DurationToString(",
		"zhexrt.DurationBetween(", "zhexrt.DurationToMilliseconds(",
		"zhexrt.InstantNow(", "zhexrt.InstantParse(", "zhexrt.InstantToString(", "zhexrt.InstantAddDuration(",
		"zhexrt.TimeZoneLoad(", "zhexrt.TimeZoneName(",
		"zhexrt.ZonedNew(", "zhexrt.ZonedToString(", "zhexrt.ZonedInstant(",
		"zhexrt.ZonedInZone(", "zhexrt.ZonedAddDays(", "zhexrt.ZonedAddDuration(",
		`_ "time/tzdata"`,
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}

// TestNativeTemporalSleepEmission (#334) pins the two duration words' Go:
// from-milliseconds routes to the shared range-checked constructor and sleep
// to the active-cancellation seam, its Result typed zhexrt.Result[zhexrt.Unit]
// and wrapped for operation provenance, with nothing fenced and no tzdata.
func TestNativeTemporalSleepEmission(t *testing.T) {
	source := `word snooze(ms: Int) -> Result<Unit, Error>
    ok(duration.sleep(duration.from-milliseconds(ms)) try)

let nap = duration.sleep _
let ms = duration.from-milliseconds _
duration.sleep(duration.from-milliseconds(250)) try
nap(ms(1)) try
let woken = snooze(500) catch problem
    print(error.code(problem))
duration.sleep(duration.new(-1)) catch problem
    print(error.operation(problem))
print("done")
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.DurationFromMilliseconds(",
		"zhexrt.DurationSleepActive(",
		"zhexrt.WithOperation(zhexrt.DurationSleepActive(",
		`zhexrt.Result[zhexrt.Unit]`,
		"func snooze(ms zhexrt.Int, __site zhexrt.Pos) zhexrt.Result[zhexrt.Unit] {",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	if strings.Contains(goSource, "not available in this build") || strings.Contains(goSource, `_ "time/tzdata"`) {
		t.Fatalf("sleep program fenced or imports tzdata:\n%s", goSource)
	}
	// the generated program builds: the emitted closure types are valid Go
	if !strings.Contains(goSource, "func(__a0 zhexrt.Duration) zhexrt.Result[zhexrt.Unit]") {
		t.Fatalf("sleep partial closure shape:\n%s", goSource)
	}
}

// TestNativeTemporalTZDataImportOnlyWhenNeeded pins the bundled zone data
// cost: only a program that calls timezone.load imports time/tzdata.
func TestNativeTemporalTZDataImportOnlyWhenNeeded(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         bool
	}{
		{"zone program", "let z = timezone.load(\"UTC\") try\nprint(timezone.name(z))\n", true},
		{"system zone program", "let z = timezone.system() try\nprint(timezone.name(z))\n", true},
		{"date and duration", "let d = date.new(2024, 1, 1)\nprint(date.to-string(d))\nprint(duration.to-string(duration.parse(\"1h\") try))\n", false},
		{"non-temporal", "print(int.to-string(1 + 2))\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			goSource, err := compileNative(t, tc.source)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(goSource, `_ "time/tzdata"`); got != tc.want {
				t.Fatalf("time/tzdata import = %v, want %v:\n%s", got, tc.want, goSource)
			}
		})
	}
}

// TestNativeCheckerErrorsPassThrough: a type error renders exactly as
// run's, before any Go is produced.
func TestNativeCheckerErrorsPassThrough(t *testing.T) {
	_, err := compileNative(t, "print(a-b)\n")
	if err == nil || !strings.Contains(err.Error(), `native.zhex:1:7: unknown name "a-b"`) {
		t.Fatalf("err = %v", err)
	}
}

// TestNativeInlineFlowEmitsTheBlockShapes pins the one-line flow's Go: the
// try step keeps its unwrap-and-return (the backend once dropped a try flow
// step), the steps thread through calls, and a word-tail pipe assigns the
// word's result — the same emission the block form produces (#240).
func TestNativeInlineFlowEmitsTheBlockShapes(t *testing.T) {
	source := "word double(n: Int) -> Int\n    n + n\nlet n = \"42\" |> text.to-int try |> double\nword tail() -> Int\n    4 |> double\nprint(int.to-string(n + tail()))\n"
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.ToInt(",      // the try step's fallible call
		".Err != nil {",      // its unwrap propagates before the next step
		".Value",             // the unwrapped success threads into double
		"n = double(",        // the let-bound pipe's last step assigns n
		"zhexrt.I64(4)",      // the word-tail pipe's seed
		"__result = double(", // the tail pipe's step assigns the word result
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	// Exactly one unwrap: the single try step, not one per pipe.
	if got := strings.Count(goSource, ".Err != nil {"); got != 1 {
		t.Fatalf("unwrap count = %d, want 1:\n%s", got, goSource)
	}
}

// TestNativeLoopLabelsOnlyWhenNeeded: Go rejects unused labels, so loops with
// no break/continue stay unlabeled, while a loop holding a match-arm
// break/continue gets a label that the emitted control statement targets.
func TestNativeLoopLabelsOnlyWhenNeeded(t *testing.T) {
	plain := "var n = 0\nwhile n < 2\n    n = n + 1\nfor i in range(0, 2)\n    print(int.to-string(i))\nlet xs = [1]\nfor x in xs\n    print(int.to-string(x))\nfor line in file.stream(\"x\")\n    print(line)\n"
	goSource, err := compileNative(t, plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(goSource, "__zhexLoop") {
		t.Fatalf("loops without break/continue must stay unlabeled:\n%s", goSource)
	}
	labeled := "var n = 0\nwhile n < 5\n    n = n + 1\n    match Option.Some(n)\n        case Option.Some(v)\n            if v == 3\n                break\n        case Option.None\n            print(\"none\")\nprint(int.to-string(n))\n"
	goSource, err = compileNative(t, labeled)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"__zhexLoop1:", "break __zhexLoop1"} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}

func TestNativeRecursiveDefaultsFence(t *testing.T) {
	for _, source := range []string{
		"word recur(n: Int = recur()) -> Int\n    n\nprint(recur())\n",
		"word recur(n: Int, other: Int = recur(1)) -> Int\n    other\nlet f = recur(_)\nprint(f(1))\n",
	} {
		_, err := compileNative(t, source)
		if err == nil || !strings.Contains(err.Error(), "recursive word defaults is not available in this build") {
			t.Fatalf("expected positioned recursive-default fence, got %v", err)
		}
	}
}

// One program must always generate the same Go source. The embedded sources
// are keyed by path in a map, whose iteration order changes from run to run.
func TestNativeEmissionIsDeterministic(t *testing.T) {
	entry := "use a\nuse b\nuse c\n\nprint(a.one() + b.two() + c.three())\n"
	resolve := mapResolver(map[string]string{
		"a.zhex": "word one() -> Int\n    1\n",
		"b.zhex": "word two() -> Int\n    2\n",
		"c.zhex": "word three() -> Int\n    3\n",
	})
	first, err := CompileNativeSource("entry.zhex", entry, resolve)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		again, err := CompileNativeSource("entry.zhex", entry, resolve)
		if err != nil {
			t.Fatal(err)
		}
		if again != first {
			t.Fatalf("emission is not deterministic:\n%s\n---\n%s", first, again)
		}
	}
	// The sources follow their paths, the entry last.
	last := -1
	for _, path := range []string{"a.zhex", "b.zhex", "c.zhex", "entry.zhex"} {
		at := strings.Index(first, "zhexrt.Sources[\""+path+"\"]")
		if at <= last {
			t.Fatalf("sources are not listed by path:\n%s", first)
		}
		last = at
	}
	// A temporal program with a conditional tzdata import stays deterministic too.
	temporal := "let zone = timezone.load(\"America/New_York\") try\nlet d = date.new(2024, 3, 10)\nprint(zoned.to-string(zoned.new(d, time.new(2, 30, 0), zone)))\nprint(duration.to-string(duration.parse(\"1h30m\") try))\n"
	firstTemporal, err := CompileNativeSource("temporal.zhex", temporal, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(firstTemporal, `_ "time/tzdata"`) {
		t.Fatalf("temporal program misses tzdata import:\n%s", firstTemporal)
	}
	for i := 0; i < 30; i++ {
		again, err := CompileNativeSource("temporal.zhex", temporal, nil)
		if err != nil {
			t.Fatal(err)
		}
		if again != firstTemporal {
			t.Fatalf("temporal emission is not deterministic:\n%s\n---\n%s", firstTemporal, again)
		}
	}
	// A sleeping program stays deterministic too (#334).
	sleeping := "let ms = duration.from-milliseconds _\nduration.sleep(ms(250)) try\nlet nap = duration.sleep _\nnap(duration.new(-1)) try\nprint(\"done\")\n"
	firstSleep, err := CompileNativeSource("sleep.zhex", sleeping, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		again, err := CompileNativeSource("sleep.zhex", sleeping, nil)
		if err != nil {
			t.Fatal(err)
		}
		if again != firstSleep {
			t.Fatalf("sleep emission is not deterministic:\n%s\n---\n%s", firstSleep, again)
		}
	}
}

// TestNativeBytesEmission pins the native Go emitted for Bytes values and
// the bytes.* vocabulary: const emission, equality through BytesEqual,
// summary print, indexed reads/slices, and each zhexrt helper call.
func TestNativeBytesEmission(t *testing.T) {
	source := `const B = bytes.from-utf8("café")
let b = bytes.from-list([1, 2, 3]) try
print(b)
print(bytes.length(b))
print(bytes.at(b, 0))
print(b[1])
print(b[0:2])
print(b[1:])
print(b[:])
print(bytes.slice(b, 0, 1))
print(bytes.concat([b]) try)
print(bytes.to-utf8(b) catch "x")
print(bytes.to-utf8-lossy(b))
print(bytes.to-list(b)[0])
print(bytes.from-utf8("hi"))
print(B == bytes.empty())
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.BytesFromBytes([]byte{99, 97, 102, 195, 169})",
		"zhexrt.BytesFromList(",
		"zhexrt.BytesToList(",
		"zhexrt.BytesLength(",
		"zhexrt.BytesAt(",
		"zhexrt.BytesSlice(",
		"zhexrt.BytesSliceFrom(",
		"zhexrt.BytesConcat(",
		"zhexrt.BytesFromUTF8(",
		"zhexrt.BytesToUTF8(",
		"zhexrt.BytesToUTF8Lossy(",
		"zhexrt.BytesSummary(",
		"zhexrt.BytesEqual(",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
}

// TestNativeBufferEmission pins the native Go emitted for the twelve
// buffer.* words (#342): each maps to its byte-backed zhexrt helper, the
// growing and line-view words carry the call position, and nothing fences.
func TestNativeBufferEmission(t *testing.T) {
	source := `let b = buffer.new()
buffer.add-line(b, "one")
buffer.append(b, "two")
buffer.append-bytes(b, bytes.from-utf8("three"))
buffer.clear(b)
print(buffer.byte-length(b))
print(buffer.line-count(b))
print(buffer.line(b, 0) try)
buffer.set-line(b, 0, "1") try
print(buffer.to-text(b) try)
print(buffer.to-bytes(b))
print(buffer.to-text-lossy(b))
let add = buffer.append(b, _)
let push = buffer.append-bytes(b, _)
let size = buffer.byte-length _
let snap = buffer.to-bytes _
let lossy = buffer.to-text-lossy _
let strict = buffer.to-text _
defer buffer.append(b, "last")
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.BufferNew()",
		"zhexrt.BufferAddLine(",
		"zhexrt.BufferAppend(",
		"zhexrt.BufferAppendBytes(",
		"zhexrt.BufferClear(",
		"zhexrt.BufferByteLength(",
		"zhexrt.BufferLineCount(",
		"zhexrt.BufferLine(",
		"zhexrt.BufferSetLine(",
		"zhexrt.BufferToText(",
		"zhexrt.BufferToBytes(",
		"zhexrt.BufferToTextLossy(",
		`zhexrt.WithOperation(zhexrt.BufferToText(`, `"buffer.to-text")`,
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	if strings.Count(goSource, "zhexrt.BufferAppend(") != 3 {
		t.Errorf("BufferAppend emissions = %d, want 3 (call, partial, defer)", strings.Count(goSource, "zhexrt.BufferAppend("))
	}
}

// TestNativeProcessEmission pins the #333 process seam's Go surface: env.all
// snapshots through zhexrt.EnvAll, proc.open-url and proc.run route to the
// shared runtime with the active cancellation, and both Results carry the
// operation name.
func TestNativeProcessEmission(t *testing.T) {
	src := `let m = env.all()
let u = proc.open-url("https://example.com") try
let r = proc.run(["true"], ".", 1000, "", 1000, false, true, m) try
print(int.to-string(map.length(m)))
`
	goSrc, err := compileNative(t, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.EnvAll()",
		"zhexrt.ProcOpenURL(",
		"zhexrt.ProcRunActive(",
		`zhexrt.WithOperation(`,
	} {
		if !strings.Contains(goSrc, want) {
			t.Fatalf("emission lacks %q:\n%s", want, goSrc)
		}
	}
	if n := strings.Count(goSrc, "zhexrt.WithOperation("); n != 2 {
		t.Fatalf("emission wraps %d Results, want the two proc words:\n%s", n, goSrc)
	}
}

// TestNativeProcSpawnEmission pins the native Go emitted for the #352
// streaming words: each word routes to its zhexrt function through the
// Active cancellation adapters, an omitted proc.read-line timeout/max-bytes
// becomes the declared Int constants (300000 and 1048576) and an omitted
// proc.wait timeout the zero, and no word fences.
func TestNativeProcSpawnEmission(t *testing.T) {
	src := `let child = proc.spawn(["true"], ".", true, {"A": "1"}, "discard") try
proc.write-line(child, "x") try
proc.write-bytes(child, bytes.from-list([1]) try) try
proc.close-stdin(child)
let a = proc.read-line(child) try
let b = proc.read-line(child, 100) try
let c = proc.read-line(child, 100, 4096) try
let d = proc.wait(child) try
let e = proc.wait(child, 500) try
proc.kill(child)
`
	goSrc, err := compileNative(t, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.ProcSpawnActive(",
		"zhexrt.ProcWriteLineActive(",
		"zhexrt.ProcWriteBytesActive(",
		"zhexrt.ProcCloseStdin(",
		"zhexrt.ProcReadLineActive(",
		"zhexrt.ProcWaitActive(",
		"zhexrt.ProcKill(",
		"zhexrt.I64(300000), zhexrt.I64(1048576)",
		"zhexrt.I64(1048576)",
		"zhexrt.I64(0)",
	} {
		if !strings.Contains(goSrc, want) {
			t.Fatalf("emission lacks %q:\n%s", want, goSrc)
		}
	}
}

// TestNativeFileBytesReadEmission pins the native Go emitted for the #335
// file byte reads: each word routes to its zhexrt function, an omitted
// max-bytes becomes the declared Int constant (67_108_864 for
// file.read-bytes, 65_536 for file.read-chunk) at direct calls and inside
// partial closures, the chunk Result is Result[Option[Bytes]], and no
// word fences.
func TestNativeFileBytesReadEmission(t *testing.T) {
	source := `let b = file.read-bytes("p") try
let head = file.read-bytes("p", 4) try
let t = file.read-lossy("p") try
let f = file.open-bytes("p") try
let c = file.read-chunk(f) try
let d = file.read-chunk(f, 2) try
let slurp = file.read-bytes _
let next = file.read-chunk _
let pair = file.read-chunk _, 2
file.close(f)
flow "p"
    file.read-bytes try
    bytes.length
    print
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.FileReadBytes(",
		"zhexrt.FileReadLossy(",
		"zhexrt.FileOpenBytes(",
		"zhexrt.FileReadChunk(",
		// omitted defaults: the declared Int constants
		`, zhexrt.I64(67108864))`,
		`, zhexrt.I64(65536))`,
		// an explicit max-bytes passes through
		`, zhexrt.I64(4))`,
		`, zhexrt.I64(2))`,
		// operation provenance stays on every fallible call
		`zhexrt.WithOperation(zhexrt.FileReadBytes(`,
		`zhexrt.WithOperation(zhexrt.FileReadLossy(`,
		`zhexrt.WithOperation(zhexrt.FileOpenBytes(`,
		`zhexrt.WithOperation(zhexrt.FileReadChunk(`,
		// the partial closures carry the Result types and the defaults
		"func(__a0 string) zhexrt.Result[zhexrt.Bytes]",
		"func(__a0 *zhexrt.File) zhexrt.Result[zhexrt.Option[zhexrt.Bytes]]",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	if strings.Contains(goSource, "not available in this build") {
		t.Fatalf("a file byte read fenced natively:\n%s", goSource)
	}
	// Exactly the omitted-default sites carry the two constants: read-bytes
	// (direct, partial, flow) and read-chunk (direct and partial); the
	// explicit 4 and 2 never become defaults.
	if got := strings.Count(goSource, "zhexrt.I64(67108864)"); got != 3 {
		t.Errorf("file.read-bytes default emitted %d times, want 3:\n%s", got, goSource)
	}
	if got := strings.Count(goSource, "zhexrt.I64(65536)"); got != 2 {
		t.Errorf("file.read-chunk default emitted %d times, want 2:\n%s", got, goSource)
	}
}

// TestNativeNetEmission pins the #331 net seam's native emission: every
// net.* word maps to its zhexrt call, the omitted timeout-ms default emits
// 300000, the resource types map to their zhexrt pointers, and nothing is
// fenced.
func TestNativeNetEmission(t *testing.T) {
	source := `word has-stream(s: NetStream) -> Bool
    true

let empty: Map<String, List<String>> = {}
let r = net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try
let s = net.response-stream(r)
print(has-stream(s))
print(net.status(r))
print(net.status-text(r))
print(net.url(r))
let h = net.headers(r)
print(map.length(h))
net.close-response(r)
let with-timeout = net.fetch("POST", "http://127.0.0.1:1/y", empty, bytes.from-utf8("b"), 1500) try
net.close-response(with-timeout)
let get = net.fetch("GET", "http://127.0.0.1:1/z", empty, bytes.empty(), _)
let r2 = get(2500) try
net.close-response(r2)
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"zhexrt.NetFetchActive(",
		`zhexrt.WithOperation(zhexrt.NetFetchActive(`,
		"zhexrt.NetStatus(",
		"zhexrt.NetStatusText(",
		"zhexrt.NetURL(",
		"zhexrt.NetHeaders(",
		"zhexrt.NetResponseStream(",
		"zhexrt.NetCloseResponse(",
		"zhexrt.I64(300000)",
		"zhexrt.I64(1500)",
		"*zhexrt.NetResponse",
		"*zhexrt.NetStream",
	} {
		if !strings.Contains(goSource, want) {
			t.Fatalf("emitted Go misses %q:\n%s", want, goSource)
		}
	}
	if strings.Contains(goSource, "not available in this build") {
		t.Fatalf("net program fenced:\n%s", goSource)
	}
}

// TestNativeDeferNamedAndDefaultArgs verifies defer with out-of-order named
// arguments and skipped/omitted defaults compiles cleanly without fencing and
// evaluates supplied arguments in source order.
func TestNativeDeferNamedAndDefaultArgs(t *testing.T) {
	source := `word show-pair(a: Int = 1, b: Int = 2) -> Unit
    print(a)
    print(b)

word step(label: String, v: Int) -> Int
    print(label)
    v

word run() -> Unit
    defer show-pair(b: step("first", 20), a: step("second", 10))
    defer show-pair(b: 99)
    defer show-pair(7)
    print("body")

run()
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatalf("compileNative failed: %v", err)
	}
	firstAt := strings.Index(goSource, `"first"`)
	secondAt := strings.Index(goSource, `"second"`)
	if firstAt < 0 || secondAt < 0 || firstAt > secondAt {
		t.Fatalf("defer named args not evaluated in source order (first=%d, second=%d):\n%s", firstAt, secondAt, goSource)
	}
	if !strings.Contains(goSource, "zhexrt.I64(99)") {
		t.Fatalf("missing skipped-default defer argument:\n%s", goSource)
	}
}

// extractGoFunc returns the source of a top-level Go function from gofmt'd output.
func extractGoFunc(t *testing.T, src, name string) string {
	t.Helper()
	sig := "func " + name + "("
	start := strings.Index(src, sig)
	if start < 0 {
		t.Fatalf("missing function %q in:\n%s", name, src)
	}
	end := strings.Index(src[start:], "\n}\n")
	if end < 0 {
		return src[start:]
	}
	return src[start : start+end+3]
}

// TestNativeRangePlusOneFastPath verifies that omitted-step range loops emit
// the specialized +1 condition and int64 fast loop without RangeStep, while
// explicit-step loops retain RangeStep and break/continue labels stay valid.
func TestNativeRangePlusOneFastPath(t *testing.T) {
	dynamic := `word sum(a: Int, b: Int) -> Int
    var total = 0
    for n in range(a, b)
        if n == 2
            continue
        if n == 5
            break
        total += n
    total

print(sum(0, 10))
`
	goSource, err := compileNative(t, dynamic)
	if err != nil {
		t.Fatal(err)
	}
	fn := extractGoFunc(t, goSource, "sum")
	if strings.Contains(fn, "zhexrt.RangeStep(") {
		t.Fatalf("omitted-step range should not emit RangeStep:\n%s", fn)
	}
	for _, want := range []string{".Fits64()", ".AsInt64()", "zhexrt.Cmp(n, ", ") < 0", "break __zhexLoop", "continue __zhexLoop"} {
		if !strings.Contains(fn, want) {
			t.Fatalf("omitted-step range missing %q:\n%s", want, fn)
		}
	}

	literal := `var total = 0
for n in range(0, 10)
    total += n
print(total)
`
	litGo, err := compileNative(t, literal)
	if err != nil {
		t.Fatal(err)
	}
	mainFn := extractGoFunc(t, litGo, "zhexMain")
	if strings.Contains(mainFn, "zhexrt.RangeStep(") || strings.Contains(mainFn, "zhexrt.RangeNext(") {
		t.Fatalf("literal int64 range should emit direct int64 loop:\n%s", mainFn)
	}
	if !strings.Contains(mainFn, ".AsInt64()") && !strings.Contains(mainFn, "< int64(10)") && !strings.Contains(mainFn, "int64(0)") {
		t.Fatalf("literal int64 range missing int64 loop:\n%s", mainFn)
	}

	stepped := `for n in range(0, 10, 2)
    print(n)
`
	stepGo, err := compileNative(t, stepped)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stepGo, "zhexrt.RangeStep(") {
		t.Fatalf("explicit-step range must keep RangeStep:\n%s", stepGo)
	}

	wide := `for n in range(170141183460469231731687303715884105725, 170141183460469231731687303715884105727)
    print(n)
`
	wideGo, err := compileNative(t, wide)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wideGo, "zhexrt.RangeNext(") || strings.Contains(wideGo, "zhexrt.RangeStep(") {
		t.Fatalf("128-bit omitted-step range must use 128-bit fallback without RangeStep:\n%s", wideGo)
	}
}

// TestNativeLeafWordUsesCheckWordDepth verifies that proven-non-recursive leaf
// words emit CheckWordDepth without EnterWord/defer LeaveWord, while words that
// can call user code (direct, recursive, indirect, callback built-in, record
// default, json.decode) keep EnterWord/defer LeaveWord intact.
func TestNativeLeafWordUsesCheckWordDepth(t *testing.T) {
	source := `type Box = record
    v: Int = leaf(1)

word leaf(n: Int) -> Int
    let x = n * 2 + 1
    if x > 10
        return x
    x

word caller(n: Int) -> Int
    leaf(n)

word recur(n: Int) -> Int
    if n <= 0
        return 0
    recur(n - 1)

word apply-fn(f: (Int) -> Int, x: Int) -> Int
    f(x)

word mapped(xs: List<Int>) -> List<Int>
    list.map(xs, leaf)

word make-box() -> Box
    Box()

word decode-box(raw: String) -> Box
    json.decode(raw, Box(0)) try

print(caller(3))
print(recur(2))
print(apply-fn(leaf, 4))
print(list.length(mapped([1, 2])))
print(make-box().v)
print((decode-box("{}") catch Box(0)).v)
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	leafFn := extractGoFunc(t, goSource, "leaf")
	if !strings.Contains(leafFn, `zhexrt.CheckWordDepth(__site, "leaf")`) {
		t.Fatalf("leaf word must enforce depth limit via CheckWordDepth:\n%s", leafFn)
	}
	if strings.Contains(leafFn, "zhexrt.EnterWord(") || strings.Contains(leafFn, "zhexrt.LeaveWord()") {
		t.Fatalf("leaf word must omit EnterWord/defer LeaveWord:\n%s", leafFn)
	}
	for _, name := range []string{"caller", "recur", "apply_fn", "mapped", "make_box", "decode_box"} {
		fn := extractGoFunc(t, goSource, name)
		if !strings.Contains(fn, "zhexrt.EnterWord(") || !strings.Contains(fn, "zhexrt.LeaveWord()") {
			t.Fatalf("non-leaf word %q must keep depth guard:\n%s", name, fn)
		}
		if strings.Contains(fn, "defer zhexrt.LeaveWord()") {
			t.Fatalf("non-defer non-leaf word %q must omit defer zhexrt.LeaveWord():\n%s", name, fn)
		}
	}

	// A non-leaf word with defer keeps defer zhexrt.LeaveWord() and restores depth on panic.
	deferSrc := `word helper() -> Unit
    print("ok")

word with-defer() -> Int
    defer helper()
    helper()
    1

print(with-defer())
`
	deferGo, err := compileNative(t, deferSrc)
	if err != nil {
		t.Fatal(err)
	}
	withDeferFn := extractGoFunc(t, deferGo, "with_defer")
	if !strings.Contains(withDeferFn, "defer zhexrt.LeaveWord()") || !strings.Contains(withDeferFn, "zhexrt.SetDepth(__zhexDepth)") {
		t.Fatalf("defer word must keep defer zhexrt.LeaveWord() and depth restore:\n%s", withDeferFn)
	}
}

// TestNativeIsGoCall verifies the syntactic replacement for go/parser.ParseExpr
// accepts every valid Go call expression and rejects non-call expressions.
func TestNativeIsGoCall(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{`zhexrt.Print(_p1_1, "hi")`, true},
		{`zhexrt.Print(_p1_1, "a)b(c\"d\\")`, true},
		{"zhexrt.Print(_p1_1, `raw)string(`)", true},
		{`double(zhexrt.I64(2), _p1_1)`, true},
		{`pick(_p1_1)(zhexrt.I64(2))`, true},
		{`zhexrt.None[zhexrt.Int]()`, true},
		{`zhexrt.MapOf[string, zhexrt.Int](k, v)`, true},
		{"func() zhexrt.Unit {\n\treturn zhexrt.Unit{}\n}()", true},
		{`a.b.c()`, true},
		{`(zhexrt.ListLength(x) == zhexrt.I64(0))`, false},
		{`&Point{x: zhexrt.I64(1)}`, false},
		{`zhexrt.Result[zhexrt.Int]{Value: __t1, Err: __t2}`, false},
		{"func(__a0 zhexrt.Int) zhexrt.Int {\n\treturn __a0\n}", false},
		{`__t1.Value`, false},
		{`!(zhexrt.BytesEqual(a, b))`, false},
		{`a + f(b)`, false},
		{`"hello()"`, false},
		{``, false},
		{`()`, false},
		{`f(a`, false},
	}
	for _, tc := range cases {
		if got := isGoCall(tc.text); got != tc.want {
			t.Errorf("isGoCall(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestNativeHardIndexAccessorsAndLetFits64(t *testing.T) {
	source := `word main()
    let size = 4
    let xs = [1, 2, 3, 4]
    let a1: Array<Int> = array.new([size], 0)
    let a2: Array<Int> = array.new([size, size], 0)
    let a3: Array<Int> = array.new([2, 2, 2], 0)
    xs[0] = xs[1]
    a1[0] = a1[1]
    for r in range(0, size)
        for c in range(0, size)
            a2[r, c] = a2[r, c] + 1
    a3[0, 0, 0] = a3[0, 0, 1]
    let checked = xs[99] catch 0
    print(checked)
`
	goSource, err := compileNative(t, source)
	if err != nil {
		t.Fatal(err)
	}
	mainFn := extractGoFunc(t, goSource, "main_")
	for _, want := range []string{
		"zhexrt.ListGetHard(",
		"zhexrt.ListSetHard(",
		"zhexrt.ArrayGet1Hard(",
		"zhexrt.ArraySet1Hard(",
		"zhexrt.ArrayGet2Hard(",
		"zhexrt.ArraySet2Hard(",
		"zhexrt.ArrayGet(",
		"zhexrt.ArraySet(",
		"zhexrt.ListGet(",
	} {
		if !strings.Contains(mainFn, want) {
			t.Fatalf("main_ misses %q:\n%s", want, mainFn)
		}
	}
	if strings.Contains(mainFn, ".Fits64()") {
		t.Fatalf("nested range over let size = 4 must not emit runtime Fits64 splits:\n%s", mainFn)
	}
}
