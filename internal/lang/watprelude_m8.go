package lang

import (
	"sort"
	"strings"
	"sync"
)

// watPreludeM8: the user-facing byte-backed Buffer (#342) — a packed i8
// backing array ($zhex_bytes, M7) with capacity slack and a logical
// length, amortized doubling growth under the 64 MiB cap, strict and lossy
// UTF-8 extraction through M7's range-bounded decoders, and the
// \n-delimited line views. Pure runtime: no imports. Appended after M7 in
// wat.go emit().
var (
	watPreludeM8Once sync.Once
	watPreludeM8Val  string
)

func watPreludeM8() string {
	watPreludeM8Once.Do(func() {
		watPreludeM8Val = strings.Join([]string{
			watM8Types,
			watM8Literals(),
			watM8Growth,
			watM8Words,
			watM8LineViews,
		}, "")
	})
	return watPreludeM8Val
}

const watM8Types = `
;; zhex wasm runtime prelude, milestone 8: the byte-backed Buffer (#342)
(type $zhex_buffer (struct (field $data (mut (ref $zhex_bytes))) (field $len (mut i32)) (field $empty-line (mut i32))))
`

// watM8Literals renders the message fragments as tiny zero-arg string
// funcs, so WAT text never hand-counts code points (the M7 shape).
func watM8Literals() string {
	literals := map[string]string{
		"$m8_buffer_limit": "buffer exceeds 64 MiB limit",
		"$m8_utf8_invalid": "buffer content is not valid UTF-8",
		"$m8_outside":      " is outside 0..",
		"$m8_d_index":      "index",
		"$m8_d_line_count": "line-count",
	}
	keys := make([]string, 0, len(literals))
	for k := range literals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("\n;; M8 message fragments\n")
	for _, k := range keys {
		b.WriteString(watStrFn(k, literals[k]))
	}
	return b.String()
}

// watM8Growth: new, the content test, amortized growth, and the UTF-8
// validation over the logical bytes. $data holds capacity slack; $len is
// the byte count. reserve doubles the backing array (floor 16, never past
// the cap) and copies once per growth, so appending n bytes in any
// chunking copies O(n) in total; past the 64 MiB cap it returns 0 before
// allocating anything.
const watM8Growth = `
(func $zhex_buffer_new (result (ref $zhex_buffer))
  (struct.new $zhex_buffer (array.new_default $zhex_bytes (i32.const 0)) (i32.const 0) (i32.const 0)))

;; has_content is the add-line separator test: bytes, or the empty-line marker
(func $zhex_buffer_has_content (param $b (ref $zhex_buffer)) (result i32)
  (i32.or (struct.get $zhex_buffer $len (local.get $b))
          (struct.get $zhex_buffer $empty-line (local.get $b))))

;; settle keeps the marker canonical: empty-line is set only while the
;; buffer holds no bytes
(func $zhex_buffer_settle (param $b (ref $zhex_buffer))
  (if (struct.get $zhex_buffer $len (local.get $b))
    (then (struct.set $zhex_buffer $empty-line (local.get $b) (i32.const 0)))))

(func $zhex_buffer_reserve (param $b (ref $zhex_buffer)) (param $need i32) (result i32)
  (local $len i32) (local $cap i32) (local $want i32)
  (local $old (ref null $zhex_bytes)) (local $fresh (ref null $zhex_bytes))
  (local.set $len (struct.get $zhex_buffer $len (local.get $b)))
  ;; overflow-safe cap check: len + need against 64 MiB, before allocating
  (if (i64.gt_u (i64.add (i64.extend_i32_u (local.get $len)) (i64.extend_i32_u (local.get $need)))
                (i64.const 67108864))
    (then (return (i32.const 0))))
  (local.set $old (struct.get $zhex_buffer $data (local.get $b)))
  (local.set $cap (array.len (ref.as_non_null (local.get $old))))
  (if (i32.le_u (local.get $need) (i32.sub (local.get $cap) (local.get $len)))
    (then (return (i32.const 1))))
  ;; double until it fits (sixteen at first); the backing array never
  ;; exceeds the cap itself, which always fits once the check above passed
  (local.set $want (i32.add (local.get $cap) (local.get $cap)))
  (if (i32.lt_u (local.get $want) (i32.const 16))
    (then (local.set $want (i32.const 16))))
  (if (i32.gt_u (local.get $want) (i32.const 67108864))
    (then (local.set $want (i32.const 67108864))))
  (block $fits
    (loop $grow
      (br_if $fits (i32.ge_u (local.get $want) (i32.add (local.get $len) (local.get $need))))
      (local.set $want (i32.add (local.get $want) (local.get $want)))
      (br $grow)))
  (local.set $fresh (array.new_default $zhex_bytes (local.get $want)))
  (array.copy $zhex_bytes $zhex_bytes (ref.as_non_null (local.get $fresh)) (i32.const 0)
    (ref.as_non_null (local.get $old)) (i32.const 0) (local.get $len))
  (struct.set $zhex_buffer $data (local.get $b) (ref.as_non_null (local.get $fresh)))
  (i32.const 1))

(func $zhex_buffer_utf8_valid (param $b (ref $zhex_buffer)) (result i32)
  (call $zhex_utf8_valid (struct.get $zhex_buffer $data (local.get $b)) (i32.const 0)
    (struct.get $zhex_buffer $len (local.get $b))))
`

// watM8Words: the accumulator words. The growing words (append,
// append-bytes, add-line) trap with the staged cap code 27 and leave the
// buffer untouched; to-bytes is a fresh exact-length copy; to-text is the
// strict Result (buffer-utf8), to-text-lossy the total decode.
const watM8Words = `
(func $zhex_buffer_append (param $b (ref $zhex_buffer)) (param $s (ref $zhex_string)) (result (ref $zhex_buffer))
  (local $need i32)
  (local.set $need (call $zhex_utf8_measure (local.get $s)))
  (if (i32.eqz (call $zhex_buffer_reserve (local.get $b) (local.get $need)))
    (then (call $zhex_fail_msg (i32.const 27) (call $m8_buffer_limit))))
  (local.set $need (call $zhex_utf8_store (local.get $s) (struct.get $zhex_buffer $data (local.get $b))
    (struct.get $zhex_buffer $len (local.get $b))))
  (struct.set $zhex_buffer $len (local.get $b)
    (i32.add (struct.get $zhex_buffer $len (local.get $b)) (local.get $need)))
  (call $zhex_buffer_settle (local.get $b))
  (local.get $b))

(func $zhex_buffer_append_bytes (param $b (ref $zhex_buffer)) (param $d (ref $zhex_bytes)) (result (ref $zhex_buffer))
  (local $need i32)
  (local.set $need (array.len (local.get $d)))
  (if (i32.eqz (call $zhex_buffer_reserve (local.get $b) (local.get $need)))
    (then (call $zhex_fail_msg (i32.const 27) (call $m8_buffer_limit))))
  (array.copy $zhex_bytes $zhex_bytes (struct.get $zhex_buffer $data (local.get $b))
    (struct.get $zhex_buffer $len (local.get $b)) (local.get $d) (i32.const 0) (local.get $need))
  (struct.set $zhex_buffer $len (local.get $b)
    (i32.add (struct.get $zhex_buffer $len (local.get $b)) (local.get $need)))
  (call $zhex_buffer_settle (local.get $b))
  (local.get $b))

;; add-line keeps the \n-join contract: a buffer with content gets "\n"
;; first; add-line("") on an empty buffer sets the marker instead.
(func $zhex_buffer_add_line (param $b (ref $zhex_buffer)) (param $s (ref $zhex_string)) (result (ref $zhex_buffer))
  (local $need i32) (local $has i32)
  (local.set $has (call $zhex_buffer_has_content (local.get $b)))
  (local.set $need (call $zhex_utf8_measure (local.get $s)))
  (if (i32.and (i32.eqz (local.get $has)) (i32.eqz (local.get $need)))
    (then
      (struct.set $zhex_buffer $empty-line (local.get $b) (i32.const 1))
      (return (local.get $b))))
  (if (local.get $has)
    (then (local.set $need (i32.add (local.get $need) (i32.const 1)))))
  (if (i32.eqz (call $zhex_buffer_reserve (local.get $b) (local.get $need)))
    (then (call $zhex_fail_msg (i32.const 27) (call $m8_buffer_limit))))
  (if (local.get $has)
    (then
      (array.set $zhex_bytes (struct.get $zhex_buffer $data (local.get $b))
        (struct.get $zhex_buffer $len (local.get $b)) (i32.const 10))
      (struct.set $zhex_buffer $len (local.get $b)
        (i32.add (struct.get $zhex_buffer $len (local.get $b)) (i32.const 1)))))
  (local.set $need (call $zhex_utf8_store (local.get $s) (struct.get $zhex_buffer $data (local.get $b))
    (struct.get $zhex_buffer $len (local.get $b))))
  (struct.set $zhex_buffer $len (local.get $b)
    (i32.add (struct.get $zhex_buffer $len (local.get $b)) (local.get $need)))
  (call $zhex_buffer_settle (local.get $b))
  (local.get $b))

(func $zhex_buffer_clear (param $b (ref $zhex_buffer)) (result (ref $zhex_buffer))
  (struct.set $zhex_buffer $len (local.get $b) (i32.const 0))
  (struct.set $zhex_buffer $empty-line (local.get $b) (i32.const 0))
  (local.get $b))

(func $zhex_buffer_byte_length (param $b (ref $zhex_buffer)) (result i64)
  (i64.extend_i32_u (struct.get $zhex_buffer $len (local.get $b))))

;; to-bytes is a fresh exact-length snapshot: later growth never aliases it
(func $zhex_buffer_to_bytes (param $b (ref $zhex_buffer)) (result (ref $zhex_bytes))
  (local $n i32) (local $out (ref null $zhex_bytes))
  (local.set $n (struct.get $zhex_buffer $len (local.get $b)))
  (local.set $out (array.new_default $zhex_bytes (local.get $n)))
  (array.copy $zhex_bytes $zhex_bytes (ref.as_non_null (local.get $out)) (i32.const 0)
    (struct.get $zhex_buffer $data (local.get $b)) (i32.const 0) (local.get $n))
  (ref.as_non_null (local.get $out)))

(func $zhex_buffer_utf8_error (result (ref null eq))
  (call $zhex_errv (call $ec_buffer_utf8) (call $m8_utf8_invalid)))

(func $zhex_buffer_to_text (param $b (ref $zhex_buffer)) (result (ref $zhex_result))
  (if (i32.eqz (call $zhex_buffer_utf8_valid (local.get $b)))
    (then (return (struct.new $zhex_result (i32.const 1) (call $zhex_buffer_utf8_error)))))
  (struct.new $zhex_result (i32.const 0)
    (call $zhex_utf8_lossy (struct.get $zhex_buffer $data (local.get $b)) (i32.const 0)
      (struct.get $zhex_buffer $len (local.get $b)))))

(func $zhex_buffer_to_text_lossy (param $b (ref $zhex_buffer)) (result (ref $zhex_string))
  (call $zhex_utf8_lossy (struct.get $zhex_buffer $data (local.get $b)) (i32.const 0)
    (struct.get $zhex_buffer $len (local.get $b))))
`

// watM8LineViews: the \n-delimited line views over the logical bytes.
// Every view validates UTF-8 first (buffer-utf8: a runtime trap 26 for the
// plain line-count, a Result failure for line/set-line/to-text) and then
// bounds-checks (buffer-range with the index and line-count details). The
// count keeps a trailing empty line; line_span returns start | end << 32
// of the index-th segment; set-line splices one segment in place.
const watM8LineViews = `
(func $zhex_buffer_line_count_raw (param $b (ref $zhex_buffer)) (result i32)
  (local $n i32) (local $i i32) (local $count i32) (local $data (ref $zhex_bytes))
  (local.set $n (struct.get $zhex_buffer $len (local.get $b)))
  (if (i32.eqz (local.get $n))
    (then (return (struct.get $zhex_buffer $empty-line (local.get $b)))))
  (local.set $data (struct.get $zhex_buffer $data (local.get $b)))
  (local.set $count (i32.const 1))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (if (i32.eq (array.get_u $zhex_bytes (local.get $data) (local.get $i)) (i32.const 10))
        (then (local.set $count (i32.add (local.get $count) (i32.const 1)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $scan)))
  (local.get $count))

(func $zhex_buffer_line_count (param $b (ref $zhex_buffer)) (result i64)
  (if (i32.eqz (call $zhex_buffer_utf8_valid (local.get $b)))
    (then (call $zhex_fail (i32.const 26))))
  (i64.extend_i32_u (call $zhex_buffer_line_count_raw (local.get $b))))

;; range_error builds the buffer-range Error: the fixed message plus the
;; index and line-count detail pairs
(func $zhex_buffer_range_error (param $index i64) (param $count i32) (result (ref null eq))
  (call $zhex_errv_pairs (call $ec_buffer_range)
    (call $zhex_cat3 (call $m3_buffer_index)
      (call $zhex_str_concat (call $zhex_int_to_string (local.get $index)) (call $m8_outside))
      (call $zhex_int_to_string (i64.sub (i64.extend_i32_u (local.get $count)) (i64.const 1))))
    (call $m8_d_index) (call $zhex_int_to_string (local.get $index))
    (call $m8_d_line_count) (call $zhex_int_to_string (i64.extend_i32_u (local.get $count)))))

;; line_span returns the byte offsets of the index-th \n-delimited segment
;; as start | end << 32 (the trailing empty segment included)
(func $zhex_buffer_line_span (param $b (ref $zhex_buffer)) (param $index i64) (result i64)
  (local $n i32) (local $i i32) (local $start i32) (local $data (ref $zhex_bytes))
  (local.set $n (struct.get $zhex_buffer $len (local.get $b)))
  (local.set $data (struct.get $zhex_buffer $data (local.get $b)))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (if (i32.eq (array.get_u $zhex_bytes (local.get $data) (local.get $i)) (i32.const 10))
        (then
          (if (i64.eqz (local.get $index))
            (then (br $done)))
          (local.set $index (i64.sub (local.get $index) (i64.const 1)))
          (local.set $start (i32.add (local.get $i) (i32.const 1)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $scan)))
  (i64.or (i64.extend_i32_u (local.get $start))
          (i64.shl (i64.extend_i32_u (local.get $i)) (i64.const 32))))

(func $zhex_buffer_line (param $b (ref $zhex_buffer)) (param $index i64) (result (ref $zhex_result))
  (local $count i32) (local $span i64)
  (if (i32.eqz (call $zhex_buffer_utf8_valid (local.get $b)))
    (then (return (struct.new $zhex_result (i32.const 1) (call $zhex_buffer_utf8_error)))))
  (local.set $count (call $zhex_buffer_line_count_raw (local.get $b)))
  (if (i64.ge_u (local.get $index) (i64.extend_i32_u (local.get $count)))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_buffer_range_error (local.get $index) (local.get $count))))))
  (local.set $span (call $zhex_buffer_line_span (local.get $b) (local.get $index)))
  (struct.new $zhex_result (i32.const 0)
    (call $zhex_utf8_lossy (struct.get $zhex_buffer $data (local.get $b))
      (i32.wrap_i64 (local.get $span))
      (i32.wrap_i64 (i64.shr_u (local.get $span) (i64.const 32))))))

;; set-line replaces the index-th segment's bytes, preserving the "\n"
;; delimiters; the tail moves in place (array.copy is overlap-safe). The
;; cap on the resulting byte length fails inside the Result and leaves the
;; buffer unchanged; an emptied buffer keeps one empty line.
(func $zhex_buffer_set_line (param $b (ref $zhex_buffer)) (param $index i64) (param $s (ref $zhex_string)) (result (ref $zhex_result))
  (local $n i32) (local $count i32) (local $span i64) (local $start i32) (local $end i32) (local $seg i32)
  (local $need i32) (local $delta i32) (local $newlen i32) (local $data (ref $zhex_bytes))
  (if (i32.eqz (call $zhex_buffer_utf8_valid (local.get $b)))
    (then (return (struct.new $zhex_result (i32.const 1) (call $zhex_buffer_utf8_error)))))
  (local.set $count (call $zhex_buffer_line_count_raw (local.get $b)))
  (if (i64.ge_u (local.get $index) (i64.extend_i32_u (local.get $count)))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_buffer_range_error (local.get $index) (local.get $count))))))
  (local.set $span (call $zhex_buffer_line_span (local.get $b) (local.get $index)))
  (local.set $start (i32.wrap_i64 (local.get $span)))
  (local.set $end (i32.wrap_i64 (i64.shr_u (local.get $span) (i64.const 32))))
  (local.set $n (struct.get $zhex_buffer $len (local.get $b)))
  (local.set $seg (i32.sub (local.get $end) (local.get $start)))
  (local.set $need (call $zhex_utf8_measure (local.get $s)))
  ;; the cap on n - seg + need, checked before any growth
  (if (i64.gt_s (i64.add (i64.extend_i32_u (i32.sub (local.get $n) (local.get $seg)))
                         (i64.extend_i32_u (local.get $need)))
                (i64.const 67108864))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_errv (call $ec_bytes_limit) (call $m8_buffer_limit))))))
  (local.set $delta (i32.sub (local.get $need) (local.get $seg)))
  (local.set $newlen (i32.add (local.get $n) (local.get $delta)))
  (if (i32.gt_s (local.get $delta) (i32.const 0))
    (then
      ;; room for the growth: cannot fail once the cap check passed
      (drop (call $zhex_buffer_reserve (local.get $b) (local.get $delta)))
      (local.set $data (struct.get $zhex_buffer $data (local.get $b)))
      (array.copy $zhex_bytes $zhex_bytes (local.get $data)
        (i32.add (local.get $end) (local.get $delta)) (local.get $data) (local.get $end)
        (i32.sub (local.get $n) (local.get $end))))
    (else (if (i32.lt_s (local.get $delta) (i32.const 0))
      (then
        (local.set $data (struct.get $zhex_buffer $data (local.get $b)))
        (array.copy $zhex_bytes $zhex_bytes (local.get $data)
          (i32.add (local.get $end) (local.get $delta)) (local.get $data) (local.get $end)
          (i32.sub (local.get $n) (local.get $end)))))))
  (struct.set $zhex_buffer $len (local.get $b) (local.get $newlen))
  (drop (call $zhex_utf8_store (local.get $s) (struct.get $zhex_buffer $data (local.get $b))
    (local.get $start)))
  (if (i32.eqz (local.get $newlen))
    (then (struct.set $zhex_buffer $empty-line (local.get $b) (i32.const 1)))
    (else (call $zhex_buffer_settle (local.get $b))))
  (struct.new $zhex_result (i32.const 0) (local.get $b)))

;; the plain forms take the checked result apart: a failure traps with 28
;; and the Error's own message staged
(func $zhex_buffer_line_plain (param $b (ref $zhex_buffer)) (param $index i64) (result (ref $zhex_string))
  (local $r (ref $zhex_result))
  (local.set $r (call $zhex_buffer_line (local.get $b) (local.get $index)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then (call $zhex_buffer_fail (local.get $r))))
  (ref.cast (ref $zhex_string) (struct.get $zhex_result $payload (local.get $r))))

(func $zhex_buffer_set_line_plain (param $b (ref $zhex_buffer)) (param $index i64) (param $s (ref $zhex_string)) (result (ref $zhex_buffer))
  (local $r (ref $zhex_result))
  (local.set $r (call $zhex_buffer_set_line (local.get $b) (local.get $index) (local.get $s)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then (call $zhex_buffer_fail (local.get $r))))
  (local.get $b))

(func $zhex_buffer_fail (param $r (ref $zhex_result))
  (call $zhex_fail_msg (i32.const 28)
    (ref.as_non_null (struct.get $zhex_err $message
      (ref.cast (ref $zhex_err) (struct.get $zhex_result $payload (local.get $r)))))))
`
