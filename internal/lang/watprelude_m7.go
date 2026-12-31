package lang

import (
	"sort"
	"strings"
	"sync"
)

// watPreludeM7: the Bytes value type and bytes.* runtime (packed i8 array,
// UTF-8 strict validation + pinned maximal-subpart lossy decoding over a
// byte range, the UTF-8 measure/store pair, and the file.write-bytes
// staging helper). Appended after the defer prelude in wat.go emit(). The
// range-bounded UTF-8 helpers serve M8's byte-backed Buffer, whose backing
// array carries capacity slack (#342).
var (
	watPreludeM7Once sync.Once
	watPreludeM7Val  string
)

func watPreludeM7() string {
	watPreludeM7Once.Do(func() {
		watPreludeM7Val = strings.Join([]string{
			watM7Types,
			watM7Literals(),
			watM7Core,
			watM7CoreOps,
			watM7List,
			watM7Concat,
			watM7FromUTF8,
			watM7UTF8Lead,
			watM7UTF8Lossy,
			watM7File,
		}, "")
	})
	return watPreludeM7Val
}

const watM7Types = `
;; zhex wasm runtime prelude, milestone 7: Bytes (packed i8 array)
(type $zhex_bytes (array (mut i8)))
`

func watM7Literals() string {
	literals := map[string]string{
		"$m7_bytes_open":    "bytes(",
		"$m7_close":         ")",
		"$m7_byte_oob":      "byte index is out of range",
		"$m7_to_list_limit": "bytes.to-list exceeds element limit",
		"$m7_bytes_limit":   "bytes exceeds 64 MiB limit",
		"$m7_utf8_invalid":  "bytes.to-utf8 input is not valid UTF-8",
		"$m7_from_list_pre": "bytes.from-list byte ",
		"$m7_from_list_suf": " is outside 0..255",
	}
	keys := make([]string, 0, len(literals))
	for k := range literals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("\n;; M7 message fragments\n")
	for _, k := range keys {
		b.WriteString(watStrFn(k, literals[k]))
	}
	return b.String()
}

const watM7Core = `
(func $zhex_bytes_empty (result (ref $zhex_bytes))
  (i32.const 0)
  (array.new_default $zhex_bytes))

(func $zhex_bytes_length (param $b (ref $zhex_bytes)) (result i64)
  (i64.extend_i32_u (array.len (local.get $b))))

(func $zhex_bytes_eq (param $a (ref $zhex_bytes)) (param $b (ref $zhex_bytes)) (result i32)
  (local $n i32) (local $i i32)
  (local.set $n (array.len (local.get $a)))
  (if (i32.ne (local.get $n) (array.len (local.get $b)))
    (then (return (i32.const 0))))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (if (i32.ne (array.get_u $zhex_bytes (local.get $a) (local.get $i))
                  (array.get_u $zhex_bytes (local.get $b) (local.get $i)))
        (then (return (i32.const 0))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $scan)))
  (i32.const 1))

(func $zhex_bytes_summary (param $b (ref $zhex_bytes)) (result (ref $zhex_string))
  (call $zhex_cat3 (call $m7_bytes_open)
    (call $zhex_int_to_string (i64.extend_i32_u (array.len (local.get $b))))
    (call $m7_close)))
`

const watM7CoreOps = `
(func $zhex_bytes_at_plain (param $b (ref $zhex_bytes)) (param $index i64) (result i64)
  (local $n i64)
  (local.set $n (i64.extend_i32_u (array.len (local.get $b))))
  (if (i64.lt_s (local.get $index) (i64.const 0))
    (then (local.set $index (i64.add (local.get $index) (local.get $n)))))
  (if (i64.ge_u (local.get $index) (local.get $n))
    (then (call $zhex_fail (i32.const 22))))
  (i64.extend_i32_u
    (array.get_u $zhex_bytes (local.get $b) (i32.wrap_i64 (local.get $index)))))

(func $zhex_bytes_at_checked (param $b (ref $zhex_bytes)) (param $index i64) (result (ref $zhex_result))
  (local $n i64) (local $given i64)
  (local.set $given (local.get $index))
  (local.set $n (i64.extend_i32_u (array.len (local.get $b))))
  (if (i64.lt_s (local.get $index) (i64.const 0))
    (then (local.set $index (i64.add (local.get $index) (local.get $n)))))
  (if (i64.ge_u (local.get $index) (local.get $n))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_errv_pairs (call $ec_bytes_range) (call $m7_byte_oob) (call $ek_index) (call $zhex_int_to_string (local.get $given)) (call $ek_length) (call $zhex_int_to_string (local.get $n)))))))
  (struct.new $zhex_result (i32.const 0)
    (struct.new $zhex_some_i64
      (i64.extend_i32_u
        (array.get_u $zhex_bytes (local.get $b) (i32.wrap_i64 (local.get $index)))))))

(func $zhex_bytes_slice (param $b (ref $zhex_bytes)) (param $start i64) (param $end i64) (result (ref $zhex_bytes))
  (local $n i64) (local $s i32) (local $count i32) (local $i i32)
  (local $out (ref null $zhex_bytes))
  (local.set $n (i64.extend_i32_u (array.len (local.get $b))))
  (if (i64.lt_s (local.get $start) (i64.const 0))
    (then
      (local.set $start (i64.add (local.get $start) (local.get $n)))
      (if (i64.lt_s (local.get $start) (i64.const 0))
        (then (local.set $start (i64.const 0)))))
    (else
      (if (i64.gt_s (local.get $start) (local.get $n))
        (then (local.set $start (local.get $n))))))
  (if (i64.lt_s (local.get $end) (i64.const 0))
    (then
      (local.set $end (i64.add (local.get $end) (local.get $n)))
      (if (i64.lt_s (local.get $end) (i64.const 0))
        (then (local.set $end (i64.const 0)))))
    (else
      (if (i64.gt_s (local.get $end) (local.get $n))
        (then (local.set $end (local.get $n))))))
  (if (i64.ge_s (local.get $start) (local.get $end))
    (then (return (call $zhex_bytes_empty))))
  (local.set $s (i32.wrap_i64 (local.get $start)))
  (local.set $count (i32.wrap_i64 (i64.sub (local.get $end) (local.get $start))))
  (local.set $out (array.new_default $zhex_bytes (local.get $count)))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $count)))
      (array.set $zhex_bytes (ref.as_non_null (local.get $out)) (local.get $i)
        (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $s) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (ref.as_non_null (local.get $out)))
`

const watM7List = `
(func $zhex_bytes_from_list (param $values (ref $zhex_list_i64)) (result (ref $zhex_result))
  (local $n i32) (local $i i32) (local $v i64)
  (local $items (ref null $zhex_arr_i64)) (local $out (ref null $zhex_bytes))
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $values)))
  (local.set $items (struct.get $zhex_list_i64 $items (local.get $values)))
  (if (i32.gt_u (local.get $n) (i32.const 67108864))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_errv (call $ec_bytes_limit) (call $m7_bytes_limit))))))
  (block $validated
    (loop $check
      (br_if $validated (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $v (array.get $zhex_arr_i64 (ref.as_non_null (local.get $items)) (local.get $i)))
      (if (i32.or (i64.lt_s (local.get $v) (i64.const 0)) (i64.gt_s (local.get $v) (i64.const 255)))
        (then
          (return (struct.new $zhex_result (i32.const 1)
            (call $zhex_errv (call $ec_bytes_range)
              (call $zhex_cat3 (call $m7_from_list_pre)
                (call $zhex_int_to_string (local.get $v))
                (call $m7_from_list_suf)))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $check)))
  (local.set $out (array.new_default $zhex_bytes (local.get $n)))
  (local.set $i (i32.const 0))
  (block $filled
    (loop $fill
      (br_if $filled (i32.ge_u (local.get $i) (local.get $n)))
      (array.set $zhex_bytes (ref.as_non_null (local.get $out)) (local.get $i)
        (i32.wrap_i64 (array.get $zhex_arr_i64 (ref.as_non_null (local.get $items)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $fill)))
  (struct.new $zhex_result (i32.const 0) (ref.as_non_null (local.get $out))))

(func $zhex_bytes_to_list (param $b (ref $zhex_bytes)) (result (ref $zhex_list_i64))
  (local $n i32) (local $i i32) (local $list (ref $zhex_list_i64))
  (local.set $n (array.len (local.get $b)))
  (if (i32.gt_u (local.get $n) (i32.const 1000000))
    (then (call $zhex_fail (i32.const 23))))
  (local.set $list (call $zhex_list_new_i64))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $list (call $zhex_list_append_i64 (local.get $list)
        (i64.extend_i32_u (array.get_u $zhex_bytes (local.get $b) (local.get $i)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.get $list))
`

const watM7Concat = `
(func $zhex_bytes_concat_checked (param $chunks (ref $zhex_list_ref)) (result (ref $zhex_result))
  (local $n i32) (local $i i32) (local $j i32) (local $clen i32) (local $at i32)
  (local $total i64) (local $items (ref null $zhex_arr_ref))
  (local $out (ref null $zhex_bytes)) (local $chunk (ref $zhex_bytes))
  (local.set $n (struct.get $zhex_list_ref $len (local.get $chunks)))
  (local.set $items (struct.get $zhex_list_ref $items (local.get $chunks)))
  (block $summed
    (loop $sum
      (br_if $summed (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $chunk (ref.cast (ref $zhex_bytes)
        (array.get $zhex_arr_ref (ref.as_non_null (local.get $items)) (local.get $i))))
      (local.set $total (i64.add (local.get $total)
        (i64.extend_i32_u (array.len (local.get $chunk)))))
      (if (i64.gt_s (local.get $total) (i64.const 67108864))
        (then (return (struct.new $zhex_result (i32.const 1)
          (call $zhex_errv (call $ec_bytes_limit) (call $m7_bytes_limit))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $sum)))
  (local.set $out (array.new_default $zhex_bytes (i32.wrap_i64 (local.get $total))))
  (local.set $i (i32.const 0))
  (block $joined
    (loop $outer
      (br_if $joined (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $chunk (ref.cast (ref $zhex_bytes)
        (array.get $zhex_arr_ref (ref.as_non_null (local.get $items)) (local.get $i))))
      (local.set $clen (array.len (local.get $chunk)))
      (local.set $j (i32.const 0))
      (block $chunkdone
        (loop $inner
          (br_if $chunkdone (i32.ge_u (local.get $j) (local.get $clen)))
          (array.set $zhex_bytes (ref.as_non_null (local.get $out)) (local.get $at)
            (array.get_u $zhex_bytes (local.get $chunk) (local.get $j)))
          (local.set $at (i32.add (local.get $at) (i32.const 1)))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br $inner)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $outer)))
  (struct.new $zhex_result (i32.const 0) (ref.as_non_null (local.get $out))))

(func $zhex_bytes_concat_plain (param $chunks (ref $zhex_list_ref)) (result (ref $zhex_bytes))
  (local $r (ref $zhex_result))
  (local.set $r (call $zhex_bytes_concat_checked (local.get $chunks)))
  (if (struct.get $zhex_result $tag (local.get $r))
    (then (call $zhex_fail (i32.const 24))))
  (ref.cast (ref $zhex_bytes) (struct.get $zhex_result $payload (local.get $r))))
`

const watM7FromUTF8 = `
;; utf8_measure returns the UTF-8 byte length of a code-point string.
(func $zhex_utf8_measure (param $s (ref $zhex_string)) (result i32)
  (local $n i32) (local $i i32) (local $cp i32) (local $len i32)
  (local.set $n (array.len (local.get $s)))
  (block $scanned
    (loop $scan
      (br_if $scanned (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $cp (array.get $zhex_string (local.get $s) (local.get $i)))
      (local.set $len (i32.add (local.get $len)
        (if (result i32)
          (i32.lt_u (local.get $cp) (i32.const 128))
          (then (i32.const 1))
          (else (if (result i32)
            (i32.lt_u (local.get $cp) (i32.const 2048))
            (then (i32.const 2))
            (else (if (result i32)
              (i32.lt_u (local.get $cp) (i32.const 65536))
              (then (i32.const 3))
              (else (i32.const 4)))))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $scan)))
  (local.get $len))

;; utf8_store writes the UTF-8 encoding of s into out at byte offset $at
;; (the caller reserved room) and returns the number of bytes written.
(func $zhex_utf8_store (param $s (ref $zhex_string)) (param $out (ref $zhex_bytes)) (param $at i32) (result i32)
  (local $n i32) (local $i i32) (local $cp i32) (local $w i32)
  (local.set $n (array.len (local.get $s)))
  (local.set $w (local.get $at))
  (block $written
    (loop $write
      (br_if $written (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $cp (array.get $zhex_string (local.get $s) (local.get $i)))
      (if (i32.lt_u (local.get $cp) (i32.const 128))
        (then
          (array.set $zhex_bytes (local.get $out) (local.get $w) (local.get $cp))
          (local.set $w (i32.add (local.get $w) (i32.const 1))))
        (else (if (i32.lt_u (local.get $cp) (i32.const 2048))
          (then
            (array.set $zhex_bytes (local.get $out) (local.get $w)
              (i32.or (i32.const 192) (i32.shr_u (local.get $cp) (i32.const 6))))
            (array.set $zhex_bytes (local.get $out) (i32.add (local.get $w) (i32.const 1))
              (i32.or (i32.const 128) (i32.and (local.get $cp) (i32.const 63))))
            (local.set $w (i32.add (local.get $w) (i32.const 2))))
          (else (if (i32.lt_u (local.get $cp) (i32.const 65536))
            (then
              (array.set $zhex_bytes (local.get $out) (local.get $w)
                (i32.or (i32.const 224) (i32.shr_u (local.get $cp) (i32.const 12))))
              (array.set $zhex_bytes (local.get $out) (i32.add (local.get $w) (i32.const 1))
                (i32.or (i32.const 128) (i32.and (i32.shr_u (local.get $cp) (i32.const 6)) (i32.const 63))))
              (array.set $zhex_bytes (local.get $out) (i32.add (local.get $w) (i32.const 2))
                (i32.or (i32.const 128) (i32.and (local.get $cp) (i32.const 63))))
              (local.set $w (i32.add (local.get $w) (i32.const 3))))
            (else
              (array.set $zhex_bytes (local.get $out) (local.get $w)
                (i32.or (i32.const 240) (i32.shr_u (local.get $cp) (i32.const 18))))
              (array.set $zhex_bytes (local.get $out) (i32.add (local.get $w) (i32.const 1))
                (i32.or (i32.const 128) (i32.and (i32.shr_u (local.get $cp) (i32.const 12)) (i32.const 63))))
              (array.set $zhex_bytes (local.get $out) (i32.add (local.get $w) (i32.const 2))
                (i32.or (i32.const 128) (i32.and (i32.shr_u (local.get $cp) (i32.const 6)) (i32.const 63))))
              (array.set $zhex_bytes (local.get $out) (i32.add (local.get $w) (i32.const 3))
                (i32.or (i32.const 128) (i32.and (local.get $cp) (i32.const 63))))
              (local.set $w (i32.add (local.get $w) (i32.const 4)))))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $write)))
  (i32.sub (local.get $w) (local.get $at)))

(func $zhex_bytes_from_utf8 (param $s (ref $zhex_string)) (result (ref $zhex_bytes))
  (local $len i32) (local $out (ref null $zhex_bytes))
  (local.set $len (call $zhex_utf8_measure (local.get $s)))
  (if (i32.gt_u (local.get $len) (i32.const 67108864))
    (then (call $zhex_fail (i32.const 24))))
  (local.set $out (array.new_default $zhex_bytes (local.get $len)))
  (drop (call $zhex_utf8_store (local.get $s) (ref.as_non_null (local.get $out)) (i32.const 0)))
  (ref.as_non_null (local.get $out)))
`

const watM7UTF8Lead = `
(func $zhex_utf8_lead (param $c i32) (result i32)
  (local $need i32) (local $lo i32) (local $hi i32)
  (local.set $lo (i32.const 128))
  (local.set $hi (i32.const 191))
  (if (i32.and (i32.ge_u (local.get $c) (i32.const 194)) (i32.le_u (local.get $c) (i32.const 223)))
    (then (local.set $need (i32.const 2))))
  (if (i32.eq (local.get $c) (i32.const 224))
    (then (local.set $need (i32.const 3)) (local.set $lo (i32.const 160))))
  (if (i32.and (i32.ge_u (local.get $c) (i32.const 225)) (i32.le_u (local.get $c) (i32.const 236)))
    (then (local.set $need (i32.const 3))))
  (if (i32.eq (local.get $c) (i32.const 237))
    (then (local.set $need (i32.const 3)) (local.set $hi (i32.const 159))))
  (if (i32.and (i32.ge_u (local.get $c) (i32.const 238)) (i32.le_u (local.get $c) (i32.const 239)))
    (then (local.set $need (i32.const 3))))
  (if (i32.eq (local.get $c) (i32.const 240))
    (then (local.set $need (i32.const 4)) (local.set $lo (i32.const 144))))
  (if (i32.and (i32.ge_u (local.get $c) (i32.const 241)) (i32.le_u (local.get $c) (i32.const 243)))
    (then (local.set $need (i32.const 4))))
  (if (i32.eq (local.get $c) (i32.const 244))
    (then (local.set $need (i32.const 4)) (local.set $hi (i32.const 143))))
  (if (i32.eqz (local.get $need))
    (then (return (i32.const 0))))
  (i32.or
    (i32.or (i32.shl (local.get $need) (i32.const 16))
            (i32.shl (local.get $lo) (i32.const 8)))
    (local.get $hi)))

;; utf8_valid reports whether bytes [from, to) of b are well-formed UTF-8.
(func $zhex_utf8_valid (param $b (ref $zhex_bytes)) (param $from i32) (param $to i32) (result i32)
  (local $n i32) (local $i i32) (local $c i32) (local $packed i32)
  (local $need i32) (local $lo i32) (local $hi i32)
  (local $k i32) (local $x i32)
  (local.set $n (i32.sub (local.get $to) (local.get $from)))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $c (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $from) (local.get $i))))
      (if (i32.lt_u (local.get $c) (i32.const 128))
        (then
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $scan)))
      (local.set $packed (call $zhex_utf8_lead (local.get $c)))
      (if (i32.eqz (local.get $packed))
        (then (return (i32.const 0))))
      (local.set $need (i32.shr_u (local.get $packed) (i32.const 16)))
      (local.set $lo (i32.and (i32.shr_u (local.get $packed) (i32.const 8)) (i32.const 255)))
      (local.set $hi (i32.and (local.get $packed) (i32.const 255)))
      (if (i32.gt_u (i32.add (local.get $i) (local.get $need)) (local.get $n))
        (then (return (i32.const 0))))
      (local.set $x (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $from) (i32.add (local.get $i) (i32.const 1)))))
      (if (i32.or (i32.lt_u (local.get $x) (local.get $lo)) (i32.gt_u (local.get $x) (local.get $hi)))
        (then (return (i32.const 0))))
      (local.set $k (i32.const 2))
      (block $checked
        (loop $cont
          (br_if $checked (i32.ge_u (local.get $k) (local.get $need)))
          (local.set $x (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $from) (i32.add (local.get $i) (local.get $k)))))
          (if (i32.or (i32.lt_u (local.get $x) (i32.const 128)) (i32.gt_u (local.get $x) (i32.const 191)))
            (then (return (i32.const 0))))
          (local.set $k (i32.add (local.get $k) (i32.const 1)))
          (br $cont)))
      (local.set $i (i32.add (local.get $i) (local.get $need)))
      (br $scan)))
  (i32.const 1))

(func $zhex_bytes_utf8_valid (param $b (ref $zhex_bytes)) (result i32)
  (call $zhex_utf8_valid (local.get $b) (i32.const 0) (array.len (local.get $b))))
`

const watM7UTF8Lossy = `
;; utf8_seq scans the continuation bytes after a lead at relative offset
;; $i inside [from, to): it returns the consumed length of a well-formed
;; sequence, or the negated length of the maximal valid subpart.
(func $zhex_utf8_seq (param $b (ref $zhex_bytes)) (param $from i32) (param $to i32) (param $i i32) (param $need i32) (param $lo i32) (param $hi i32) (result i32)
  (local $n i32) (local $j i32) (local $k i32) (local $x i32)
  (local $valid i32) (local $ok i32)
  (local.set $n (i32.sub (local.get $to) (local.get $from)))
  (local.set $j (i32.add (local.get $i) (i32.const 1)))
  (local.set $k (i32.const 1))
  (local.set $valid (i32.const 1))
  (local.set $ok (i32.const 1))
  (block $done
    (loop $cont
      (br_if $done (i32.ge_u (local.get $k) (local.get $need)))
      (if (i32.ge_u (local.get $j) (local.get $n))
        (then (local.set $ok (i32.const 0)) (br $done)))
      (local.set $x (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $from) (local.get $j))))
      (if (i32.eq (local.get $k) (i32.const 1))
        (then
          (if (i32.or (i32.lt_u (local.get $x) (local.get $lo)) (i32.gt_u (local.get $x) (local.get $hi)))
            (then (local.set $ok (i32.const 0)) (br $done))))
        (else
          (if (i32.or (i32.lt_u (local.get $x) (i32.const 128)) (i32.gt_u (local.get $x) (i32.const 191)))
            (then (local.set $ok (i32.const 0)) (br $done)))))
      (local.set $j (i32.add (local.get $j) (i32.const 1)))
      (local.set $valid (i32.add (local.get $valid) (i32.const 1)))
      (local.set $k (i32.add (local.get $k) (i32.const 1)))
      (br $cont)))
  (if (local.get $ok)
    (then (return (local.get $valid)))
    (else (return (i32.sub (i32.const 0) (local.get $valid)))))
  (unreachable))

;; utf8_lossy decodes bytes [from, to) of b under the pinned maximal-subpart
;; rule (one U+FFFD per maximal valid subpart, reprocessing the offending
;; byte); a two-pass count-then-fill keeps it linear.
(func $zhex_utf8_lossy (param $b (ref $zhex_bytes)) (param $from i32) (param $to i32) (result (ref $zhex_string))
  (local $n i32) (local $i i32) (local $count i32) (local $o i32)
  (local $c i32) (local $packed i32) (local $need i32) (local $lo i32) (local $hi i32)
  (local $consumed i32) (local $cp i32) (local $out (ref null $zhex_string))
  (local $base i32)
  (local.set $n (i32.sub (local.get $to) (local.get $from)))
  (block $counted
    (loop $countloop
      (br_if $counted (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $c (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $from) (local.get $i))))
      (if (i32.lt_u (local.get $c) (i32.const 128))
        (then
          (local.set $count (i32.add (local.get $count) (i32.const 1)))
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $countloop)))
      (local.set $packed (call $zhex_utf8_lead (local.get $c)))
      (if (i32.eqz (local.get $packed))
        (then
          (local.set $count (i32.add (local.get $count) (i32.const 1)))
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $countloop)))
      (local.set $need (i32.shr_u (local.get $packed) (i32.const 16)))
      (local.set $lo (i32.and (i32.shr_u (local.get $packed) (i32.const 8)) (i32.const 255)))
      (local.set $hi (i32.and (local.get $packed) (i32.const 255)))
      (local.set $consumed (call $zhex_utf8_seq (local.get $b) (local.get $from) (local.get $to)
        (local.get $i) (local.get $need) (local.get $lo) (local.get $hi)))
      (local.set $count (i32.add (local.get $count) (i32.const 1)))
      (if (i32.gt_s (local.get $consumed) (i32.const 0))
        (then (local.set $i (i32.add (local.get $i) (local.get $consumed))))
        (else (local.set $i (i32.add (local.get $i) (i32.sub (i32.const 0) (local.get $consumed))))))
      (br $countloop)))
  (local.set $out (array.new_default $zhex_string (local.get $count)))
  (local.set $i (i32.const 0))
  (block $filled
    (loop $fillloop
      (br_if $filled (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $base (i32.add (local.get $from) (local.get $i)))
      (local.set $c (array.get_u $zhex_bytes (local.get $b) (local.get $base)))
      (if (i32.lt_u (local.get $c) (i32.const 128))
        (then
          (array.set $zhex_string (ref.as_non_null (local.get $out)) (local.get $o) (local.get $c))
          (local.set $o (i32.add (local.get $o) (i32.const 1)))
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $fillloop)))
      (local.set $packed (call $zhex_utf8_lead (local.get $c)))
      (if (i32.eqz (local.get $packed))
        (then
          (array.set $zhex_string (ref.as_non_null (local.get $out)) (local.get $o) (i32.const 65533))
          (local.set $o (i32.add (local.get $o) (i32.const 1)))
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $fillloop)))
      (local.set $need (i32.shr_u (local.get $packed) (i32.const 16)))
      (local.set $lo (i32.and (i32.shr_u (local.get $packed) (i32.const 8)) (i32.const 255)))
      (local.set $hi (i32.and (local.get $packed) (i32.const 255)))
      (local.set $consumed (call $zhex_utf8_seq (local.get $b) (local.get $from) (local.get $to)
        (local.get $i) (local.get $need) (local.get $lo) (local.get $hi)))
      (if (i32.gt_s (local.get $consumed) (i32.const 0))
        (then
          (if (i32.eq (local.get $need) (i32.const 2))
            (then
              (local.set $cp (i32.or
                (i32.shl (i32.and (local.get $c) (i32.const 31)) (i32.const 6))
                (i32.and (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $base) (i32.const 1))) (i32.const 63)))))
            (else (if (i32.eq (local.get $need) (i32.const 3))
              (then
                (local.set $cp (i32.or
                  (i32.or
                    (i32.shl (i32.and (local.get $c) (i32.const 15)) (i32.const 12))
                    (i32.shl (i32.and (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $base) (i32.const 1))) (i32.const 63)) (i32.const 6)))
                  (i32.and (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $base) (i32.const 2))) (i32.const 63)))))
              (else
                (local.set $cp (i32.or
                  (i32.or
                    (i32.or
                      (i32.shl (i32.and (local.get $c) (i32.const 7)) (i32.const 18))
                      (i32.shl (i32.and (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $base) (i32.const 1))) (i32.const 63)) (i32.const 12)))
                    (i32.shl (i32.and (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $base) (i32.const 2))) (i32.const 63)) (i32.const 6)))
                  (i32.and (array.get_u $zhex_bytes (local.get $b) (i32.add (local.get $base) (i32.const 3))) (i32.const 63))))))))
          (local.set $i (i32.add (local.get $i) (local.get $consumed))))
        (else
          (local.set $cp (i32.const 65533))
          (local.set $i (i32.add (local.get $i) (i32.sub (i32.const 0) (local.get $consumed))))))
      (array.set $zhex_string (ref.as_non_null (local.get $out)) (local.get $o) (local.get $cp))
      (local.set $o (i32.add (local.get $o) (i32.const 1)))
      (br $fillloop)))
  (ref.as_non_null (local.get $out)))

(func $zhex_bytes_to_utf8 (param $b (ref $zhex_bytes)) (result (ref $zhex_result))
  (if (i32.eqz (call $zhex_bytes_utf8_valid (local.get $b)))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_errv (call $ec_bytes_utf8) (call $m7_utf8_invalid))))))
  (struct.new $zhex_result (i32.const 0)
    (call $zhex_utf8_lossy (local.get $b) (i32.const 0) (array.len (local.get $b)))))

(func $zhex_bytes_to_utf8_lossy (param $b (ref $zhex_bytes)) (result (ref $zhex_string))
  (call $zhex_utf8_lossy (local.get $b) (i32.const 0) (array.len (local.get $b))))
`

const watM7File = `
(func $zhex_stage_bytes_at (param $b (ref $zhex_bytes)) (param $off i32) (result i32)
  (local $n i32) (local $pages i32) (local $i i32)
  (local.set $n (array.len (local.get $b)))
  (local.set $pages (i32.div_u
    (i32.add (i32.add (local.get $off) (local.get $n)) (i32.const 65535))
    (i32.const 65536)))
  (if (i32.gt_u (local.get $pages) (memory.size))
    (then (drop (memory.grow (i32.sub (local.get $pages) (memory.size))))))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (i32.store8 (i32.add (local.get $off) (local.get $i))
        (array.get_u $zhex_bytes (local.get $b) (local.get $i)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.get $n))

(func $zhex_file_write_bytes (param $data (ref $zhex_bytes)) (param $path (ref $zhex_string)) (param $append i32) (result (ref $zhex_result))
  (local $lenp i32) (local $lend i32) (local $e i32)
  (local.set $lenp (call $zhex_stage_utf8_at (local.get $path) (i32.const 0)))
  (local.set $lend (call $zhex_stage_bytes_at (local.get $data) (i32.const 65536)))
  (local.set $e (call $zhex_host_fs_write_file (i32.const 0) (local.get $lenp) (i32.const 65536) (local.get $lend) (local.get $append)))
  (if (i32.eqz (local.get $e))
    (then (return (struct.new $zhex_result (i32.const 0) (ref.null eq)))))
  (struct.new $zhex_result (i32.const 1)
    (call $zhex_errv_write (call $ec_file_write)
      (call $zhex_cat5 (call $m3_cannot_open) (call $zhex_quote (local.get $path)) (call $m3_for_writing) (call $m3_colon_sp)
        (call $zhex_os_err (call $m3_v_open) (local.get $path) (local.get $e))) (local.get $path) (call $zhex_os_reason (local.get $e)))))
`
