package lang

import (
	"fmt"
	"sync"
)

// watPreludeShow is the recursive Json walker behind value.show
// (#530): $zhex_show_json renders a Json tree in check.equal's choice
// form, costing two depths per Json level (the choice and its payload
// container), exactly as the interpreter's rendering does. The scalar
// payloads go through the depth-checked *_at helpers so a payload
// past the limit shows ….
var (
	watPreludeShowOnce sync.Once
	watPreludeShowVal  string
)

func watPreludeShow() string {
	watPreludeShowOnce.Do(func() {
		watPreludeShowVal = buildWatShowPrelude()
	})
	return watPreludeShowVal
}

func buildWatShowPrelude() string {
	ellipsis := watStringExpr("…")
	return fmt.Sprintf(`
;; value.show: the Json tree walker (check.equal's choice form)
(func $zhex_show_str_at (param $s (ref $zhex_string)) (param $depth i32) (result (ref $zhex_string))
  (if (i32.ge_s (local.get $depth) (i32.const %[1]d))
    (then (return %[2]s)))
  (call $zhex_quote (local.get $s)))

(func $zhex_show_bool_at (param $b i32) (param $depth i32) (result (ref $zhex_string))
  (if (i32.ge_s (local.get $depth) (i32.const %[1]d))
    (then (return %[2]s)))
  (if (result (ref $zhex_string)) (local.get $b)
    (then %[3]s)
    (else %[4]s)))

(func $zhex_show_json (param $v (ref null eq)) (param $depth i32) (result (ref $zhex_string))
  (local $acc (ref null $zhex_refvec))
  (local $items (ref null $zhex_arr_ref))
  (local $keys (ref null $zhex_arr_str))
  (local $vals (ref null $zhex_arr_ref))
  (local $n i32)
  (local $i i32)
  (local $list (ref null $zhex_list_ref))
  (local $map (ref null $zhex_map_str_ref))
  (if (i32.ge_s (local.get $depth) (i32.const %[1]d))
    (then (return %[2]s)))
  (if (ref.test (ref $zt_Json_Null) (local.get $v))
    (then (return %[5]s)))
  (if (ref.test (ref $zt_Json_Bool) (local.get $v))
    (then (return (call $zhex_str_concat (call $zhex_str_concat %[6]s (call $zhex_show_bool_at (struct.get $zt_Json_Bool $f0 (ref.cast (ref $zt_Json_Bool) (local.get $v))) (i32.add (local.get $depth) (i32.const 1)))) %[7]s))))
  (if (ref.test (ref $zt_Json_Text) (local.get $v))
    (then (return (call $zhex_str_concat (call $zhex_str_concat %[8]s (call $zhex_show_str_at (struct.get $zt_Json_Text $f0 (ref.cast (ref $zt_Json_Text) (local.get $v))) (i32.add (local.get $depth) (i32.const 1)))) %[7]s))))
  (if (ref.test (ref $zt_Json_Number) (local.get $v))
    (then (return (call $zhex_str_concat (call $zhex_str_concat %[9]s (call $zhex_show_str_at (struct.get $zt_Json_Number $f0 (ref.cast (ref $zt_Json_Number) (local.get $v))) (i32.add (local.get $depth) (i32.const 1)))) %[7]s))))
  (if (ref.test (ref $zt_Json_List) (local.get $v))
    (then
      (if (i32.ge_s (i32.add (local.get $depth) (i32.const 1)) (i32.const %[1]d))
        (then (return (call $zhex_str_concat (call $zhex_str_concat %[10]s %[2]s) %[7]s))))
      (local.set $list (struct.get $zt_Json_List $f0 (ref.cast (ref $zt_Json_List) (local.get $v))))
      (local.set $items (struct.get $zhex_list_ref $items (local.get $list)))
      (local.set $n (struct.get $zhex_list_ref $len (local.get $list)))
      (local.set $acc (call $zjson_sb %[11]s))
      (local.set $i (i32.const 0))
      (block $jsonlistdone
        (loop $jsonlist
          (br_if $jsonlistdone (i32.ge_u (local.get $i) (local.get $n)))
          (if (i32.gt_u (local.get $i) (i32.const 0))
            (then (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %[12]s))))
          (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc))
            (call $zhex_show_json (array.get $zhex_arr_ref (local.get $items) (local.get $i)) (i32.add (local.get $depth) (i32.const 2)))))
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $jsonlist)))
      (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %[17]s))
      (return (call $zjson_sb_str (ref.as_non_null (local.get $acc))))))
  (if (i32.ge_s (i32.add (local.get $depth) (i32.const 1)) (i32.const %[1]d))
    (then (return (call $zhex_str_concat (call $zhex_str_concat %[13]s %[2]s) %[7]s))))
  (local.set $map (struct.get $zt_Json_Object $f0 (ref.cast (ref $zt_Json_Object) (local.get $v))))
  (call $zhex_map_compact_str_ref (ref.as_non_null (local.get $map)))
  (local.set $keys (struct.get $zhex_map_str_ref $keys (local.get $map)))
  (local.set $vals (struct.get $zhex_map_str_ref $vals (local.get $map)))
  (local.set $n (struct.get $zhex_map_str_ref $len (local.get $map)))
  (local.set $acc (call $zjson_sb %[14]s))
  (local.set $i (i32.const 0))
  (block $jsonobjdone
    (loop $jsonobj
      (br_if $jsonobjdone (i32.ge_u (local.get $i) (local.get $n)))
      (if (i32.gt_u (local.get $i) (i32.const 0))
        (then (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %[12]s))))
      (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc))
        (call $zhex_show_str_at (array.get $zhex_arr_str (local.get $keys) (local.get $i)) (i32.add (local.get $depth) (i32.const 2)))))
      (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %[15]s))
      (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc))
        (call $zhex_show_json (array.get $zhex_arr_ref (local.get $vals) (local.get $i)) (i32.add (local.get $depth) (i32.const 2)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $jsonobj)))
  (local.set $acc (call $zjson_sb_add (ref.as_non_null (local.get $acc)) %[16]s))
  (return (call $zjson_sb_str (ref.as_non_null (local.get $acc)))))
`, showMaxDepth, ellipsis,
		watStringExpr("true"), watStringExpr("false"), // 3, 4
		watStringExpr("Json.Null"),     // 5
		watStringExpr("Json.Bool("),    // 6
		watStringExpr(")"),             // 7
		watStringExpr("Json.Text("),    // 8
		watStringExpr("Json.Number("),  // 9
		watStringExpr("Json.List("),    // 10
		watStringExpr("Json.List(["),   // 11
		watStringExpr(", "),            // 12
		watStringExpr("Json.Object("),  // 13
		watStringExpr("Json.Object({"), // 14
		watStringExpr(": "),            // 15
		watStringExpr("})"),            // 16
		watStringExpr("])"))            // 17
}
