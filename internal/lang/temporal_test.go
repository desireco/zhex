package lang

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"time"
)

func TestDateTimeDurationValues(t *testing.T) {
	source := `let date: Date = date.new(2024, 2, 29)
print(date.to-string(date.add-days(date, 1)))
let clock: Time = time.parse("12:34:56.123456789") try
print(time.to-string(clock))
let d: Duration = duration.parse("1h30m") try
print(duration.to-string(d))
print(duration.to-string(duration.new(-1)))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2024-03-01\n12:34:56.123456789\n1h30m0s\n-1ns\n" {
		t.Fatal(out.String())
	}
}

func TestTemporalInvalidAndRecoverableInputs(t *testing.T) {
	for _, source := range []string{"let d = date.new(2023,2,29)\n", "let t = time.new(24,0,0)\n", "let d = date.add-days(date.new(9999,12,31), 1)\n"} {
		if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
	source := `let value = date.parse("2023-02-29") catch problem
    print(error.code(problem))
    date.new(2020, 1, 1)
print(date.to-string(value))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "date-parse\n2020-01-01\n" {
		t.Fatal(out.String())
	}
}

func TestTemporalParsingPrecisionBoundsAndEffects(t *testing.T) {
	source := `word parse(raw: String) -> Date
    date.parse(raw) try
let earliest = parse("0001-01-01") try
print(date.to-string(earliest))
let latest = date.parse("9999-12-31") try
print(date.to-string(latest))
let clock = time.parse("23:59:59.000000001") try
print(time.to-string(clock))
`
	var out, trace bytes.Buffer
	if err := RunWithTrace("test.zhex", source, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0001-01-01\n9999-12-31\n23:59:59.000000001\n" || !strings.Contains(trace.String(), "0001-01-01") {
		t.Fatalf("output %q trace %q", out.String(), trace.String())
	}
	for _, bad := range []string{"00:00:00.1234567890", "12:00:60", "10:20:30,1"} {
		source := "let t = time.parse(\"" + bad + "\") try\n"
		if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil {
			t.Errorf("accepted time %q", bad)
		}
	}
	for _, bad := range []string{"let d = date.parse(\"2024-01-01\")\n", "let d = json.encode(date.new(2024,1,1)) try\n", "type Date = record\n    n: Int\n"} {
		if _, err := Compile("test.zhex", bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestInstantAndZonedDSTOperations(t *testing.T) {
	source := `let zone = timezone.load("America/New_York") try
let start = zoned.new(date.new(2024, 3, 9), time.new(2, 30, 0), zone)
print(zoned.to-string(zoned.add-days(start, 1)))
let span = duration.parse("24h") try
print(zoned.to-string(zoned.add-duration(start, span)))
let overlap = zoned.new(date.new(2024, 11, 3), time.new(1, 30, 0), zone)
print(instant.to-string(zoned.instant(overlap)))
let utc = timezone.load("UTC") try
print(zoned.to-string(zoned.in-zone(overlap, utc)))
let origin = instant.parse("2024-01-01T12:00:00+02:00") try
print(instant.to-string(instant.add-duration(origin, duration.new(1))))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "2024-03-10T03:30:00-04:00[America/New_York]\n2024-03-10T03:30:00-04:00[America/New_York]\n2024-11-03T05:30:00Z\n2024-11-03T05:30:00Z[UTC]\n2024-01-01T10:00:00.000000001Z\n"
	if out.String() != want {
		t.Fatalf("output %q", out.String())
	}
}

func TestInstantAndZoneInputFailures(t *testing.T) {
	for _, source := range []string{"let t = instant.parse(\"2024-01-01T12:00:00\") try\n", "let z = timezone.load(\"Local\") try\n", "let z = timezone.load(\"not/a/zone\") try\n"} {
		if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestZonedCalendarAndElapsedArithmeticDiffer(t *testing.T) {
	source := `let zone = timezone.load("America/New_York") try
let day = zoned.new(date.new(2024,3,9), time.new(12,0,0), zone)
print(zoned.to-string(zoned.add-days(day, 1)))
print(zoned.to-string(zoned.add-duration(day, duration.parse("24h") try)))
let old = zoned.new(date.new(1890,1,1), time.new(12,0,0), timezone.load("Europe/Paris") try)
print(zoned.to-string(old))
print(instant.to-string(zoned.instant(old)))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "2024-03-10T12:00:00-04:00[America/New_York]\n2024-03-10T13:00:00-04:00[America/New_York]\n1890-01-01T12:00:00+00:09:21[Europe/Paris]\n1890-01-01T11:50:39Z\n"
	if out.String() != want {
		t.Fatalf("output %q", out.String())
	}
}

func TestInstantStrictRFC3339AndYearBoundaries(t *testing.T) {
	for _, input := range []string{"0000-01-01T00:00:00Z", "2024-01-01T1:00:00Z", "2024-01-01T12:00:00,1Z", "2024-01-01T12:00:00+24:00", "2024-01-01T12:00:00+01:60", "0001-01-01T00:00:00+01:00", "9999-12-31T23:00:00-02:00"} {
		source := "let x = instant.parse(\"" + input + "\") try\n"
		if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
	source := "let i = instant.parse(\"9999-12-31T23:59:59.999999999Z\") try\nlet x = instant.add-duration(i, duration.new(1))\n"
	if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil {
		t.Fatal("accepted instant overflow")
	}
}

func TestZonedAddZeroDaysPreservesLaterOverlapInstant(t *testing.T) {
	source := `let zone = timezone.load("America/New_York") try
let first = zoned.new(date.new(2024,11,3), time.new(1,30,0), zone)
let later = zoned.add-duration(first, duration.parse("1h") try)
print(instant.to-string(zoned.instant(later)))
print(instant.to-string(zoned.instant(zoned.add-days(later, 0))))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2024-11-03T06:30:00Z\n2024-11-03T06:30:00Z\n" {
		t.Fatal(out.String())
	}
}

func TestTemporalInvalidComponentDetailsAndOrigin(t *testing.T) {
	p, err := Compile("test.zhex", "let value = date.new(2023, 2, 29)\n")
	if err != nil {
		t.Fatal(err)
	}
	err = p.RunWithOptions(strings.NewReader(""), &bytes.Buffer{}, RunOptions{})
	d, ok := err.(*diagnostic)
	if !ok || d.operation != "date.new" || d.pos.line != 1 || d.details["year"] != "2023" || d.details["month"] != "2" || d.details["day"] != "29" {
		t.Fatalf("error %v", err)
	}
}

func TestTimezoneNamePreservesLoadedIdentity(t *testing.T) {
	source := `let utc = timezone.load("UTC") try
print(timezone.name(utc))
let zone = timezone.load("America/New_York") try
print(timezone.name(zone))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "UTC\nAmerica/New_York\n" {
		t.Fatalf("zone names %q", out.String())
	}
	if _, err := Compile("test.zhex", "print(timezone.name(\"UTC\"))\n"); err == nil {
		t.Fatal("accepted String in place of TimeZone")
	}
}

// TestTemporalAdapterErrorParity pins the shared-runtime adapter's contract:
// caught parse/load failures keep their code, operation, and message, hard
// constructor failures keep their details, and unhandled failures render the
// exact positioned first line.
func TestTemporalAdapterErrorParity(t *testing.T) {
	source := `let a = date.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    date.new(2020, 1, 1)
let b = time.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    time.new(0, 0, 0)
let c = duration.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    duration.new(0)
let d = instant.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    instant.now()
let z = timezone.load("not/a/zone") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    timezone.load("UTC") try
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "date-parse|date.parse|invalid date\n" +
		"time-parse|time.parse|invalid time\n" +
		"duration-parse|duration.parse|invalid duration\n" +
		"instant-parse|instant.parse|invalid instant\n" +
		"timezone-load|timezone.load|unknown time zone\n"
	if out.String() != want {
		t.Fatalf("caught errors = %q, want %q", out.String(), want)
	}
	p, err := Compile("test.zhex", "let value = date.new(2023, 2, 29)\n")
	if err != nil {
		t.Fatal(err)
	}
	err = p.RunWithOptions(strings.NewReader(""), &bytes.Buffer{}, RunOptions{})
	if err == nil || !strings.HasPrefix(err.Error(), "test.zhex:1:13: invalid date components") {
		t.Fatalf("unhandled date.new = %v", err)
	}
	d, ok := err.(*diagnostic)
	if !ok || d.operation != "date.new" || d.details["year"] != "2023" || d.details["month"] != "2" || d.details["day"] != "29" {
		t.Fatalf("date.new diagnostic = %#v", err)
	}
}

// TestDurationBetweenRange pins the span fence: Time.Sub saturates at the
// Duration bounds, so a span beyond the largest representable duration must
// fail temporal-range instead of silently clamping, on both directions.
func TestDurationBetweenRange(t *testing.T) {
	span := func(start, end string) string {
		return "let a = instant.parse(\"" + start + "\") try\nlet b = instant.parse(\"" + end + "\") try\nprint(duration.to-string(duration.between(a, b)))\n"
	}
	epoch := time.Date(1000, 1, 1, 0, 0, 0, 0, time.UTC)
	maxEnd := epoch.Add(time.Duration(math.MaxInt64))
	minEnd := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(math.MinInt64)).Add(-time.Nanosecond)
	var out bytes.Buffer
	if err := Run("test.zhex", span("1000-01-01T00:00:00Z", maxEnd.Format(time.RFC3339Nano)), strings.NewReader(""), &out); err != nil || out.String() != time.Duration(math.MaxInt64).String()+"\n" {
		t.Fatalf("largest representable span: err %v output %q", err, out.String())
	}
	out.Reset()
	if err := Run("test.zhex", span(maxEnd.Format(time.RFC3339Nano), "1000-01-01T00:00:00Z"), strings.NewReader(""), &out); err != nil || out.String() != time.Duration(-math.MaxInt64).String()+"\n" {
		t.Fatalf("negated largest span: err %v output %q", err, out.String())
	}
	out.Reset()
	if err := Run("test.zhex", span("2024-01-01T00:00:00Z", "2024-01-02T00:00:00Z"), strings.NewReader(""), &out); err != nil || out.String() != "24h0m0s\n" {
		t.Fatalf("ordinary span: err %v output %q", err, out.String())
	}
	for _, pair := range [][2]string{
		{"1000-01-01T00:00:00Z", maxEnd.Add(time.Nanosecond).Format(time.RFC3339Nano)},
		{"1000-01-01T00:00:00Z", "9999-01-01T00:00:00Z"},
		{"9999-01-01T00:00:00Z", minEnd.Format(time.RFC3339Nano)},
	} {
		var sink bytes.Buffer
		err := Run("test.zhex", span(pair[0], pair[1]), strings.NewReader(""), &sink)
		if err == nil {
			t.Errorf("accepted span %s..%s", pair[0], pair[1])
			continue
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"temporal-range"`) {
			t.Fatalf("wanted code temporal-range for %s..%s, got %s", pair[0], pair[1], report)
		}
	}
}

func TestTimezoneSystemAndDateTodayInInterpreter(t *testing.T) {
	t.Setenv("TZ", "America/New_York")
	source := `let zone = timezone.system() try
print(timezone.name(zone))
print(date.to-string(date.today(zone)))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || lines[0] != "America/New_York" {
		t.Fatalf("output %q", out.String())
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now().In(ny).Format("2006-01-02")
	after := time.Now().In(ny).Format("2006-01-02")
	if lines[1] != before && lines[1] != after {
		t.Fatalf("date.today = %q, want %q or %q", lines[1], before, after)
	}

	t.Setenv("TZ", "EST5EDT,M3.2.0")
	source = `let zone = timezone.system() catch problem
    print(error.code(problem) + "|" + error.operation(problem))
    print(error.message(problem))
    timezone.load("UTC") try
print(timezone.name(zone))
`
	var broken bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &broken); err != nil {
		t.Fatal(err)
	}
	brokenLines := strings.Split(strings.TrimSpace(broken.String()), "\n")
	if len(brokenLines) != 3 || brokenLines[0] != "timezone-load|timezone.system" || brokenLines[1] != "unknown time zone" || brokenLines[2] != "UTC" {
		t.Fatalf("broken TZ output %q", broken.String())
	}

	for _, source := range []string{
		"print(date.today(\"UTC\"))\n",
		"print(timezone.system(1))\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
	source = `let zone = timezone.load("UTC") try
let d: Date = date.today(zone)
print(date.to-string(date.add-days(d, 1)))
`
	var typed bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &typed); err != nil {
		t.Fatal(err)
	}
}
