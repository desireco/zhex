package zhexrt

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// The temporal types and words, moved from the interpreter's host
// functions: the same parsing, formatting, civil-time resolution, DST
// rules, diagnostic codes, operations, and details.

// Distinct named Go types; Date/Time/Instant/ZonedDateTime are defined over
// time.Time so interpreter conversion is zero-allocation and native values
// cannot be confused with each other.
type Duration int64                        // signed 64-bit nanoseconds
type Date time.Time                        // UTC midnight, Gregorian year 1..9999
type Time time.Time                        // year-1 UTC, local time-of-day + ns
type Instant time.Time                     // UTC instant
type ZonedDateTime time.Time               // instant carrying its *time.Location
type TimeZone struct{ loc *time.Location } // unexported; constructors below

// TimeZoneAt wraps a loaded location as a TimeZone value.
func TimeZoneAt(loc *time.Location) TimeZone { return TimeZone{loc: loc} }

// Location returns the underlying location for interpreter storage.
func (z TimeZone) Location() *time.Location { return z.loc }

// Name returns the zone's loaded identity (UTC, America/New_York, ...).
func (z TimeZone) Name() string {
	if z.loc == nil {
		return ""
	}
	return z.loc.String()
}

// The three text validators are hand-written instead of package-level
// regexps so the Go linker can drop regexp entirely from non-temporal
// native programs. They keep the anchored ASCII-only patterns' contract:
// dateText was ^[0-9]{4}-[0-9]{2}-[0-9]{2}$, timeText was
// ^[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?$, and instantText was
// ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-][0-9]{2}:[0-9]{2})$.
func asciiDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func validDateText(s string) bool {
	return len(s) == 10 && s[4] == '-' && s[7] == '-' && asciiDigits(s[:4]) && asciiDigits(s[5:7]) && asciiDigits(s[8:])
}

func validClockText(s string) bool {
	return len(s) == 8 && s[2] == ':' && s[5] == ':' && asciiDigits(s[:2]) && asciiDigits(s[3:5]) && asciiDigits(s[6:])
}

func validTimeText(s string) bool {
	if len(s) < 8 || !validClockText(s[:8]) {
		return false
	}
	if len(s) == 8 {
		return true
	}
	return len(s) >= 10 && len(s) <= 18 && s[8] == '.' && asciiDigits(s[9:])
}

func validInstantText(s string) bool {
	if len(s) < 20 || s[10] != 'T' || !validDateText(s[:10]) || !validClockText(s[11:19]) {
		return false
	}
	rest := s[19:]
	if rest[0] == '.' {
		n := 1
		for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
			n++
		}
		if n < 2 || n > 10 {
			return false
		}
		rest = rest[n:]
	}
	if rest == "Z" {
		return true
	}
	return len(rest) == 6 && (rest[0] == '+' || rest[0] == '-') && asciiDigits(rest[1:3]) && rest[3] == ':' && asciiDigits(rest[4:6])
}

// The widest spans a Duration can hold; Time.Sub saturates at these bounds,
// so duration.between fences against them before reading the span.
const (
	maxSpanDuration = time.Duration(math.MaxInt64)
	minSpanDuration = time.Duration(math.MinInt64)
)

func temporalError(pos Pos, code, operation, message string, details map[string]string) *Error {
	return &Error{Pos: pos, Code: code, Message: message, Operation: operation, Details: details}
}

func temporalResultError[T any](pos Pos, code, operation, message string) Result[T] {
	return Result[T]{Err: temporalError(pos, code, operation, message, nil)}
}

func temporalComponents(pos Pos, code, operation, message string, a string, av Int, b string, bv Int, c string, cv Int) *Error {
	return temporalError(pos, code, operation, message, map[string]string{a: Str(av), b: Str(bv), c: Str(cv)})
}

// DateNew is date.new.
func DateNew(pos Pos, year, month, day Int) Date {
	if !componentFits(year) || !componentFits(month) || !componentFits(day) ||
		year.AsInt64() < 1 || year.AsInt64() > 9999 || month.AsInt64() < 1 || month.AsInt64() > 12 || day.AsInt64() < 1 || day.AsInt64() > 31 {
		panic(temporalComponents(pos, "temporal-invalid", "date.new", "invalid date components", "year", year, "month", month, "day", day))
	}
	v := time.Date(int(year.AsInt64()), time.Month(month.AsInt64()), int(day.AsInt64()), 0, 0, 0, 0, time.UTC)
	if v.Month() != time.Month(month.AsInt64()) {
		panic(temporalComponents(pos, "temporal-invalid", "date.new", "invalid date components", "year", year, "month", month, "day", day))
	}
	return Date(v)
}

// DateParse is date.parse.
func DateParse(pos Pos, text string) Result[Date] {
	v, err := time.Parse("2006-01-02", text)
	if err != nil || !validDateText(text) || v.Year() < 1 {
		return temporalResultError[Date](pos, "date-parse", "date.parse", "invalid date")
	}
	return Ok(Date(v))
}

// DateToString is date.to-string.
func DateToString(d Date) string { return time.Time(d).Format("2006-01-02") }

// DateAddDays is date.add-days.
func DateAddDays(pos Pos, d Date, days Int) Date {
	if !componentFits(days) || days.AsInt64() < -3652059 || days.AsInt64() > 3652059 {
		panic(temporalError(pos, "temporal-range", "date.add-days", "date arithmetic is outside the supported range", nil))
	}
	v := time.Time(d).AddDate(0, 0, int(days.AsInt64()))
	if v.Year() < 1 || v.Year() > 9999 {
		panic(temporalError(pos, "temporal-range", "date.add-days", "date arithmetic is outside the supported range", nil))
	}
	return Date(v)
}

// TimeNew is time.new.
func TimeNew(pos Pos, hour, minute, second Int) Time {
	if !componentFits(hour) || !componentFits(minute) || !componentFits(second) ||
		hour.AsInt64() < 0 || hour.AsInt64() > 23 || minute.AsInt64() < 0 || minute.AsInt64() > 59 || second.AsInt64() < 0 || second.AsInt64() > 59 {
		panic(temporalComponents(pos, "temporal-invalid", "time.new", "invalid time components", "hour", hour, "minute", minute, "second", second))
	}
	return Time(time.Date(1, 1, 1, int(hour.AsInt64()), int(minute.AsInt64()), int(second.AsInt64()), 0, time.UTC))
}

// TimeParse is time.parse.
func TimeParse(pos Pos, text string) Result[Time] {
	v, err := time.Parse("15:04:05", text)
	if err != nil || !validTimeText(text) {
		return temporalResultError[Time](pos, "time-parse", "time.parse", "invalid time")
	}
	return Ok(Time(v))
}

// TimeToString is time.to-string.
func TimeToString(t Time) string { return time.Time(t).Format("15:04:05.999999999") }

// DurationNew is duration.new.
func DurationNew(pos Pos, ns Int) Duration {
	if !ns.Fits64() {
		panic(temporalError(pos, "temporal-range", "duration.new", "duration is outside the supported range", nil))
	}
	return Duration(ns.AsInt64())
}

// DurationParse is duration.parse.
func DurationParse(pos Pos, text string) Result[Duration] {
	v, err := time.ParseDuration(text)
	if err != nil {
		return temporalResultError[Duration](pos, "duration-parse", "duration.parse", "invalid duration")
	}
	return Ok(Duration(int64(v)))
}

// DurationToString is duration.to-string.
func DurationToString(d Duration) string { return time.Duration(d).String() }

// DurationBetween is duration.between. Time.Sub saturates at the Duration
// bounds, so the span is compared against the largest representable
// duration before Sub runs; the clamp cannot mask an out-of-range result.
func DurationBetween(pos Pos, start, end Instant) Duration {
	s, e := time.Time(start), time.Time(end)
	if e.After(s.Add(maxSpanDuration)) || e.Before(s.Add(minSpanDuration)) {
		panic(temporalError(pos, "temporal-range", "duration.between", "duration is outside the supported range", nil))
	}
	return Duration(int64(e.Sub(s)))
}

// DurationToMilliseconds is duration.to-milliseconds.
func DurationToMilliseconds(d Duration) Int {
	return I64(time.Duration(d).Milliseconds())
}

// The widest whole milliseconds a Duration can hold: the signed 64-bit
// nanosecond range divided by 1_000_000, truncated toward zero.
const (
	minDurationMillis int64 = math.MinInt64 / 1_000_000
	maxDurationMillis int64 = math.MaxInt64 / 1_000_000
)

// DurationFromMilliseconds is duration.from-milliseconds: ms * 1_000_000
// nanoseconds. The range is checked before the multiplication, so the
// product can never overflow; an ms outside
// [-9223372036854, 9223372036854] (or beyond int64) fails temporal-range
// with the duration.new message.
func DurationFromMilliseconds(pos Pos, ms Int) Duration {
	if !ms.Fits64() || ms.AsInt64() < minDurationMillis || ms.AsInt64() > maxDurationMillis {
		panic(temporalError(pos, "temporal-range", "duration.from-milliseconds", "duration is outside the supported range", nil))
	}
	return Duration(ms.AsInt64() * 1_000_000)
}

// DurationSleep is duration.sleep. A pending cancellation is consumed first,
// for every d, and fails with the cataloged cancelled error for
// duration.sleep. A non-positive d then returns Ok(Unit) at once. A positive
// d blocks on a timer until it fires (Ok) or the cancellation wakes it
// (Err); the timer is stopped on early exit, and the wake consumes the
// cancellation so a later turn can be cancelled again. A timer that fires
// leaves a late signal pending for the next interruptible call. A nil cancel
// blocks plainly with time.Sleep. Both waits use Go's monotonic clock.
func DurationSleep(pos Pos, d Duration, cancel *Cancel) Result[Unit] {
	if cancel.Consume() {
		return CancelledResult[Unit](pos, "duration.sleep")
	}
	if d <= 0 {
		return Ok(Unit{})
	}
	if cancel == nil {
		time.Sleep(time.Duration(d))
		return Ok(Unit{})
	}
	deadline := time.Now().Add(time.Duration(d))
	timer := time.NewTimer(time.Duration(d))
	defer timer.Stop()
	wait := cancel.Wait()
	for {
		select {
		case <-timer.C:
			return Ok(Unit{})
		case <-wait:
			if cancel.Consume() {
				return CancelledResult[Unit](pos, "duration.sleep")
			}
			if !time.Now().Before(deadline) {
				return Ok(Unit{})
			}
			wait = cancel.Wait()
		}
	}
}

// DurationSleepActive is DurationSleep against the cancellation installed by
// Run for compiled native programs; with none installed it sleeps plainly.
func DurationSleepActive(pos Pos, d Duration) Result[Unit] {
	return DurationSleep(pos, d, activeCancel)
}

// The host seams behind the clock and timezone.system: tests swap them to
// pin the clock and the environment/files the system zone comes from.
var (
	temporalNow      = time.Now
	timeZoneGetenv   = os.Getenv
	timeZoneReadlink = os.Readlink
	timeZoneReadFile = os.ReadFile
	timeZoneWindows  = runtime.GOOS == "windows"
)

// InstantNow is instant.now: the only impure temporal word.
func InstantNow() Instant { return Instant(temporalNow().UTC()) }

// InstantParse is instant.parse.
func InstantParse(pos Pos, text string) Result[Instant] {
	valid := validInstantText(text)
	if valid && text[len(text)-1] != 'Z' {
		h, _ := strconv.Atoi(text[len(text)-5 : len(text)-3])
		m, _ := strconv.Atoi(text[len(text)-2:])
		valid = h <= 23 && m <= 59
	}
	v, err := time.Parse(time.RFC3339Nano, text)
	if !valid || err != nil || !validTemporal(v) {
		return temporalResultError[Instant](pos, "instant-parse", "instant.parse", "invalid instant")
	}
	return Ok(Instant(v.UTC()))
}

// InstantToString is instant.to-string.
func InstantToString(i Instant) string {
	return time.Time(i).UTC().Format(time.RFC3339Nano)
}

// InstantAddDuration is instant.add-duration.
func InstantAddDuration(pos Pos, i Instant, d Duration) Instant {
	v := time.Time(i).Add(time.Duration(d))
	if !validTemporal(v) {
		panic(temporalError(pos, "temporal-range", "instant.add-duration", "instant is outside the supported range", nil))
	}
	return Instant(v.UTC())
}

// TimeZoneLoad is timezone.load.
func TimeZoneLoad(pos Pos, name string) Result[TimeZone] {
	if name == "" || name == "Local" {
		return temporalResultError[TimeZone](pos, "timezone-load", "timezone.load", "invalid time zone")
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return temporalResultError[TimeZone](pos, "timezone-load", "timezone.load", "unknown time zone")
	}
	return Ok(TimeZoneAt(zone))
}

// zoneinfoName extracts the IANA name after the last "zoneinfo/" segment of
// a zone path, or reports that the path does not name a zoneinfo folder.
func zoneinfoName(path string) (string, bool) {
	const marker = "zoneinfo/"
	at := strings.LastIndex(path, marker)
	if at < 0 {
		return "", false
	}
	name := path[at+len(marker):]
	return name, name != ""
}

// TimeZoneSystem is timezone.system: the computer's own zone by its IANA
// name. TZ (when non-empty) is authoritative and a broken value fails
// instead of being passed over; otherwise the /etc/localtime link and then
// the first line of /etc/timezone are tried. Windows reads TZ only.
func TimeZoneSystem(pos Pos) Result[TimeZone] {
	if tz := timeZoneGetenv("TZ"); tz != "" {
		name := tz
		if strings.HasPrefix(name, ":") {
			name = name[1:]
		}
		if suffix, ok := zoneinfoName(name); ok {
			name = suffix
		}
		res := TimeZoneLoad(pos, name)
		if res.Err != nil {
			res.Err.Operation = "timezone.system"
		}
		return res
	}
	if !timeZoneWindows {
		if target, err := timeZoneReadlink("/etc/localtime"); err == nil {
			if suffix, ok := zoneinfoName(strings.TrimSpace(target)); ok {
				if res := TimeZoneLoad(pos, suffix); res.Err == nil {
					return res
				}
			}
		}
		if raw, err := timeZoneReadFile("/etc/timezone"); err == nil {
			line := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
			if line != "" {
				if res := TimeZoneLoad(pos, line); res.Err == nil {
					return res
				}
			}
		}
	}
	places := "TZ"
	if !timeZoneWindows {
		places = "TZ, /etc/localtime, or /etc/timezone"
	}
	return temporalResultError[TimeZone](pos, "timezone-load", "timezone.system",
		"no time zone found in "+places+"; name one with timezone.load")
}

// TimeZoneName is timezone.name.
func TimeZoneName(z TimeZone) string { return z.Name() }

// DateToday is date.today: the calendar day at the current instant in zone.
func DateToday(zone TimeZone) Date { return DateAt(InstantNow(), zone) }

// DateAt is the calendar day in zone at the instant now.
func DateAt(now Instant, zone TimeZone) Date {
	year, month, day := time.Time(now).In(zone.Location()).Date()
	return Date(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

// ZonedNew is zoned.new.
func ZonedNew(pos Pos, date Date, clock Time, zone TimeZone) ZonedDateTime {
	d, t := time.Time(date), time.Time(clock)
	v, err := resolveCivilTime(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), zone.Location())
	if err != nil || !validTemporal(v) {
		panic(temporalError(pos, "temporal-range", "zoned.new", "zoned time is outside the supported range", nil))
	}
	return ZonedDateTime(v)
}

// ZonedToString is zoned.to-string.
func ZonedToString(z ZonedDateTime) string { return formatZoned(time.Time(z)) }

// ZonedInstant is zoned.instant.
func ZonedInstant(z ZonedDateTime) Instant { return Instant(time.Time(z).UTC()) }

// ZonedInZone is zoned.in-zone.
func ZonedInZone(pos Pos, z ZonedDateTime, zone TimeZone) ZonedDateTime {
	v := time.Time(z).In(zone.Location())
	if !validTemporal(v) {
		panic(temporalError(pos, "temporal-range", "zoned.in-zone", "zoned time is outside the supported range", nil))
	}
	return ZonedDateTime(v)
}

// ZonedAddDays is zoned.add-days. Adding zero days preserves the original
// instant, including the later occurrence of a repeated local time.
func ZonedAddDays(pos Pos, z ZonedDateTime, days Int) ZonedDateTime {
	if days.IsZero() {
		return z
	}
	if !componentFits(days) || days.AsInt64() < -3652059 || days.AsInt64() > 3652059 {
		panic(temporalError(pos, "temporal-range", "zoned.add-days", "zoned arithmetic is outside the supported range", nil))
	}
	old := time.Time(z)
	civil := time.Date(old.Year(), old.Month(), old.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(days.AsInt64()))
	v, err := resolveCivilTime(civil.Year(), civil.Month(), civil.Day(), old.Hour(), old.Minute(), old.Second(), old.Nanosecond(), old.Location())
	if err != nil || !validTemporal(v) {
		panic(temporalError(pos, "temporal-range", "zoned.add-days", "zoned arithmetic is outside the supported range", nil))
	}
	return ZonedDateTime(v)
}

// ZonedAddDuration is zoned.add-duration.
func ZonedAddDuration(pos Pos, z ZonedDateTime, d Duration) ZonedDateTime {
	v := time.Time(z).Add(time.Duration(d))
	if !validTemporal(v) {
		panic(temporalError(pos, "temporal-range", "zoned.add-duration", "zoned time is outside the supported range", nil))
	}
	return ZonedDateTime(v)
}

// componentFits reports whether an Int argument narrows to the int64
// component ranges the temporal constructors accept.
func componentFits(v Int) bool { return v.Fits64() }

// Both representations must remain in the supported Gregorian range.
func validTemporal(t time.Time) bool {
	return t.Year() >= 1 && t.Year() <= 9999 && t.UTC().Year() >= 1 && t.UTC().Year() <= 9999
}

// Historical zone offsets may contain seconds; preserve them instead of rounding.
func formatZoned(t time.Time) string {
	_, offset := t.Zone()
	if offset%60 == 0 {
		return t.Format(time.RFC3339Nano) + "[" + t.Location().String() + "]"
	}
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	return t.Format("2006-01-02T15:04:05.999999999") + fmt.Sprintf("%s%02d:%02d:%02d[%s]", sign, offset/3600, offset%3600/60, offset%60, t.Location())
}

// resolveCivilTime chooses the earlier occurrence of an overlap and advances
// a nonexistent local time by the transition's gap.
func resolveCivilTime(year int, month time.Month, day, hour, minute, second, nanosecond int, zone *time.Location) (time.Time, error) {
	if year < 1 || year > 9999 || month < 1 || month > 12 || day < 1 || hour < 0 || hour > 23 || minute < 0 || minute > 59 || second < 0 || second > 59 || nanosecond < 0 || nanosecond >= 1e9 || zone == nil {
		return time.Time{}, fmt.Errorf("invalid civil time")
	}
	wall := time.Date(year, month, day, hour, minute, second, nanosecond, time.UTC)
	if wall.Year() != year || wall.Month() != month || wall.Day() != day {
		return time.Time{}, fmt.Errorf("invalid civil date")
	}
	// Enumerating transitions, instead of sampling offsets, handles historical
	// transitions that are not whole hours as well as date-line changes.
	start, end := wall.Add(-72*time.Hour), wall.Add(72*time.Hour)
	offsets := map[int]bool{}
	for cursor := start; !cursor.After(end); {
		local := cursor.In(zone)
		_, offset := local.Zone()
		offsets[offset] = true
		_, next := local.ZoneBounds()
		if next.IsZero() || next.After(end) || !next.After(cursor) {
			break
		}
		cursor = next
	}
	var exact, shifted time.Time
	var shift time.Duration
	var hasExact, hasShifted bool
	for offset := range offsets {
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		local := candidate.In(zone)
		localWall := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
		difference := localWall.Sub(wall)
		if difference == 0 && (!hasExact || candidate.Before(exact)) {
			exact = candidate
			hasExact = true
		}
		if difference > 0 && (!hasShifted || difference < shift || (difference == shift && candidate.Before(shifted))) {
			shifted, shift = candidate, difference
			hasShifted = true
		}
	}
	if hasExact {
		return exact.In(zone), nil
	}
	if hasShifted {
		return shifted.In(zone), nil
	}
	return time.Time{}, fmt.Errorf("cannot resolve civil time in zone")
}
