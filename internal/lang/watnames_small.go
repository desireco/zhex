package lang

import (
	"fmt"
	"strings"
)

// Small-program words (#508): text.between, text.replace-once, map.get, and
// json.at. The fail codes continue DESIGN-M3 §8 after int.mod-floor's 29.
const (
	watFailTextOnceOldEmpty     = 30 // replace-empty, text.replace-once old text is empty
	watFailTextBetweenFromEmpty = 31 // replace-empty, text.between from text is empty
	watFailTextBetweenToEmpty   = 32 // replace-empty, text.between to text is empty
)

const (
	watTextBetween     = "$zhex_text_between"
	watTextReplaceOnce = "$zhex_text_replace_once"
	watJsonAt          = "$zhex_json_at"
	watJsonPartIndex   = "$zjson_part_index"
)

func watMapGet(k watMapKey, v watSpec) string {
	return "$zhex_map_get_" + string(k) + "_" + string(v)
}

const watSmallText = `
(func $zhex_text_between (param $raw (ref $zhex_string)) (param $from (ref $zhex_string)) (param $to (ref $zhex_string)) (result (ref eq))
  (local $n i32)
  (local $m i32)
  (local $t i32)
  (local $lim i32)
  (local $i i32)
  (local $j i32)
  (local $start i32)
  (local $end i32)
  (local.set $n (array.len (local.get $raw)))
  (local.set $m (array.len (local.get $from)))
  (if (i32.eqz (local.get $m)) (then (call $zhex_fail (i32.const 31))))
  (local.set $t (array.len (local.get $to)))
  (if (i32.eqz (local.get $t)) (then (call $zhex_fail (i32.const 32))))
  (if (i32.le_u (local.get $m) (local.get $n))
    (then (local.set $lim (i32.add (i32.sub (local.get $n) (local.get $m)) (i32.const 1)))))
  (block $found-from
    (block $no-from
      (loop $scan-from
        (br_if $no-from (i32.ge_u (local.get $i) (local.get $lim)))
        (local.set $j (i32.const 0))
        (block $next-from
          (loop $cmp-from
            (br_if $next-from
              (i32.ne (array.get $zhex_string (local.get $raw) (i32.add (local.get $i) (local.get $j)))
                      (array.get $zhex_string (local.get $from) (local.get $j))))
            (local.set $j (i32.add (local.get $j) (i32.const 1)))
            (br_if $cmp-from (i32.lt_u (local.get $j) (local.get $m))))
          (local.set $start (i32.add (local.get $i) (local.get $m)))
          (br $found-from))
        (local.set $i (i32.add (local.get $i) (i32.const 1)))
        (br $scan-from)))
    (return (struct.new $zhex_none)))
  (local.set $lim (local.get $start))
  (if (i32.le_u (local.get $t) (i32.sub (local.get $n) (local.get $start)))
    (then (local.set $lim (i32.add (i32.sub (local.get $n) (local.get $t)) (i32.const 1)))))
  (local.set $i (local.get $start))
  (block $found-to
    (block $no-to
      (loop $scan-to
        (br_if $no-to (i32.ge_u (local.get $i) (local.get $lim)))
        (local.set $j (i32.const 0))
        (block $next-to
          (loop $cmp-to
            (br_if $next-to
              (i32.ne (array.get $zhex_string (local.get $raw) (i32.add (local.get $i) (local.get $j)))
                      (array.get $zhex_string (local.get $to) (local.get $j))))
            (local.set $j (i32.add (local.get $j) (i32.const 1)))
            (br_if $cmp-to (i32.lt_u (local.get $j) (local.get $t))))
          (local.set $end (local.get $i))
          (br $found-to))
        (local.set $i (i32.add (local.get $i) (i32.const 1)))
        (br $scan-to)))
    (return (struct.new $zhex_none)))
  (struct.new $zhex_some_ref (call $zhex_str_sub (local.get $raw) (local.get $start) (local.get $end))))

(func $zhex_text_replace_once (param $t (ref $zhex_string)) (param $old (ref $zhex_string)) (param $new (ref $zhex_string)) (result (ref $zhex_result))
  (local $n i32)
  (local $m i32)
  (local $lim i32)
  (local $i i32)
  (local $j i32)
  (local $occ i32)
  (local $count (ref $zhex_string))
  (local.set $n (array.len (local.get $t)))
  (local.set $m (array.len (local.get $old)))
  (if (i32.eqz (local.get $m)) (then (call $zhex_fail (i32.const 30))))
  (if (i32.le_u (local.get $m) (local.get $n))
    (then (local.set $lim (i32.add (i32.sub (local.get $n) (local.get $m)) (i32.const 1)))))
  (block $counted
    (loop $count
      (br_if $counted (i32.ge_u (local.get $i) (local.get $lim)))
      (local.set $j (i32.const 0))
      (block $nomatch
        (loop $cmp
          (br_if $nomatch
            (i32.ne (array.get $zhex_string (local.get $t) (i32.add (local.get $i) (local.get $j)))
                    (array.get $zhex_string (local.get $old) (local.get $j))))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br_if $cmp (i32.lt_u (local.get $j) (local.get $m))))
        (local.set $occ (i32.add (local.get $occ) (i32.const 1)))
        (local.set $i (i32.add (local.get $i) (local.get $m)))
        (br $count))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $count)))
  (if (i32.ne (local.get $occ) (i32.const 1))
    (then
      (local.set $count (call $zhex_int_to_string (i64.extend_i32_u (local.get $occ))))
      (return (struct.new $zhex_result (i32.const 1)
        (call $zhex_errv_pair (call $ec_text_once)
          (call $zhex_str_concat
            (call $zhex_str_concat (call $m508_once_pre) (local.get $count))
            (call $m508_once_suf))
          (call $ek_count) (local.get $count))))))
  (struct.new $zhex_result (i32.const 0)
    (call $zhex_text_replace (local.get $t) (local.get $old) (local.get $new))))
`

// watSmallMaps renders map.get for the nine map families: the same hash probe
// as contains, answering the stored value or the already-evaluated fallback.
func watSmallMaps() string {
	var b strings.Builder
	for _, k := range []watMapKey{watMapKeyI64, watMapKeyI32, watMapKeyStr} {
		for _, v := range []watSpec{watSpecI64, watSpecI32, watSpecRef} {
			keyType := map[string]string{"i64": "i64", "i32": "i32", "str": "(ref $zhex_string)"}[string(k)]
			valType := map[string]string{"i64": "i64", "i32": "i32", "ref": "(ref null eq)"}[string(v)]
			keysArr := "$zhex_arr_" + string(k)
			if k == watMapKeyStr {
				keysArr = "$zhex_arr_str"
			}
			valsArr := "$zhex_arr_" + string(v)
			hash := map[string]string{"i64": "$zhex_hash_i64", "i32": "$zhex_hash_i32", "str": "$zhex_hash_str"}[string(k)]
			var eq string
			switch k {
			case watMapKeyI64:
				eq = "(i64.eq (array.get " + keysArr + " (local.get $keys) (local.get $e)) (local.get $k))"
			case watMapKeyI32:
				eq = "(i32.eq (array.get " + keysArr + " (local.get $keys) (local.get $e)) (local.get $k))"
			default:
				eq = "(call $zhex_str_eq (array.get " + keysArr + " (local.get $keys) (local.get $e)) (local.get $k))"
			}
			typ := watMapType(k, v)
			fmt.Fprintf(&b, `
(func %s (param $m (ref %s)) (param $k %s) (param $fallback %s) (result %s)
  (local $b i32)
  (local $e i32)
  (local $keys (ref null %s))
  (local.set $b (i32.and (call %s (local.get $k))
    (i32.sub (array.len (struct.get %s $buckets (local.get $m))) (i32.const 1))))
  (local.set $keys (struct.get %s $keys (local.get $m)))
  (local.set $e (array.get $zhex_arr_i32 (struct.get %s $buckets (local.get $m)) (local.get $b)))
  (block $found
    (block $absent
      (loop $probe
        (br_if $absent (i32.eq (local.get $e) (i32.const -1)))
        (br_if $found %s)
        (local.set $e (array.get $zhex_arr_i32 (struct.get %s $next (local.get $m)) (local.get $e)))
        (br $probe)))
    (return (local.get $fallback)))
  (array.get %s (struct.get %s $vals (local.get $m)) (local.get $e)))
`, watMapGet(k, v), typ, keyType, valType, valType, keysArr, hash, typ, typ, typ, eq, typ, valsArr, typ)
		}
	}
	return b.String()
}

// watPreludeSmallJson is json.at over the Json tree: object parts are field
// names, list parts are canonical places, and a present Json.Null is a value.
const watPreludeSmallJson = `
(func $zjson_part_index (param $part (ref $zhex_string)) (result i64)
  (local $n i32)
  (local $i i32)
  (local $neg i32)
  (local $c i32)
  (local $acc i64)
  (local $d i64)
  (local.set $n (array.len (local.get $part)))
  (if (i32.eqz (local.get $n)) (then (return (i64.const -9223372036854775808))))
  (if (i32.eq (array.get $zhex_string (local.get $part) (i32.const 0)) (i32.const 45))
    (then
      (local.set $neg (i32.const 1))
      (local.set $i (i32.const 1))))
  (if (i32.ge_u (local.get $i) (local.get $n)) (then (return (i64.const -9223372036854775808))))
  (local.set $c (array.get $zhex_string (local.get $part) (local.get $i)))
  (if (i32.eq (local.get $c) (i32.const 48))
    (then
      (if (i32.ne (i32.add (local.get $i) (i32.const 1)) (local.get $n))
        (then (return (i64.const -9223372036854775808))))
      (if (local.get $neg) (then (return (i64.const -9223372036854775808))))
      (return (i64.const 0))))
  (if (i32.or (i32.lt_u (local.get $c) (i32.const 49)) (i32.gt_u (local.get $c) (i32.const 57)))
    (then (return (i64.const -9223372036854775808))))
  (block $done
    (loop $digits
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $c (array.get $zhex_string (local.get $part) (local.get $i)))
      (if (i32.or (i32.lt_u (local.get $c) (i32.const 48)) (i32.gt_u (local.get $c) (i32.const 57)))
        (then (return (i64.const -9223372036854775808))))
      (local.set $d (i64.extend_i32_u (i32.sub (local.get $c) (i32.const 48))))
      (if (i64.gt_u (local.get $acc) (i64.const 922337203685477580))
        (then (return (i64.const -9223372036854775808))))
      (local.set $acc (i64.mul (local.get $acc) (i64.const 10)))
      (if (i64.gt_u (local.get $acc) (i64.sub (i64.const 9223372036854775807) (local.get $d)))
        (then (return (i64.const -9223372036854775808))))
      (local.set $acc (i64.add (local.get $acc) (local.get $d)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $digits)))
  (if (local.get $neg)
    (then (local.set $acc (i64.sub (i64.const 0) (local.get $acc)))))
  (local.get $acc))

(func $zhex_json_at (param $v (ref null eq)) (param $path (ref $zhex_list_ref)) (result (ref eq))
  (local $cur (ref null eq))
  (local $items (ref null $zhex_arr_ref))
  (local $len i32)
  (local $i i32)
  (local $part (ref $zhex_string))
  (local $found (ref eq))
  (local $idx i64)
  (local $n i64)
  (local $list (ref null $zhex_list_ref))
  (local.set $cur (local.get $v))
  (local.set $len (struct.get $zhex_list_ref $len (local.get $path)))
  (local.set $items (struct.get $zhex_list_ref $items (local.get $path)))
  (block $done
    (loop $each
      (br_if $done (i32.ge_u (local.get $i) (local.get $len)))
      (local.set $part (ref.cast (ref $zhex_string)
        (array.get $zhex_arr_ref (ref.as_non_null (local.get $items)) (local.get $i))))
      (if (ref.test (ref $zt_Json_Object) (local.get $cur))
        (then
          (local.set $found (call $zhex_map_lookup_str_ref
            (struct.get $zt_Json_Object $f0 (ref.cast (ref $zt_Json_Object) (local.get $cur)))
            (local.get $part)))
          (if (ref.test (ref $zhex_none) (local.get $found))
            (then (return (struct.new $zhex_none))))
          (local.set $cur (struct.get $zhex_some_ref $value (ref.cast (ref $zhex_some_ref) (local.get $found)))))
        (else
          (if (ref.test (ref $zt_Json_List) (local.get $cur))
            (then
              (local.set $idx (call $zjson_part_index (local.get $part)))
              (if (i64.eq (local.get $idx) (i64.const -9223372036854775808))
                (then (return (struct.new $zhex_none))))
              (local.set $list (struct.get $zt_Json_List $f0 (ref.cast (ref $zt_Json_List) (local.get $cur))))
              (local.set $n (i64.extend_i32_u (struct.get $zhex_list_ref $len (local.get $list))))
              (if (i64.lt_s (local.get $idx) (i64.const 0))
                (then (local.set $idx (i64.add (local.get $idx) (local.get $n)))))
              (if (i32.or (i64.lt_s (local.get $idx) (i64.const 0)) (i64.ge_u (local.get $idx) (local.get $n)))
                (then (return (struct.new $zhex_none))))
              (local.set $cur (array.get $zhex_arr_ref
                (ref.as_non_null (struct.get $zhex_list_ref $items (local.get $list)))
                (i32.wrap_i64 (local.get $idx)))))
            (else
              (return (struct.new $zhex_none))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $each)))
  (struct.new $zhex_some_ref (local.get $cur)))
`
