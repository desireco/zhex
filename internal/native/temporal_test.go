package native

import (
	"strings"
	"testing"
	"time"
)

func TestNativeTemporalDateAndTime(t *testing.T) {
	diffCase(t, "temporal_date_time", `let d = date.new(2024, 2, 29)
print(date.to-string(d))
print(date.to-string(date.add-days(d, 1)))
print(date.to-string(date.parse("0001-01-01") try))
print(date.to-string(date.parse("9999-12-31") try))
print(time.to-string(time.new(23, 59, 59)))
print(time.to-string(time.parse("12:34:56.120000000") try))
let badDate = date.parse("2023-02-29") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    date.new(2024, 1, 1)
print(date.to-string(badDate))
let badTime = time.parse("12:00:60") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    time.new(0, 0, 0)
print(time.to-string(badTime))
`, "")
}

func TestNativeTemporalDuration(t *testing.T) {
	diffCase(t, "temporal_duration", `print(duration.to-string(duration.new(1500000000)))
print(duration.to-string(duration.new(-1)))
print(duration.to-string(duration.parse("1h2m3s4ms5µs6ns") try))
print(duration.to-string(duration.parse(".5s") try))
let a = instant.parse("2024-01-01T00:00:00Z") try
let b = instant.parse("2024-01-02T00:00:00Z") try
print(duration.to-string(duration.between(a, b)))
print(duration.to-string(duration.between(b, a)))
print(int.to-string(duration.to-milliseconds(duration.parse("1500ms") try)))
print(int.to-string(duration.to-milliseconds(duration.parse("-1500ms") try)))
let parse = duration.parse(_)
print(duration.to-string(parse("2h") try))
let bad = duration.parse("nope") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    duration.new(0)
print(duration.to-string(bad))
`, "")
	diffCase(t, "temporal_duration_wide", "let d = duration.new(170141183460469231731687303715884105727)\n", "")
	diffCase(t, "temporal_duration_span", `let a = instant.parse("2024-01-01T00:00:00Z") try
let b = instant.parse("9999-01-01T00:00:00Z") try
print(duration.to-string(duration.between(a, b)))
`, "")
}

func TestNativeTemporalInstantAndZoned(t *testing.T) {
	diffCase(t, "temporal_instant_zoned", `let zone = timezone.load("America/New_York") try
print(timezone.name(zone))
let utc = timezone.load("UTC") try
print(timezone.name(utc))
let origin = instant.parse("2024-01-01T12:00:00+02:00") try
print(instant.to-string(origin))
print(instant.to-string(instant.add-duration(origin, duration.new(1))))
let gap = zoned.new(date.new(2024, 3, 10), time.new(2, 30, 0), zone)
print(zoned.to-string(gap))
print(instant.to-string(zoned.instant(gap)))
let overlap = zoned.new(date.new(2024, 11, 3), time.new(1, 30, 0), zone)
print(zoned.to-string(overlap))
print(instant.to-string(zoned.instant(overlap)))
let day = zoned.new(date.new(2024, 3, 9), time.new(12, 0, 0), zone)
print(zoned.to-string(zoned.add-days(day, 1)))
print(zoned.to-string(zoned.add-duration(day, duration.parse("24h") try)))
let later = zoned.add-duration(overlap, duration.parse("1h") try)
print(instant.to-string(zoned.instant(later)))
print(instant.to-string(zoned.instant(zoned.add-days(later, 0))))
print(zoned.to-string(zoned.in-zone(overlap, utc)))
let paris = timezone.load("Europe/Paris") try
let old = zoned.new(date.new(1890, 1, 1), time.new(12, 0, 0), paris)
print(zoned.to-string(old))
print(instant.to-string(zoned.instant(old)))
`, "")
}

func TestNativeTemporalDiagnostics(t *testing.T) {
	diffCase(t, "temporal_diagnostics_caught", `let d = date.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    date.new(2024, 1, 1)
let t = time.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    time.new(0, 0, 0)
let dur = duration.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    duration.new(0)
let inst = instant.parse("bad") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    instant.parse("2024-01-01T00:00:00Z") try
let zone = timezone.load("not/a/zone") catch e
    print(error.code(e) + "|" + error.operation(e) + "|" + error.message(e))
    timezone.load("UTC") try
print(date.to-string(d))
print(time.to-string(t))
print(duration.to-string(dur))
print(instant.to-string(inst))
print(timezone.name(zone))
`, "")
	for _, tc := range []struct{ name, source string }{
		{"date_new_invalid", "let d = date.new(2023, 2, 29)\n"},
		{"time_new_invalid", "let t = time.new(24, 0, 0)\n"},
		{"date_add_days_range", "let d = date.add-days(date.new(9999, 12, 31), 1)\n"},
		{"duration_new_range", "let d = duration.new(170141183460469231731687303715884105727)\n"},
		{"duration_between_range", "let a = instant.parse(\"2024-01-01T00:00:00Z\") try\nlet b = instant.parse(\"9999-01-01T00:00:00Z\") try\nprint(duration.to-string(duration.between(a, b)))\n"},
		{"instant_add_duration_range", "let i = instant.parse(\"9999-12-31T23:59:59.999999999Z\") try\nprint(instant.to-string(instant.add-duration(i, duration.new(1))))\n"},
		{"zoned_add_days_range", "let z = timezone.load(\"UTC\") try\nlet d = zoned.new(date.new(9999, 12, 31), time.new(23, 59, 59), z)\nprint(zoned.to-string(zoned.add-days(d, 1)))\n"},
		{"top_level_try_date_parse", "let d = date.parse(\"bad\") try\n"},
		{"top_level_try_timezone_load", "let z = timezone.load(\"Local\") try\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diffCase(t, "temporal_diag_"+tc.name, tc.source, "")
		})
	}
}

func TestNativeTemporalValuesInAggregates(t *testing.T) {
	diffCase(t, "temporal_aggregates", `type Stamp = record
    when: Instant
    dur: Duration

type Event = choice
    Tick(at: Instant)
    Day(date: Date)

word stampText(s: Stamp) -> String
    instant.to-string(s.when) + "|" + duration.to-string(s.dur)

word eventText(e: Event) -> String
    match e
        case Event.Tick(at)
            instant.to-string(at)
        case Event.Day(date)
            date.to-string(date)

word addDay(d: Date) -> Date
    date.add-days(d, 1)

let base = instant.parse("2024-01-01T00:00:00Z") try
let s = Stamp(base, duration.parse("1h30m") try)
print(stampText(s))
print(eventText(Event.Tick(base)))
print(eventText(Event.Day(date.new(2024, 2, 29))))
let dates: List<Date> = [date.new(2024, 1, 1), date.new(2024, 2, 29)]
let mapped = list.map(dates, addDay(_))
for d in mapped
    print(date.to-string(d))
let opt: Option<Instant> = Option.Some(base)
match opt
    case Option.Some(i)
        print(instant.to-string(i))
    case Option.None
        print("none")
let z = timezone.load("UTC") try
let t = time.new(12, 0, 0)
let zonedDay = zoned.new(date.new(2024, 3, 9), t, z)
flow zonedDay
    zoned.add-days 1
    zoned.to-string
    print
`, "")
}

func TestNativeInstantNowRelation(t *testing.T) {
	requireGo(t)
	binary := compileAndBuild(t, "instant_now", "print(instant.to-string(instant.now()))\n")
	start := time.Now().UTC()
	out, stderr, code := runBinary(t, binary, "")
	end := time.Now().UTC()
	if code != 0 || stderr != "" {
		t.Fatalf("instant.now run: code=%d stderr=%q", code, stderr)
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("instant.now output %q: %v", out, err)
	}
	if parsed.Before(start) || parsed.After(end) {
		t.Fatalf("instant.now = %v, want between %v and %v", parsed, start, end)
	}
	diffCase(t, "instant_now_order", `let a = instant.now()
let b = instant.now()
print(duration.to-milliseconds(duration.between(a, b)) >= 0)
`, "")
}
