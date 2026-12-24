package lang

// watM3DataErrors builds the json.* failures, and the shape the xml.decode
// ones share (#378). The offset of a syntax failure is the interpreter's: a
// byte count in the input, as Go 1.27's decoder reports it.
const watM3DataErrors = `
;; where the parser last finished a token, and where it passed a colon
(global $zjson_tok (mut i32) (i32.const 0))
(global $zjson_colon (mut i32) (i32.const 0))

(func $zhex_or_empty (param $s (ref null $zhex_string)) (result (ref $zhex_string))
  (if (ref.is_null (local.get $s)) (then (return (array.new_fixed $zhex_string 0))))
  (ref.as_non_null (local.get $s)))

;; a detail that is present only from zero up
(func $zhex_count_detail (param $n i32) (result (ref $zhex_string))
  (if (i32.lt_s (local.get $n) (i32.const 0)) (then (return (array.new_fixed $zhex_string 0))))
  (call $zhex_int_to_string (i64.extend_i32_u (local.get $n))))

;; "<msg> at <quoted path>" with every detail a data failure can carry; an
;; absent one reads "", as error.detail answers for a missing key
(func $zjson_fail_d (param $code (ref $zhex_string)) (param $msg (ref $zhex_string)) (param $path (ref $zhex_string))
    (param $reason (ref null $zhex_string)) (param $expected (ref null $zhex_string)) (param $actual (ref null $zhex_string))
    (param $offset i32) (param $line i32) (param $column i32) (result (ref $zhex_result))
  (struct.new $zhex_result (i32.const 1)
    (call $zhex_errv_d (local.get $code)
      (call $zhex_cat3 (local.get $msg) (call $mj_at) (call $zhex_quote (local.get $path)))
      (array.new_fixed $zhex_arr_str 14
        (call $ek_path) (local.get $path)
        (call $ek_reason) (call $zhex_or_empty (local.get $reason))
        (call $ek_expected) (call $zhex_or_empty (local.get $expected))
        (call $ek_actual) (call $zhex_or_empty (local.get $actual))
        (call $ek_offset) (call $zhex_count_detail (local.get $offset))
        (call $ek_line) (call $zhex_count_detail (local.get $line))
        (call $ek_column) (call $zhex_count_detail (local.get $column))))))

;; the UTF-8 length of the first $k code points
(func $zjson_bytes (param $s (ref $zhex_string)) (param $k i32) (result i32)
  (local $i i32) (local $n i32) (local $c i32)
  (if (i32.gt_u (local.get $k) (array.len (local.get $s))) (then (local.set $k (array.len (local.get $s)))))
  (block $done
    (loop $each
      (br_if $done (i32.ge_u (local.get $i) (local.get $k)))
      (local.set $c (array.get $zhex_string (local.get $s) (local.get $i)))
      (local.set $n (i32.add (local.get $n)
        (i32.add (i32.add (i32.const 1) (i32.ge_u (local.get $c) (i32.const 128)))
          (i32.add (i32.ge_u (local.get $c) (i32.const 2048)) (i32.ge_u (local.get $c) (i32.const 65536))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $each)))
  (local.get $n))

(func $zjson_syn (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (param $offset i32) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_json_syntax) (local.get $msg) (local.get $path)
    (ref.null $zhex_string) (ref.null $zhex_string) (ref.null $zhex_string)
    (local.get $offset) (i32.const -1) (i32.const -1)))

;; a syntax failure just past the first $k code points
(func $zjson_at (param $s (ref $zhex_string)) (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (param $k i32) (result (ref $zhex_result))
  (call $zjson_syn (local.get $msg) (local.get $path) (call $zjson_bytes (local.get $s) (local.get $k))))

;; the character under the cursor is wrong
(func $zjson_bad (param $s (ref $zhex_string)) (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_at (local.get $s) (local.get $msg) (local.get $path) (i32.add (global.get $zjson_i) (i32.const 1))))

;; the input ends inside a token
(func $zjson_cut (param $s (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_at (local.get $s) (call $mj_unexp_eof) (local.get $path) (global.get $zjson_tok)))

;; the input ends where a container needs more
(func $zjson_endq (param $s (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_at (local.get $s) (call $mj_unexp_end) (local.get $path) (array.len (local.get $s))))

;; the input ends where a value should start: at the top, or after a colon
(func $zjson_no_value (param $s (ref $zhex_string)) (param $path (ref $zhex_string)) (param $ctx i32) (result (ref $zhex_result))
  (call $zjson_at (local.get $s) (call $mj_eof) (local.get $path)
    (select (global.get $zjson_colon) (i32.const 0) (i32.eq (local.get $ctx) (i32.const 2)))))

;; a \u escape the input is too short for: a cut while what is there is hex,
;; a bad escape otherwise
(func $zjson_short_esc (param $s (ref $zhex_string)) (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (param $at i32) (result (ref $zhex_result))
  (local $i i32)
  (local.set $i (local.get $at))
  (block $bad
    (loop $each
      (if (i32.ge_u (local.get $i) (array.len (local.get $s)))
        (then (return (call $zjson_cut (local.get $s) (local.get $path)))))
      (br_if $bad (i32.lt_s (call $mj_hex_val (array.get $zhex_string (local.get $s) (local.get $i))) (i32.const 0)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $each)))
  (call $zjson_at (local.get $s) (local.get $msg) (local.get $path) (i32.add (local.get $at) (i32.const 4))))

;; something other than a string where an object key belongs. Go reads the
;; token first, so a broken one reports itself
(func $zjson_key_fail (param $s (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (local $c i32) (local $start i32)
  (local $r (ref $zhex_result))
  (local.set $c (call $zjson_peek (local.get $s)))
  (local.set $start (global.get $zjson_i))
  (if (i32.or (i32.eq (local.get $c) (i32.const 123)) (i32.eq (local.get $c) (i32.const 91)))
    (then (return (call $zjson_at (local.get $s) (call $mj_member_name) (local.get $path) (i32.add (local.get $start) (i32.const 1))))))
  (if (i32.or (i32.or (i32.or (i32.eq (local.get $c) (i32.const 116)) (i32.eq (local.get $c) (i32.const 102)))
                      (i32.or (i32.eq (local.get $c) (i32.const 110)) (i32.eq (local.get $c) (i32.const 45))))
              (i32.and (i32.ge_u (local.get $c) (i32.const 48)) (i32.le_u (local.get $c) (i32.const 57))))
    (then
      (local.set $r (call $zjson_parse_value (local.get $s) (local.get $path) (i32.const 0) (i32.const 0)))
      (if (struct.get $zhex_result $tag (local.get $r)) (then (return (local.get $r))))
      (return (call $zjson_at (local.get $s) (call $mj_member_name) (local.get $path) (i32.add (local.get $start) (i32.const 1))))))
  (call $zjson_bad (local.get $s)
    (call $zhex_cat3 (call $mj_inv_char) (call $mj_char_q (local.get $c)) (call $mj_looking_b))
    (local.get $path)))

;; what follows the one value, at $end: a second value, or the second read's
;; own failure, which the interpreter reports without the "invalid JSON: "
(func $zjson_trailing (param $s (ref $zhex_string)) (param $end i32) (result (ref $zhex_result))
  (local $c i32)
  (local $r (ref $zhex_result))
  (local $e (ref null $zhex_err))
  (local $msg (ref null $zhex_string))
  (local $none (ref $zhex_string))
  (local.set $none (array.new_fixed $zhex_string 0))
  (local.set $c (call $zjson_peek (local.get $s)))
  (if (i32.or (i32.eq (local.get $c) (i32.const 123)) (i32.eq (local.get $c) (i32.const 91)))
    (then (return (call $zjson_at (local.get $s) (call $mj_multiple) (local.get $none) (i32.add (global.get $zjson_i) (i32.const 1))))))
  (global.set $zjson_tok (local.get $end))
  (local.set $r (call $zjson_parse_value (local.get $s) (local.get $none) (i32.const 0) (i32.const 0)))
  (if (i32.eqz (struct.get $zhex_result $tag (local.get $r)))
    (then (return (call $zjson_at (local.get $s) (call $mj_multiple) (local.get $none) (global.get $zjson_i)))))
  (local.set $e (ref.cast (ref $zhex_err) (struct.get $zhex_result $payload (local.get $r))))
  (local.set $msg (struct.get $zhex_err $message (local.get $e)))
  (if (call $zhex_str_eq (call $zhex_str_sub (ref.as_non_null (local.get $msg)) (i32.const 0) (i32.const 14)) (call $ev_prefix))
    (then
      (local.set $msg (call $zhex_str_sub (ref.as_non_null (local.get $msg)) (i32.const 14) (array.len (ref.as_non_null (local.get $msg)))))))
  (struct.new $zhex_result (i32.const 1)
    (call $zhex_errv_pairs (call $ec_json_syntax) (ref.as_non_null (local.get $msg))
      (call $ek_path) (local.get $none)
      (call $ek_offset) (call $zhex_count_detail (call $zjson_bytes (local.get $s) (local.get $end))))))

(func $zjson_depth (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_json_depth) (local.get $msg) (local.get $path)
    (ref.null $zhex_string) (ref.null $zhex_string) (ref.null $zhex_string)
    (i32.const -1) (i32.const -1) (i32.const -1)))

(func $zjson_type (param $msg (ref $zhex_string)) (param $path (ref $zhex_string))
    (param $expected (ref $zhex_string)) (param $actual (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_json_type) (local.get $msg) (local.get $path)
    (ref.null $zhex_string) (local.get $expected) (local.get $actual)
    (i32.const -1) (i32.const -1) (i32.const -1)))

(func $zjson_field_err (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (param $reason (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_json_field) (local.get $msg) (local.get $path)
    (local.get $reason) (ref.null $zhex_string) (ref.null $zhex_string)
    (i32.const -1) (i32.const -1) (i32.const -1)))

(func $zjson_range (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (param $reason (ref null $zhex_string))
    (param $expected (ref null $zhex_string)) (param $actual (ref null $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_json_range) (local.get $msg) (local.get $path)
    (local.get $reason) (local.get $expected) (local.get $actual)
    (i32.const -1) (i32.const -1) (i32.const -1)))

(global $zxml_names (mut (ref null $zhex_arr_ref)) (ref.null $zhex_arr_ref))

(func $zxml_node_name (param $s (ref $zjson_schema)) (result (ref $zhex_string))
  (local $tab (ref null $zhex_arr_ref))
  (local $n i32)
  (local $i i32)
  (local.set $tab (global.get $zxml_names))
  (if (ref.is_null (local.get $tab))
    (then (return (array.new_fixed $zhex_string 0))))
  (local.set $n (array.len (ref.as_non_null (local.get $tab))))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (if (ref.eq (array.get $zhex_arr_ref (ref.as_non_null (local.get $tab)) (local.get $i)) (local.get $s))
        (then
          (return (ref.cast (ref $zhex_string)
            (array.get $zhex_arr_ref (ref.as_non_null (local.get $tab)) (i32.add (local.get $i) (i32.const 1)))))))
      (local.set $i (i32.add (local.get $i) (i32.const 2)))
      (br $scan)))
  (array.new_fixed $zhex_string 0))

;; a decode shape failure: the schema node's type against the parsed kind
(func $zjson_mismatch (param $msg (ref $zhex_string)) (param $path (ref $zhex_string))
    (param $s (ref $zjson_schema)) (param $kind i32) (result (ref $zhex_result))
  (local $actual (ref null $zhex_string))
  (local.set $actual (call $ev_object))
  (if (i32.eq (local.get $kind) (i32.const 0)) (then (local.set $actual (call $ev_null))))
  (if (i32.eq (local.get $kind) (i32.const 1)) (then (local.set $actual (call $ev_bool))))
  (if (i32.eq (local.get $kind) (i32.const 2)) (then (local.set $actual (call $ev_string))))
  (if (i32.eq (local.get $kind) (i32.const 3)) (then (local.set $actual (call $ev_number))))
  (if (i32.eq (local.get $kind) (i32.const 4)) (then (local.set $actual (call $ev_array))))
  (call $zjson_type (local.get $msg) (local.get $path) (call $zxml_node_name (local.get $s)) (ref.as_non_null (local.get $actual))))

`

// watM4DataErrors builds the xml.decode failures. A syntax failure also
// carries the line and column the reader had reached.
const watM4DataErrors = `
;; an xml syntax failure stands where the reader is
(func $zxml_syn (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (local $s (ref $zhex_string))
  (local $i i32) (local $end i32) (local $line i32) (local $column i32)
  (local.set $s (ref.as_non_null (global.get $zxml_src)))
  (local.set $end (global.get $zxml_i))
  (if (i32.gt_u (local.get $end) (array.len (local.get $s))) (then (local.set $end (array.len (local.get $s)))))
  (local.set $line (i32.const 1))
  (local.set $column (i32.const 1))
  (block $done
    (loop $each
      (br_if $done (i32.ge_u (local.get $i) (local.get $end)))
      (local.set $column (i32.add (local.get $column) (i32.const 1)))
      (if (i32.eq (array.get $zhex_string (local.get $s) (local.get $i)) (i32.const 10))
        (then
          (local.set $line (i32.add (local.get $line) (i32.const 1)))
          (local.set $column (i32.const 1))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $each)))
  (call $zjson_fail_d (call $ec_xml_syntax) (local.get $msg) (local.get $path)
    (ref.null $zhex_string) (ref.null $zhex_string) (ref.null $zhex_string)
    (call $zjson_bytes (local.get $s) (local.get $end)) (local.get $line) (local.get $column)))

(func $zxml_type (param $msg (ref $zhex_string)) (param $path (ref $zhex_string))
    (param $expected (ref $zhex_string)) (param $actual (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_xml_type) (local.get $msg) (local.get $path)
    (ref.null $zhex_string) (local.get $expected) (local.get $actual)
    (i32.const -1) (i32.const -1) (i32.const -1)))

(func $zxml_field_err (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (param $reason (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_xml_field) (local.get $msg) (local.get $path)
    (local.get $reason) (ref.null $zhex_string) (ref.null $zhex_string)
    (i32.const -1) (i32.const -1) (i32.const -1)))

(func $zxml_range (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (param $reason (ref null $zhex_string))
    (param $expected (ref null $zhex_string)) (param $actual (ref null $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_xml_range) (local.get $msg) (local.get $path)
    (local.get $reason) (local.get $expected) (local.get $actual)
    (i32.const -1) (i32.const -1) (i32.const -1)))

(func $zxml_depth (param $msg (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (call $zjson_fail_d (call $ec_xml_depth) (local.get $msg) (local.get $path)
    (ref.null $zhex_string) (ref.null $zhex_string) (ref.null $zhex_string)
    (i32.const -1) (i32.const -1) (i32.const -1)))
`
