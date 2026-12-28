---
title: Dates, times, and time zones
description: Work with calendar dates, elapsed durations, instants, and named time zones.
section: Standard library
order: 115
---

Zhex separates calendar dates and local times from instants. A `Duration` measures elapsed nanoseconds; a `TimeZone` names a zone, and a `ZonedDateTime` combines a zone with an instant. Format these values explicitly with `to-string`.

```zhex
let zone = timezone.load("America/New_York") try
let start = zoned.new(date.new(2024, 3, 9), time.new(12, 0, 0), zone)
let elapsed = duration.parse("24h") try
print(zoned.to-string(zoned.add-days(start, 1)))
print(zoned.to-string(zoned.add-duration(start, elapsed)))
```

The first result is noon the next day; the second is 1 p.m. because the daylight-saving change skips an hour. See the complete [temporal example](../examples/temporal.html).

| Operation | Result | Use |
| --- | --- | --- |
| `date.new(year, month, day)` | `Date` | Construct a Gregorian date in years 1–9999. |
| `date.parse(text)` | `Result<Date, Error>` | Parse `YYYY-MM-DD`. |
| `date.to-string(date)` | `String` | Format a date. |
| `date.add-days(date, days)` | `Date` | Move by calendar days. |
| `date.today(zone)` | `Date` | The calendar day now in `zone`. |
| `time.new(hour, minute, second)` | `Time` | Construct a local time; leap seconds are not supported. |
| `time.parse(text)` | `Result<Time, Error>` | Parse `HH:MM:SS` with optional fractional seconds up to nine digits. |
| `time.to-string(time)` | `String` | Format local time. |
| `duration.new(nanoseconds)` | `Duration` | Construct from nanoseconds; the Duration range is the signed 64-bit nanosecond span, and wider Ints fail `temporal-range`. |
| `duration.from-milliseconds(milliseconds)` | `Duration` | Construct from whole milliseconds: `milliseconds * 1_000_000` nanoseconds, `duration.to-milliseconds`'s inverse. Accepts `-9223372036854` through `9223372036854`; outside that a hard `temporal-range` diagnostic. |
| `duration.parse(text)` | `Result<Duration, Error>` | Parse elapsed units such as `ns`, `us`, `µs`, `ms`, `s`, `m`, and `h`. |
| `duration.to-string(duration)` | `String` | Format elapsed duration. |
| `duration.between(start, end)` | `Duration` | Span from `start` to `end` as `Instant` values; reversing the arguments negates it. |
| `duration.to-milliseconds(duration)` | `Int` | Whole milliseconds, truncated toward zero; a negative duration stays negative. |
| `duration.sleep(duration)` | `Result<Unit, Error>` | Block the calling thread for a positive duration; zero or negative returns at once. Fails with `cancelled` when SIGINT or SIGTERM interrupts it. Interpreter and native only. |
| `instant.now()` | `Instant` | Read the current instant. |
| `instant.parse(text)` | `Result<Instant, Error>` | Parse RFC 3339 with an explicit offset. |
| `instant.to-string(instant)` | `String` | Format in UTC with nanosecond precision as needed. |
| `instant.add-duration(instant, duration)` | `Instant` | Move by elapsed time. |
| `timezone.load(name)` | `Result<TimeZone, Error>` | Load `UTC` or a named IANA zone. Empty and `Local` are rejected. |
| `timezone.system()` | `Result<TimeZone, Error>` | The computer's own IANA zone: `TZ` when non-empty, the `/etc/localtime` link, then `/etc/timezone`. Windows reads `TZ` only. |
| `timezone.name(zone)` | `String` | Return the zone name. |
| `zoned.new(date, time, zone)` | `ZonedDateTime` | Resolve a local date and time in a zone. |
| `zoned.to-string(value)` | `String` | Format local date, time, offset, and zone name. |
| `zoned.instant(value)` | `Instant` | Extract the instant. |
| `zoned.in-zone(value, zone)` | `ZonedDateTime` | Preserve the instant in another zone. |
| `zoned.add-days(value, days)` | `ZonedDateTime` | Move by local calendar days. |
| `zoned.add-duration(value, duration)` | `ZonedDateTime` | Move by elapsed time. |

When clocks repeat a local time, construction selects the earlier instant. When a local time falls in a gap, it shifts forward by the actual gap, including non-hour transitions. Adding zero calendar days preserves the original instant, including the later occurrence of a repeated time. Named-zone data is bundled as a fallback when system zone data is unavailable; native programs link that fallback only when they call `timezone.load` or `timezone.system`.

`timezone.system()` looks for the computer's zone in order: a non-empty `TZ` (a name, an optional leading `:`, or a path into a `zoneinfo` folder), the `/etc/localtime` link by what comes after `zoneinfo/`, then the first line of `/etc/timezone`. The name must be one `timezone.load` takes. A `TZ` value it rejects, such as `EST5EDT,M3.2.0`, fails instead of falling through. When nothing is found it fails with code `timezone-load`, and the message names where it looked and says to name one with `timezone.load`. Windows reads `TZ` only. `date.today(zone)` returns the calendar day at the current instant in that zone.

**Targets.** The interpreter and native target carry every temporal word. The browser engine carries every temporal word except `duration.sleep`. WebAssembly carries `duration.new`, `duration.from-milliseconds`, `duration.to-milliseconds`, `duration.parse`, and `duration.to-string` and fences `duration.sleep`, `date.*`, `time.*`, `instant.*`, `timezone.*`, and `zoned.*` with `not-available-in-build`. `instant.now` reads the real clock; a test can stop it at a chosen time with [`check.clock`](check.html#a-clock-for-a-test).

Ordinary numeric construction and arithmetic validate their inputs and raise source-located runtime diagnostics for invalid components or out-of-range results. `duration.from-milliseconds` and `duration.to-milliseconds` round-trip every whole millisecond in range — `duration.to-milliseconds(duration.from-milliseconds(milliseconds))` is `milliseconds`, and `duration.from-milliseconds(duration.to-milliseconds(duration))` is `duration` whenever `d` holds whole milliseconds (a sub-millisecond remainder is truncated toward zero first); the failure is the `duration.new` one, `duration is outside the supported range`, with operation `duration.from-milliseconds`. Parsing and zone lookup are recoverable Results: use `try` or `catch`. Time and instant parsing reject leap seconds and excess fractional precision. Instant inputs need an explicit offset; output uses UTC. The supported range is years 1 through 9999 for both local and UTC representations. `duration.between` and `duration.to-milliseconds` also measure elapsed time inside a program beside `instant.now()`; see the [performance guide](performance.html).

## Sleeping and cancellation

`duration.sleep` paces retries, polls, and animation without busy-waiting. It always returns a `Result`, so handle it with `try` or `catch`:

```zhex
var attempt = 0
while attempt < 3
    duration.sleep(duration.from-milliseconds(250)) try
    attempt += 1
print("done")
```

- A positive duration blocks the calling thread until a monotonic timer fires and returns `Ok(Unit)`; sub-millisecond precision is best-effort, so tests assert a lower bound on elapsed time and a generous upper bound, never exact timing. A zero or negative duration returns `Ok(Unit)` at once, without a timer.
- Under `zhex run` and the REPL, SIGINT or SIGTERM interrupts the wait: the call fails with code `cancelled`, operation `duration.sleep`, and message `duration.sleep was cancelled`, and the timer is stopped on the way out. `catch` handles it, clean up and continue; consuming the error resets the pending flag, so a later `duration.sleep` or `read-line` can be cancelled again.
- A cancellation already pending when the call begins — a signal that arrived while the program was in a pure-Zhex loop — is consumed first and fails the call, even for a zero or negative duration. A signal that arrives after the timer fired stays pending for the next interruptible call. A second signal while a cancellation is still pending force-exits with default signal behavior and runs no defers.
- An unhandled cancellation prints the diagnostic and exits 1; `console.exit` from a `catch` handler keeps its status, with active defers run first. `zhex test`, doctests, `zhex bench`, and `zhex lsp` install no signal handling, so the sleep simply blocks there. In a test that called [`check.clock`](check.html#a-clock-for-a-test) it does not wait: it moves the test's clock on.
- Compiled WebAssembly (browser and WASI) and the browser engine fence `duration.sleep` with `not-available-in-build`: there is no timer or cancellation in the first and a blocking timer would stall the synchronous worker of the second. The native target carries it with the same cancellation runtime as `zhex run`. Keep retry loops that must compile to WebAssembly free of `duration.sleep`, or run them with `zhex run` or `zhex compile --target=native`.

Zoned display uses an RFC 3339-style local timestamp followed by `[zone name]`. Some historical zones used offsets containing seconds; their display includes `±HH:MM:SS` to preserve the actual offset. This extended zoned display is not an `instant.parse` input. Temporal values have no implicit conversion, direct print or equality, or JSON encoding; use explicit formatting.
