package zhexrt

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

var temporalPos = At("temporal.zhex", 3, 5)

// temporalPanic runs fn and returns the *Error it panicked with, or nil.
func temporalPanic(fn func()) (got *Error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		e, ok := r.(*Error)
		if !ok {
			panic(r)
		}
		got = e
	}()
	fn()
	return nil
}

func checkTemporalError(t *testing.T, err *Error, code, operation, message string, details map[string]string) {
	t.Helper()
	if err == nil {
		t.Fatalf("wanted %s error %q, got none", code, message)
	}
	if err.Pos != temporalPos || err.Code != code || err.Operation != operation || err.Message != message {
		t.Fatalf("got pos=%+v code=%q operation=%q message=%q; want pos=%+v code=%q operation=%q message=%q",
			err.Pos, err.Code, err.Operation, err.Message, temporalPos, code, operation, message)
	}
	if len(details) != len(err.Details) {
		t.Fatalf("details = %v, want %v", err.Details, details)
	}
	for key, want := range details {
		if err.Details[key] != want {
			t.Fatalf("details[%q] = %q, want %q (all %v)", key, err.Details[key], want, err.Details)
		}
	}
}

func checkTemporalResultError[T any](t *testing.T, res Result[T], code, operation, message string) {
	t.Helper()
	if res.Err == nil {
		t.Fatalf("wanted %s Result error, got success %v", code, res.Value)
	}
	checkTemporalError(t, res.Err, code, operation, message, nil)
}

func mustTemporalZone(t *testing.T, name string) TimeZone {
	t.Helper()
	res := TimeZoneLoad(temporalPos, name)
	if res.Err != nil {
		t.Fatalf("timezone.load(%q): %v", name, res.Err)
	}
	return res.Value
}

func mustTemporalDate(t *testing.T, y, m, d int64) Date {
	t.Helper()
	return DateNew(temporalPos, I64(y), I64(m), I64(d))
}

func mustTemporalTime(t *testing.T, h, m, s int64) Time {
	t.Helper()
	return TimeNew(temporalPos, I64(h), I64(m), I64(s))
}

func mustTemporalInstant(t *testing.T, text string) Instant {
	t.Helper()
	res := InstantParse(temporalPos, text)
	if res.Err != nil {
		t.Fatalf("instant.parse(%q): %v", text, res.Err)
	}
	return res.Value
}

func TestTemporalCivilTimeOverlapGapAndHistoricalOffsets(t *testing.T) {
	zone := mustTemporalZone(t, "America/New_York").Location()
	for _, tc := range []struct {
		year              int
		month             time.Month
		day, hour, minute int
		want              string
	}{
		{2024, time.November, 3, 1, 30, "2024-11-03T05:30:00Z"},
		{2024, time.March, 10, 2, 30, "2024-03-10T07:30:00Z"},
		{2024, time.January, 12, 10, 15, "2024-01-12T15:15:00Z"},
	} {
		actual, err := resolveCivilTime(tc.year, tc.month, tc.day, tc.hour, tc.minute, 0, 0, zone)
		if err != nil || actual.UTC().Format(time.RFC3339) != tc.want {
			t.Errorf("%+v: %v, %v", tc, actual, err)
		}
	}
	for _, tc := range []struct {
		y    int
		m    time.Month
		d, h int
	}{{0, 1, 1, 0}, {2024, 2, 30, 0}, {2024, 1, 1, 24}, {10000, 1, 1, 0}} {
		if _, err := resolveCivilTime(tc.y, tc.m, tc.d, tc.h, 0, 0, 0, time.UTC); err == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
	for _, tc := range []struct {
		zone              string
		year              int
		month             time.Month
		day, hour, minute int
		want              string
	}{
		{"Australia/Lord_Howe", 2024, time.October, 6, 2, 15, "2024-10-05T15:45:00Z"},
		{"Pacific/Apia", 2011, time.December, 30, 12, 0, "2011-12-30T22:00:00Z"},
	} {
		z := mustTemporalZone(t, tc.zone).Location()
		got, err := resolveCivilTime(tc.year, tc.month, tc.day, tc.hour, tc.minute, 0, 0, z)
		if err != nil || got.UTC().Format(time.RFC3339) != tc.want {
			t.Errorf("%s: %v, %v", tc.zone, got, err)
		}
	}
	got, err := resolveCivilTime(1, 1, 1, 0, 0, 0, 0, time.UTC)
	if err != nil || got.Year() != 1 {
		t.Fatalf("minimum year: %v, %v", got, err)
	}
	paris := mustTemporalZone(t, "Europe/Paris")
	old := ZonedNew(temporalPos, mustTemporalDate(t, 1890, 1, 1), mustTemporalTime(t, 12, 0, 0), paris)
	if got, want := ZonedToString(old), "1890-01-01T12:00:00+00:09:21[Europe/Paris]"; got != want {
		t.Fatalf("Paris 1890 = %q, want %q", got, want)
	}
}

func TestTemporalDateConstructorsParseFormatAndRange(t *testing.T) {
	if got := DateToString(DateNew(temporalPos, I64(2024), I64(2), I64(29))); got != "2024-02-29" {
		t.Fatalf("date.new leap day = %q", got)
	}
	if got := DateToString(DateAddDays(temporalPos, mustTemporalDate(t, 2024, 2, 29), I64(1))); got != "2024-03-01" {
		t.Fatalf("date.add-days = %q", got)
	}
	for _, tc := range []struct {
		y, m, d                   Int
		detailY, detailM, detailD string
	}{
		{I64(2023), I64(2), I64(29), "2023", "2", "29"},
		{I64(2024), I64(0), I64(1), "2024", "0", "1"},
		{I64(2024), I64(13), I64(1), "2024", "13", "1"},
		{I64(2024), I64(1), I64(32), "2024", "1", "32"},
		{I64(0), I64(1), I64(1), "0", "1", "1"},
		{I64(10000), I64(1), I64(1), "10000", "1", "1"},
		{Max, I64(1), I64(1), "170141183460469231731687303715884105727", "1", "1"},
	} {
		err := temporalPanic(func() { DateNew(temporalPos, tc.y, tc.m, tc.d) })
		checkTemporalError(t, err, "temporal-invalid", "date.new", "invalid date components", map[string]string{"year": tc.detailY, "month": tc.detailM, "day": tc.detailD})
	}

	for _, tc := range []struct{ in, want string }{
		{"0001-01-01", "0001-01-01"},
		{"9999-12-31", "9999-12-31"},
		{"2024-02-29", "2024-02-29"},
	} {
		res := DateParse(temporalPos, tc.in)
		if res.Err != nil || DateToString(res.Value) != tc.want {
			t.Errorf("date.parse(%q) = %q, %v", tc.in, DateToString(res.Value), res.Err)
		}
	}
	for _, bad := range []string{"", "2023-02-29", "2024-1-01", "2024-01-01T00:00:00Z", "0000-01-01", "2024/01/01"} {
		checkTemporalResultError(t, DateParse(temporalPos, bad), "date-parse", "date.parse", "invalid date")
	}

	for _, tc := range []struct {
		date Date
		days Int
	}{
		{mustTemporalDate(t, 9999, 12, 31), I64(1)},
		{mustTemporalDate(t, 1, 1, 1), I64(-1)},
		{mustTemporalDate(t, 2024, 1, 1), I64(3652060)},
		{mustTemporalDate(t, 2024, 1, 1), I64(-3652060)},
		{mustTemporalDate(t, 2024, 1, 1), Max},
	} {
		err := temporalPanic(func() { DateAddDays(temporalPos, tc.date, tc.days) })
		checkTemporalError(t, err, "temporal-range", "date.add-days", "date arithmetic is outside the supported range", nil)
	}
	if got := DateToString(DateAddDays(temporalPos, mustTemporalDate(t, 1, 1, 1), I64(3652058))); got != "9999-12-31" {
		t.Fatalf("date.add-days upper edge = %q", got)
	}
}

func TestTemporalTimeConstructorsParseFormatAndRange(t *testing.T) {
	for _, tc := range []struct {
		h, m, s int64
		want    string
	}{
		{0, 0, 0, "00:00:00"},
		{23, 59, 59, "23:59:59"},
		{12, 34, 56, "12:34:56"},
	} {
		got := TimeToString(TimeNew(temporalPos, I64(tc.h), I64(tc.m), I64(tc.s)))
		if got != tc.want {
			t.Errorf("time.new(%d,%d,%d) = %q, want %q", tc.h, tc.m, tc.s, got, tc.want)
		}
	}
	for _, tc := range []struct {
		h, m, s    Int
		dh, dm, ds string
	}{
		{I64(24), I64(0), I64(0), "24", "0", "0"},
		{I64(0), I64(60), I64(0), "0", "60", "0"},
		{I64(0), I64(0), I64(60), "0", "0", "60"},
		{I64(-1), I64(0), I64(0), "-1", "0", "0"},
		{Max, I64(0), I64(0), "170141183460469231731687303715884105727", "0", "0"},
	} {
		err := temporalPanic(func() { TimeNew(temporalPos, tc.h, tc.m, tc.s) })
		checkTemporalError(t, err, "temporal-invalid", "time.new", "invalid time components", map[string]string{"hour": tc.dh, "minute": tc.dm, "second": tc.ds})
	}

	for _, tc := range []struct{ in, want string }{
		{"00:00:00", "00:00:00"},
		{"23:59:59", "23:59:59"},
		{"12:34:56.1", "12:34:56.1"},
		{"12:34:56.120000000", "12:34:56.12"},
		{"23:59:59.000000001", "23:59:59.000000001"},
	} {
		res := TimeParse(temporalPos, tc.in)
		if res.Err != nil || TimeToString(res.Value) != tc.want {
			t.Errorf("time.parse(%q) = %q, %v", tc.in, TimeToString(res.Value), res.Err)
		}
	}
	for _, bad := range []string{"", "12:00:60", "12:00:00.", "00:00:00.1234567890", "10:20:30,1", "1:02:03", "12:00"} {
		checkTemporalResultError(t, TimeParse(temporalPos, bad), "time-parse", "time.parse", "invalid time")
	}
}

func TestTemporalDurationParseFormatRangeAndMilliseconds(t *testing.T) {
	for _, tc := range []struct {
		ns   int64
		want string
	}{
		{math.MaxInt64, "2562047h47m16.854775807s"},
		{math.MinInt64, "-2562047h47m16.854775808s"},
		{0, "0s"},
		{-1, "-1ns"},
	} {
		got := DurationToString(DurationNew(temporalPos, I64(tc.ns)))
		if got != tc.want {
			t.Errorf("duration.new(%d) = %q, want %q", tc.ns, got, tc.want)
		}
	}
	wide := Int{Lo: uint64(1) << 63, Hi: 0}
	err := temporalPanic(func() { DurationNew(temporalPos, wide) })
	checkTemporalError(t, err, "temporal-range", "duration.new", "duration is outside the supported range", nil)

	for _, tc := range []struct{ in, want string }{
		{"1ns", "1ns"},
		{"2us", "2µs"},
		{"3µs", "3µs"},
		{"4ms", "4ms"},
		{"5s", "5s"},
		{"1m", "1m0s"},
		{"1h", "1h0m0s"},
		{"1.5s", "1.5s"},
		{"-1ns", "-1ns"},
		{".5s", "500ms"},
		{"1h30m", "1h30m0s"},
		{"1h2m3s4ms5µs6ns", "1h2m3.004005006s"},
	} {
		res := DurationParse(temporalPos, tc.in)
		if res.Err != nil || DurationToString(res.Value) != tc.want {
			t.Errorf("duration.parse(%q) = %q, %v", tc.in, DurationToString(res.Value), res.Err)
		}
	}
	for _, bad := range []string{"", "abc", "1x", "1.2.3s", "9223372036854775808ns"} {
		checkTemporalResultError(t, DurationParse(temporalPos, bad), "duration-parse", "duration.parse", "invalid duration")
	}

	start := mustTemporalInstant(t, "2024-01-01T00:00:00Z")
	end := mustTemporalInstant(t, "2024-01-02T00:00:00Z")
	if got := DurationToString(DurationBetween(temporalPos, start, end)); got != "24h0m0s" {
		t.Fatalf("duration.between forward = %q", got)
	}
	if got := DurationToString(DurationBetween(temporalPos, end, start)); got != "-24h0m0s" {
		t.Fatalf("duration.between reverse = %q", got)
	}

	epoch := time.Date(1000, 1, 1, 0, 0, 0, 0, time.UTC)
	maxEnd := Instant(epoch.Add(time.Duration(math.MaxInt64)))
	minEnd := Instant(time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(math.MinInt64)).Add(-time.Nanosecond))
	if got := DurationToString(DurationBetween(temporalPos, Instant(epoch), maxEnd)); got != time.Duration(math.MaxInt64).String() {
		t.Fatalf("largest representable span = %q", got)
	}
	if got := DurationToString(DurationBetween(temporalPos, maxEnd, Instant(epoch))); got != time.Duration(-math.MaxInt64).String() {
		t.Fatalf("negated largest span = %q", got)
	}
	for _, pair := range [][2]Instant{
		{Instant(epoch), Instant(time.Time(maxEnd).Add(time.Nanosecond))},
		{Instant(epoch), mustTemporalInstant(t, "9999-01-01T00:00:00Z")},
		{mustTemporalInstant(t, "9999-01-01T00:00:00Z"), minEnd},
	} {
		err := temporalPanic(func() { DurationBetween(temporalPos, pair[0], pair[1]) })
		checkTemporalError(t, err, "temporal-range", "duration.between", "duration is outside the supported range", nil)
	}

	for _, tc := range []struct {
		ns   int64
		want int64
	}{
		{1_500_000_000, 1500},
		{-1_500_000_000, -1500},
		{1_500_000, 1},
		{-1_500_000, -1},
		{999_999, 0},
		{-999_999, 0},
		{1_000_000, 1},
		{-1_000_000, -1},
	} {
		got := DurationToMilliseconds(Duration(tc.ns))
		if got != I64(tc.want) {
			t.Errorf("duration.to-milliseconds(%d) = %s, want %d", tc.ns, Str(got), tc.want)
		}
	}
}

func TestTemporalInstantParseStrictAndRange(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"2024-01-01T12:00:00+02:00", "2024-01-01T10:00:00Z"},
		{"2024-01-01T12:00:00Z", "2024-01-01T12:00:00Z"},
		{"2024-01-01T12:00:00.123456789Z", "2024-01-01T12:00:00.123456789Z"},
		{"2024-01-01T12:00:00.100Z", "2024-01-01T12:00:00.1Z"},
		{"9999-12-31T23:59:59.999999999Z", "9999-12-31T23:59:59.999999999Z"},
	} {
		res := InstantParse(temporalPos, tc.in)
		if res.Err != nil || InstantToString(res.Value) != tc.want {
			t.Errorf("instant.parse(%q) = %q, %v", tc.in, InstantToString(res.Value), res.Err)
		}
	}
	for _, bad := range []string{
		"",
		"2024-01-01T12:00:00",
		"2024-01-01T1:00:00Z",
		"2024-01-01T12:00:00,1Z",
		"2024-01-01T12:00:00+24:00",
		"2024-01-01T12:00:00+01:60",
		"0000-01-01T00:00:00Z",
		"0001-01-01T00:00:00+01:00",
		"9999-12-31T23:00:00-02:00",
		"2024-02-30T12:00:00Z",
		"2024-01-01T12:00:00.Z",
		"2024-01-01T12:00:00+00:00Z",
		"2024-01-01T12:00:00.1234567890Z",
	} {
		checkTemporalResultError(t, InstantParse(temporalPos, bad), "instant-parse", "instant.parse", "invalid instant")
	}

	origin := mustTemporalInstant(t, "2024-01-01T12:00:00Z")
	if got := InstantToString(InstantAddDuration(temporalPos, origin, Duration(1))); got != "2024-01-01T12:00:00.000000001Z" {
		t.Fatalf("instant.add-duration = %q", got)
	}
	edge := mustTemporalInstant(t, "9999-12-31T23:59:59.999999999Z")
	err := temporalPanic(func() { InstantAddDuration(temporalPos, edge, Duration(1)) })
	checkTemporalError(t, err, "temporal-range", "instant.add-duration", "instant is outside the supported range", nil)
	floor := mustTemporalInstant(t, "0001-01-01T00:00:00Z")
	err = temporalPanic(func() { InstantAddDuration(temporalPos, floor, Duration(-1)) })
	checkTemporalError(t, err, "temporal-range", "instant.add-duration", "instant is outside the supported range", nil)
}

func TestTemporalTimeZoneLoadIdentityAndZonedDST(t *testing.T) {
	for _, name := range []string{"UTC", "America/New_York"} {
		z := mustTemporalZone(t, name)
		if got := TimeZoneName(z); got != name {
			t.Errorf("timezone.name(%q) = %q", name, got)
		}
	}
	for _, tc := range []struct{ name, message string }{
		{"", "invalid time zone"},
		{"Local", "invalid time zone"},
		{"not/a/zone", "unknown time zone"},
	} {
		checkTemporalResultError(t, TimeZoneLoad(temporalPos, tc.name), "timezone-load", "timezone.load", tc.message)
	}

	ny := mustTemporalZone(t, "America/New_York")
	utc := mustTemporalZone(t, "UTC")

	gap := ZonedNew(temporalPos, mustTemporalDate(t, 2024, 3, 10), mustTemporalTime(t, 2, 30, 0), ny)
	if got, want := InstantToString(ZonedInstant(gap)), "2024-03-10T07:30:00Z"; got != want {
		t.Errorf("gap instant = %q, want %q", got, want)
	}
	if got, want := ZonedToString(gap), "2024-03-10T03:30:00-04:00[America/New_York]"; got != want {
		t.Errorf("gap display = %q, want %q", got, want)
	}
	overlap := ZonedNew(temporalPos, mustTemporalDate(t, 2024, 11, 3), mustTemporalTime(t, 1, 30, 0), ny)
	if got, want := InstantToString(ZonedInstant(overlap)), "2024-11-03T05:30:00Z"; got != want {
		t.Errorf("overlap instant = %q, want %q", got, want)
	}

	day := ZonedNew(temporalPos, mustTemporalDate(t, 2024, 3, 9), mustTemporalTime(t, 12, 0, 0), ny)
	if got, want := ZonedToString(ZonedAddDays(temporalPos, day, I64(1))), "2024-03-10T12:00:00-04:00[America/New_York]"; got != want {
		t.Errorf("zoned.add-days = %q, want %q", got, want)
	}
	if got, want := ZonedToString(ZonedAddDuration(temporalPos, day, Duration(24*time.Hour))), "2024-03-10T13:00:00-04:00[America/New_York]"; got != want {
		t.Errorf("zoned.add-duration = %q, want %q", got, want)
	}

	later := ZonedAddDuration(temporalPos, overlap, Duration(time.Hour))
	if got, want := InstantToString(ZonedInstant(later)), "2024-11-03T06:30:00Z"; got != want {
		t.Errorf("later overlap = %q, want %q", got, want)
	}
	if got, want := InstantToString(ZonedInstant(ZonedAddDays(temporalPos, later, I64(0)))), "2024-11-03T06:30:00Z"; got != want {
		t.Errorf("zoned.add-days(0) = %q, want %q", got, want)
	}
	if got, want := ZonedToString(ZonedInZone(temporalPos, overlap, utc)), "2024-11-03T05:30:00Z[UTC]"; got != want {
		t.Errorf("zoned.in-zone = %q, want %q", got, want)
	}

	paris := mustTemporalZone(t, "Europe/Paris")
	old := ZonedNew(temporalPos, mustTemporalDate(t, 1890, 1, 1), mustTemporalTime(t, 12, 0, 0), paris)
	if got, want := ZonedToString(old), "1890-01-01T12:00:00+00:09:21[Europe/Paris]"; got != want {
		t.Errorf("historical offset = %q, want %q", got, want)
	}
	if got, want := InstantToString(ZonedInstant(old)), "1890-01-01T11:50:39Z"; got != want {
		t.Errorf("historical instant = %q, want %q", got, want)
	}

	edge := ZonedNew(temporalPos, mustTemporalDate(t, 9999, 12, 31), mustTemporalTime(t, 23, 59, 59), utc)
	err := temporalPanic(func() { ZonedAddDays(temporalPos, edge, I64(1)) })
	checkTemporalError(t, err, "temporal-range", "zoned.add-days", "zoned arithmetic is outside the supported range", nil)
	err = temporalPanic(func() { ZonedAddDays(temporalPos, day, Max) })
	checkTemporalError(t, err, "temporal-range", "zoned.add-days", "zoned arithmetic is outside the supported range", nil)
	err = temporalPanic(func() { ZonedAddDuration(temporalPos, edge, Duration(time.Second)) })
	checkTemporalError(t, err, "temporal-range", "zoned.add-duration", "zoned time is outside the supported range", nil)

	west := mustTemporalZone(t, "Etc/GMT+12")
	err = temporalPanic(func() {
		ZonedNew(temporalPos, mustTemporalDate(t, 9999, 12, 31), mustTemporalTime(t, 23, 59, 59), west)
	})
	checkTemporalError(t, err, "temporal-range", "zoned.new", "zoned time is outside the supported range", nil)
	zonedMinimum := ZonedNew(temporalPos, mustTemporalDate(t, 1, 1, 1), mustTemporalTime(t, 0, 0, 0), utc)
	err = temporalPanic(func() { ZonedInZone(temporalPos, zonedMinimum, west) })
	checkTemporalError(t, err, "temporal-range", "zoned.in-zone", "zoned time is outside the supported range", nil)
}

func TestTemporalInstantNowIsWallClock(t *testing.T) {
	before := time.Now().UTC()
	got := time.Time(InstantNow())
	after := time.Now().UTC()
	if got.Before(before) || got.After(after) {
		t.Fatalf("InstantNow() = %v, want between %v and %v", got, before, after)
	}
	if got.Location() != time.UTC {
		t.Fatalf("InstantNow() location = %v, want UTC", got.Location())
	}
}

func TestTemporalErrorsCarryOperationCodeMessageDetails(t *testing.T) {
	// Hard failures and Result failures both pin the word name as the
	// operation so interpreter and native diagnostics agree.
	err := temporalPanic(func() { DateNew(temporalPos, I64(2023), I64(2), I64(29)) })
	checkTemporalError(t, err, "temporal-invalid", "date.new", "invalid date components", map[string]string{"year": "2023", "month": "2", "day": "29"})
	checkTemporalError(t, temporalPanic(func() { TimeNew(temporalPos, I64(24), I64(0), I64(0)) }), "temporal-invalid", "time.new", "invalid time components", map[string]string{"hour": "24", "minute": "0", "second": "0"})
	checkTemporalError(t, temporalPanic(func() { DurationNew(temporalPos, Max) }), "temporal-range", "duration.new", "duration is outside the supported range", nil)
	checkTemporalResultError(t, DateParse(temporalPos, "bad"), "date-parse", "date.parse", "invalid date")
	checkTemporalResultError(t, TimeParse(temporalPos, "bad"), "time-parse", "time.parse", "invalid time")
	checkTemporalResultError(t, DurationParse(temporalPos, "bad"), "duration-parse", "duration.parse", "invalid duration")
	checkTemporalResultError(t, InstantParse(temporalPos, "bad"), "instant-parse", "instant.parse", "invalid instant")
	checkTemporalResultError(t, TimeZoneLoad(temporalPos, ""), "timezone-load", "timezone.load", "invalid time zone")
	checkTemporalError(t, temporalPanic(func() { DurationFromMilliseconds(temporalPos, Max) }), "temporal-range", "duration.from-milliseconds", "duration is outside the supported range", nil)
}

// durationFromMs builds an Int from a signed 128-bit (high, low) pair.
func durationFromMs(hi int64, lo uint64) Int { return Int{Lo: lo, Hi: hi} }

func TestTemporalDurationFromMillisecondsBoundsAndRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		ms   int64
		want string
	}{
		{0, "0s"},
		{1, "1ms"},
		{-1, "-1ms"},
		{250, "250ms"},
		{1500, "1.5s"},
		{math.MinInt64 / 1_000_000, "-2562047h47m16.854s"},
		{math.MaxInt64 / 1_000_000, "2562047h47m16.854s"},
	} {
		d := DurationFromMilliseconds(temporalPos, I64(tc.ms))
		if int64(d) != tc.ms*1_000_000 {
			t.Errorf("duration.from-milliseconds(%d) = %d ns, want %d", tc.ms, int64(d), tc.ms*1_000_000)
		}
		if got := DurationToString(d); got != tc.want {
			t.Errorf("duration.from-milliseconds(%d) renders %q, want %q", tc.ms, got, tc.want)
		}
		// the round-trip law: to-milliseconds(from-milliseconds(ms)) == ms
		if got := DurationToMilliseconds(d); got != I64(tc.ms) {
			t.Errorf("to-milliseconds(from-milliseconds(%d)) = %s, want %d", tc.ms, Str(got), tc.ms)
		}
		// equivalence with duration.new over the same nanosecond count
		if DurationNew(temporalPos, I64(tc.ms*1_000_000)) != d {
			t.Errorf("duration.from-milliseconds(%d) differs from duration.new(%d)", tc.ms, tc.ms*1_000_000)
		}
	}
	if minDurationMillis != math.MinInt64/1_000_000 || maxDurationMillis != math.MaxInt64/1_000_000 {
		t.Fatalf("millisecond bounds = %d..%d, want %d..%d", minDurationMillis, maxDurationMillis, int64(math.MinInt64/1_000_000), int64(math.MaxInt64/1_000_000))
	}
	if minDurationMillis != -9223372036854 || maxDurationMillis != 9223372036854 {
		t.Fatalf("millisecond bounds = %d..%d, want -9223372036854..9223372036854", minDurationMillis, maxDurationMillis)
	}
	// the boundary products fit int64 exactly
	if int64(DurationFromMilliseconds(temporalPos, I64(maxDurationMillis))) != math.MaxInt64-775807 {
		t.Fatalf("max product = %d, want %d", int64(DurationFromMilliseconds(temporalPos, I64(maxDurationMillis))), int64(math.MaxInt64-775807))
	}
	if int64(DurationFromMilliseconds(temporalPos, I64(minDurationMillis))) != math.MinInt64+775808 {
		t.Fatalf("min product = %d, want %d", int64(DurationFromMilliseconds(temporalPos, I64(minDurationMillis))), int64(math.MinInt64+775808))
	}
	// a whole-millisecond Duration round-trips back through the constructor
	for _, ns := range []int64{0, 1_000_000, -1_000_000, 250_000_000, math.MaxInt64 / 1_000_000 * 1_000_000} {
		back := DurationFromMilliseconds(temporalPos, DurationToMilliseconds(Duration(ns)))
		if back != Duration(ns) {
			t.Errorf("from-milliseconds(to-milliseconds(%d)) = %d, want %d", ns, int64(back), ns)
		}
	}
	// a Duration with sub-millisecond precision truncates toward zero first:
	// -1.5 ms reads back as -1 ms, and from-milliseconds(-1) is -1 ms
	if got := DurationToMilliseconds(Duration(-1_500_000)); got != I64(-1) {
		t.Errorf("negative truncation = %s, want -1", Str(got))
	}
	if got := DurationFromMilliseconds(temporalPos, DurationToMilliseconds(Duration(-1_500_000))); got != Duration(-1_000_000) {
		t.Errorf("from-milliseconds of a truncated value = %d ns, want -1000000", int64(got))
	}
}

func TestTemporalDurationFromMillisecondsFailureShape(t *testing.T) {
	for _, tc := range []struct {
		name string
		ms   Int
	}{
		{"one past max", I64(9223372036855)},
		{"one past min", I64(-9223372036855)},
		{"int64 max", I64(math.MaxInt64)},
		{"int64 min", I64(math.MinInt64)},
		{"wide positive", durationFromMs(0, uint64(1)<<63)},
		{"wide negative", Max},
		{"wide max", Int{Lo: ^uint64(0), Hi: math.MaxInt64}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := temporalPanic(func() { DurationFromMilliseconds(temporalPos, tc.ms) })
			checkTemporalError(t, err, "temporal-range", "duration.from-milliseconds", "duration is outside the supported range", nil)
		})
	}
	// the boundaries themselves are accepted on both sides
	for _, ms := range []int64{-9223372036854, 9223372036854} {
		if d := DurationFromMilliseconds(temporalPos, I64(ms)); d != Duration(ms*1_000_000) {
			t.Errorf("boundary %d rejected or wrong: %d", ms, int64(d))
		}
	}
}

// withSystemZone swaps the timezone.system seams for one test: TZ, the
// /etc/localtime link, the /etc/timezone file, and the platform check.
func withSystemZone(t *testing.T, tz, link string, linkErr error, zoneFile string, fileErr error, windows bool) {
	t.Helper()
	oldGetenv, oldReadlink, oldReadFile, oldWindows := timeZoneGetenv, timeZoneReadlink, timeZoneReadFile, timeZoneWindows
	t.Cleanup(func() {
		timeZoneGetenv, timeZoneReadlink, timeZoneReadFile, timeZoneWindows = oldGetenv, oldReadlink, oldReadFile, oldWindows
	})
	timeZoneGetenv = func(key string) string {
		if key == "TZ" {
			return tz
		}
		return ""
	}
	timeZoneReadlink = func(path string) (string, error) {
		if path != "/etc/localtime" {
			return "", errors.New("unexpected readlink path")
		}
		return link, linkErr
	}
	timeZoneReadFile = func(path string) ([]byte, error) {
		if path != "/etc/timezone" {
			return nil, errors.New("unexpected read file path")
		}
		return []byte(zoneFile), fileErr
	}
	timeZoneWindows = windows
}

func TestTemporalTimeZoneSystemOrderAndFailures(t *testing.T) {
	noLink := errors.New("no /etc/localtime")
	noFile := errors.New("no /etc/timezone")
	for _, tc := range []struct {
		name      string
		tz        string
		link      string
		linkErr   error
		zoneFile  string
		fileErr   error
		windows   bool
		want      string
		wantErr   bool
		wantParts []string
	}{
		{name: "TZ name wins", tz: "America/New_York", link: "/usr/share/zoneinfo/Europe/Paris", zoneFile: "Asia/Tokyo\n", want: "America/New_York"},
		{name: "TZ leading colon", tz: ":Europe/Paris", link: "/usr/share/zoneinfo/Asia/Tokyo", zoneFile: "America/New_York\n", want: "Europe/Paris"},
		{name: "TZ zoneinfo path", tz: "/usr/share/zoneinfo/Asia/Tokyo", link: "/usr/share/zoneinfo/Europe/Paris", zoneFile: "America/New_York\n", want: "Asia/Tokyo"},
		{name: "TZ colon zoneinfo path", tz: ":/usr/share/zoneinfo/Asia/Tokyo", link: "/usr/share/zoneinfo/Europe/Paris", zoneFile: "America/New_York\n", want: "Asia/Tokyo"},
		{name: "localtime link before timezone file", link: "/usr/share/zoneinfo/Europe/Paris", zoneFile: "Asia/Tokyo\n", want: "Europe/Paris"},
		{name: "timezone file when link missing", linkErr: noLink, zoneFile: "Asia/Tokyo\nextra\n", want: "Asia/Tokyo"},
		{name: "timezone file when link lacks zoneinfo", link: "/etc/localtime", zoneFile: "  Asia/Tokyo  \n", want: "Asia/Tokyo"},
		{name: "timezone file when link zone is unknown", link: "/usr/share/zoneinfo/Not/AZone", zoneFile: "Asia/Tokyo\n", want: "Asia/Tokyo"},
		{name: "broken TZ fails without fallback", tz: "EST5EDT,M3.2.0", link: "/usr/share/zoneinfo/Europe/Paris", zoneFile: "Asia/Tokyo\n", wantErr: true, wantParts: []string{"unknown time zone"}},
		{name: "Local TZ fails", tz: "Local", link: "/usr/share/zoneinfo/Europe/Paris", zoneFile: "Asia/Tokyo\n", wantErr: true, wantParts: []string{"invalid time zone"}},
		{name: "nothing found", linkErr: noLink, fileErr: noFile, wantErr: true, wantParts: []string{"TZ", "/etc/localtime", "/etc/timezone", "timezone.load"}},
		{name: "windows ignores files", link: "/usr/share/zoneinfo/Europe/Paris", zoneFile: "Asia/Tokyo\n", windows: true, wantErr: true, wantParts: []string{"TZ", "timezone.load"}},
		{name: "windows reads TZ", tz: "Europe/Paris", link: "/usr/share/zoneinfo/Asia/Tokyo", zoneFile: "America/New_York\n", windows: true, want: "Europe/Paris"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withSystemZone(t, tc.tz, tc.link, tc.linkErr, tc.zoneFile, tc.fileErr, tc.windows)
			res := TimeZoneSystem(temporalPos)
			if tc.wantErr {
				if res.Err == nil {
					t.Fatalf("TimeZoneSystem() = %q, want error", TimeZoneName(res.Value))
				}
				if res.Err.Code != "timezone-load" || res.Err.Operation != "timezone.system" {
					t.Fatalf("error = code %q operation %q, want timezone-load/timezone.system", res.Err.Code, res.Err.Operation)
				}
				for _, part := range tc.wantParts {
					if !strings.Contains(res.Err.Message, part) {
						t.Errorf("message %q misses %q", res.Err.Message, part)
					}
				}
				return
			}
			if res.Err != nil {
				t.Fatalf("TimeZoneSystem() error = %v", res.Err)
			}
			if got := TimeZoneName(res.Value); got != tc.want {
				t.Fatalf("TimeZoneSystem() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTemporalDateTodayUsesZoneAndClock(t *testing.T) {
	oldNow := temporalNow
	t.Cleanup(func() { temporalNow = oldNow })

	fixed := time.Date(2024, 3, 10, 4, 30, 0, 0, time.UTC)
	temporalNow = func() time.Time { return fixed }
	ny := mustTemporalZone(t, "America/New_York")
	utc := mustTemporalZone(t, "UTC")
	tokyo := mustTemporalZone(t, "Asia/Tokyo")
	if got := DateToString(DateToday(ny)); got != "2024-03-09" {
		t.Errorf("date.today(New_York) = %q, want 2024-03-09", got)
	}
	if got := DateToString(DateToday(utc)); got != "2024-03-10" {
		t.Errorf("date.today(UTC) = %q, want 2024-03-10", got)
	}
	if got := DateToString(DateToday(tokyo)); got != "2024-03-10" {
		t.Errorf("date.today(Tokyo) = %q, want 2024-03-10", got)
	}

	fixed = time.Date(2024, 3, 10, 23, 30, 0, 0, time.UTC)
	la := mustTemporalZone(t, "America/Los_Angeles")
	if got := DateToString(DateToday(tokyo)); got != "2024-03-11" {
		t.Errorf("date.today(Tokyo late UTC) = %q, want 2024-03-11", got)
	}
	if got := DateToString(DateToday(la)); got != "2024-03-10" {
		t.Errorf("date.today(Los_Angeles late UTC) = %q, want 2024-03-10", got)
	}
	if got := InstantToString(InstantNow()); got != "2024-03-10T23:30:00Z" {
		t.Errorf("instant.now uses the same clock = %q", got)
	}
}
