---
title: Server-Sent Events
description: WHATWG Server-Sent Events in both directions — sse.next and sse.parse to read, sse.format, sse.start, sse.write, and sse.write-comment to serve — as the embedded std/sse module.
section: Standard library
order: 113
---

`std/sse` is an embedded pure-Zhex standard module (`use std/sse`, #344) for the [WHATWG Server-Sent Events](https://html.spec.whatwg.org/multipage/server-sent-events.html) `text/event-stream` framing, read and written, over [`std/http`](http.html) and [`Buffer`](buffers.html). It adds no host words and knows no vendor conventions: `data: [DONE]` is an ordinary event, and the caller decides what it means.

The interpreter and the native target carry the whole module. `sse.parse` and `sse.format` also compile to WebAssembly (there, build an `Event` with all three fields, since record field defaults are not compiled); `sse.next`, `sse.start`, `sse.write`, and `sse.write-comment` need the network and fence there. The browser engine runs the pure words.

## The event

```zhex
type Event = record
    event: String = "message"
    data: String = ""
    id: String = ""          # the id this event carried, or empty
```

The field order is `event`, `data`, `id`. Name the fields when you leave some out: `sse.Event(data: "hello")`.

## Read a stream

```zhex
use std/http
use std/sse

word main()
    let resp = http.fetch(http.Request("https://example.com/events")) try
    defer http.body-close(resp.body)
    while true
        match sse.next(resp.body) try
            case Option.Some(event)
                if event.data == "[DONE]"
                    break
                print(event.data)
            case Option.None
                break
```

`sse.next(body: http.Body, timeout-ms: Int = 300_000, max-line-bytes: Int = 1_048_576) -> Result<Option<Event>, Error>` returns the next event as soon as its blank line arrives. `Option.None` is the end of the stream and stays. It needs a `Stream` body; an in-memory body fails `http-body`.

`sse.parse(lines: List<String>) -> List<Event>` applies the same framing to lines already in hand: `sse.parse(text.split(raw, "\n"))`.

## Framing rules

- A line starting with `:` is a comment. Keep-alive blocks such as `: ping` produce nothing.
- A field splits at its first colon, and at most one leading space is removed from the value. A line with no colon is a field name with an empty value.
- Several `data` lines join with a newline. A blank line dispatches only if at least one `data` line arrived; an empty one counts.
- The last `event` wins; absent or empty means `message`.
- `id` is the value this event carried, or empty. An `id` containing NUL is ignored. Nothing carries over to the next event.
- Unknown fields and `retry` are ignored.
- A byte order mark opening the stream is ignored.

Reading differs from the WHATWG rules in two ways:

- An event still pending at end of file is delivered. The browser `EventSource` discards it.
- A lone `\r` does not end a line. Lines end at `\n` or `\r\n`, so a stream that uses bare `\r` line ends is not read correctly.

## Timeouts, errors, and size

`timeout-ms` is the idle limit of each line read, not a deadline for the whole event. A server that keeps sending heartbeats keeps `sse.next` waiting.

Host errors pass through unchanged: `net-read` (`timeout`, `too-large`, `used`, `closed`) and `cancelled`. What a retry sees depends on where the error landed:

- **Between events** the body is left open (after a timeout or a cancellation), so calling `sse.next` again loses nothing.
- **Inside an event**, after a `data`, `event`, or `id` line was read, those lines cannot be kept. `sse.next` closes the body and returns the error, so a retry fails `net-read` `reason=closed` instead of returning a truncated event.
- **With only part of the first line received**, a retry no longer knows that line is the first one, so a byte order mark on it is not removed and the line's field is lost: a stream holding one event of one `data` line then yields nothing.

`max-line-bytes` limits each line, not the event. The data of one event is limited to 64 MiB: past that `sse.next` fails with the application code `sse-too-large` and closes the body.

`sse.write` and `sse.write-comment` fail with `sse-too-large`, writing nothing, for a frame over 64 MiB. Each `data` line of a frame adds seven bytes, so an event `sse.next` accepted can be too large to send.

## Serve a stream

```zhex
use std/http
use std/sse

word main()
    let l = http.listen("127.0.0.1", 8080) try
    defer http.close(l)
    match http.accept(l) try
        case Option.Some(exchange)
            let writer = sse.start(exchange) try
            defer http.finish-response(writer) catch problem
                console.err(error.message(problem))
            sse.write(writer, sse.Event(data: "one")) try
            sse.write-comment(writer, "ping") try
            sse.write(writer, sse.Event("add", "two\nlines", "2")) try
        case Option.None
            console.fail("no exchange")
```

- `sse.start(exchange: http.ServerExchange, headers: http.Headers = http.headers-new()) -> Result<NetResponseWriter, Error>` opens a 200 streamed response with `Content-Type: text/event-stream` and `Cache-Control: no-cache`. It sets those two over any you pass, keeps your other headers, and does not change your `Headers` value.
- `sse.write(writer: NetResponseWriter, event: Event) -> Result<Unit, Error>` sends one event, flushed at once.
- `sse.write-comment(writer: NetResponseWriter, text: String) -> Result<Unit, Error>` sends a heartbeat. Every line of the text gets the `: ` prefix, so it cannot add a field.
- Close the stream with `http.finish-response`. Write errors (disconnect, finished writer, cancellation) pass through unchanged.

## The wire frame

`sse.format(event: Event) -> String` returns the frame `sse.write` sends:

```text
event: add
id: 7
data: first line
data: second line

```

The `event` line is left out for an empty name or `message`, and the `id` line for an empty id. `sse.format` returns a plain `String`, so it repairs what cannot be framed: `\r\n` and a lone `\r` in data become `\n`, line breaks are removed from the name and id, and an id containing NUL is left out. `sse.write` is strict about the name and id instead: it fails with the application code `sse-event` and writes nothing.

For an event with a non-empty name, no `\r` in its data, no line break in its name or id, and no NUL in its id, parsing the frame returns that event:

```zhex
sse.parse(text.split(sse.format(event), "\n"))    # [event]
```

## Examples

The [event-stream example](../examples/event-stream.html) formats and parses frames with no network, and the [mini-agent example](../examples/mini-agent.html) reads a scripted model reply as events. To stream over HTTP, run [`server.zhex`](https://github.com/desireco/zhex/blob/main/examples/sse/server.zhex) and [`client.zhex`](https://github.com/desireco/zhex/blob/main/examples/sse/client.zhex) from `examples/sse/`.

## Related

- [HTTP](http.html) — `std/http`, the client and server this module runs over.
- [Network](net.html) — the `net.*` host seams and their line and streaming laws.
