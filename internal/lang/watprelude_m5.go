package lang

import (
	"fmt"
	"strings"
	"sync"
)

// watPreludeM5: Phase A list vocabulary helpers (plain/total forms). It is
// appended after watCallbackFamilies so the callback helpers can use the M2
// closure grid and result representation.
var (
	watPreludeM5Once sync.Once
	watPreludeM5Val  string
)

func watPreludeM5() string {
	watPreludeM5Once.Do(func() {
		watPreludeM5Val = buildWatPreludeM5()
	})
	return watPreludeM5Val
}

func watSpecList(s watSpec) string { return "$zhex_list_" + string(s) }
func watSpecArr(s watSpec) string  { return "$zhex_arr_" + string(s) }

func watElemRepr(s watSpec) string {
	switch s {
	case watSpecI64:
		return "i64"
	case watSpecI32:
		return "i32"
	}
	return "(ref null eq)"
}

func buildWatPreludeM5() string {
	var b strings.Builder
	b.WriteString("\n;; ---- Phase A list vocabulary helpers ----\n")
	specs := []watSpec{watSpecI64, watSpecI32, watSpecRef}
	for _, s := range specs {
		b.WriteString(watListConcatBody(s))
		b.WriteString(watListAppendAllBody(s))
		b.WriteString(watListRemoveAtBody(s))
		b.WriteString(watListReverseBody(s))
	}
	b.WriteString(watListUniqueI64Body())
	b.WriteString(watListUniqueRefBody())
	for _, in := range specs {
		for _, out := range specs {
			b.WriteString(watListMapIndexedBody(in, out))
		}
	}
	for _, a := range specs {
		for _, bb := range specs {
			for _, out := range specs {
				b.WriteString(watListZipWithBody(a, bb, out))
			}
		}
	}
	for _, t := range specs {
		b.WriteString(watListSortWithMsortBody(t))
		b.WriteString(watListSortWithBody(t))
	}
	for _, in := range specs {
		for _, out := range specs {
			b.WriteString(watListTryMapBody(in, out))
		}
	}
	return b.String()
}

func watListConcatBody(s watSpec) string {
	list, arr := watSpecList(s), watSpecArr(s)
	return fmt.Sprintf(`
;; list.concat: flatten one level; sum lengths with the million-element
;; check before allocating one exact-sized output array.
(func $zhex_list_concat_%[1]s (param $outer (ref $zhex_list_ref)) (result (ref %[2]s))
  (local $total i32)
  (local $i i32)
  (local $n i32)
  (local $w i32)
  (local $inner (ref null %[2]s))
  (local $arr (ref null %[3]s))
  (local $m i32)
  (local.set $n (struct.get $zhex_list_ref $len (local.get $outer)))
  (block $counted
    (loop $count
      (br_if $counted (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $inner (ref.cast (ref %[2]s)
        (array.get $zhex_arr_ref (struct.get $zhex_list_ref $items (local.get $outer)) (local.get $i))))
      (local.set $m (struct.get %[2]s $len (ref.as_non_null (local.get $inner))))
      (if (i32.gt_u (local.get $m) (i32.sub (i32.const 1000000) (local.get $total)))
        (then (call $zhex_fail (i32.const 8))))
      (local.set $total (i32.add (local.get $total) (local.get $m)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $count)))
  (local.set $arr (array.new_default %[3]s (local.get $total)))
  (local.set $i (i32.const 0))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $inner (ref.cast (ref %[2]s)
        (array.get $zhex_arr_ref (struct.get $zhex_list_ref $items (local.get $outer)) (local.get $i))))
      (local.set $m (struct.get %[2]s $len (ref.as_non_null (local.get $inner))))
      (if (i32.gt_u (local.get $m) (i32.const 0))
        (then
          (array.copy %[3]s %[3]s (ref.as_non_null (local.get $arr)) (local.get $w)
            (struct.get %[2]s $items (ref.as_non_null (local.get $inner))) (i32.const 0) (local.get $m))
          (local.set $w (i32.add (local.get $w) (local.get $m)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (struct.new %[2]s (local.get $arr) (local.get $total) (i32.const 0)))
`, string(s), list, arr)
}

func watListAppendAllBody(s watSpec) string {
	list, arr, _ := watSpecList(s), watSpecArr(s), watElemRepr(s)
	return fmt.Sprintf(`
;; list.append-all: guard and limit prechecks before mutation; snapshots src
;; only when dst and src alias the same list.
(func $zhex_list_append_all_%[1]s (param $dst (ref %[2]s)) (param $src (ref %[2]s)) (result (ref %[2]s))
  (local $srcItems (ref null %[3]s))
  (local $i i32)
  (local $n i32)
  (if (i32.ne (struct.get %[2]s $active (local.get $dst)) (i32.const 0))
    (then (call $zhex_fail (i32.const 10))))
  (local.set $n (struct.get %[2]s $len (local.get $src)))
  (if (i32.gt_u (local.get $n) (i32.sub (i32.const 1000000) (struct.get %[2]s $len (local.get $dst))))
    (then (call $zhex_fail (i32.const 8))))
  (if (i32.eqz (local.get $n))
    (then (return (local.get $dst))))
  (if (ref.eq (local.get $dst) (local.get $src))
    (then
      (local.set $srcItems (array.new_default %[3]s (local.get $n)))
      (array.copy %[3]s %[3]s (ref.as_non_null (local.get $srcItems)) (i32.const 0)
        (struct.get %[2]s $items (local.get $src)) (i32.const 0) (local.get $n)))
    (else
      (local.set $srcItems (struct.get %[2]s $items (local.get $src)))))
  (block $appended
    (loop $append
      (br_if $appended (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $dst (call $zhex_list_append_%[1]s (local.get $dst)
        (array.get %[3]s (ref.as_non_null (local.get $srcItems)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $append)))
  (local.get $dst))
`, string(s), list, arr)
}

func watListRemoveAtBody(s watSpec) string {
	list, arr, _ := watSpecList(s), watSpecArr(s), watElemRepr(s)
	clearTail := ""
	if s == watSpecRef {
		clearTail = "\n  (array.set $zhex_arr_ref (ref.as_non_null (local.get $items)) (i32.sub (i32.wrap_i64 (local.get $n)) (i32.const 1)) (ref.null eq))"
	}
	return fmt.Sprintf(`
;; list.remove-at: guard then range precheck; negative indexes count from
;; the end; failures leave the receiver unchanged.
(func $zhex_list_remove_at_%[1]s (param $list (ref %[2]s)) (param $index i64) (result (ref %[2]s))
  (local $n i64)
  (local $i i32)
  (local $items (ref null %[3]s))
  (if (i32.ne (struct.get %[2]s $active (local.get $list)) (i32.const 0))
    (then (call $zhex_fail (i32.const 10))))
  (local.set $n (i64.extend_i32_u (struct.get %[2]s $len (local.get $list))))
  (if (i64.lt_s (local.get $index) (i64.const 0))
    (then (local.set $index (i64.add (local.get $index) (local.get $n)))))
  (if (i64.ge_u (local.get $index) (local.get $n))
    (then (call $zhex_fail (i32.const 3))))
  (local.set $items (struct.get %[2]s $items (local.get $list)))
  (local.set $i (i32.wrap_i64 (local.get $index)))
  (block $shifted
    (loop $shift
      (br_if $shifted (i32.ge_u (i32.add (local.get $i) (i32.const 1)) (i32.wrap_i64 (local.get $n))))
      (array.set %[3]s (ref.as_non_null (local.get $items)) (local.get $i)
        (array.get %[3]s (ref.as_non_null (local.get $items)) (i32.add (local.get $i) (i32.const 1))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $shift)))%[4]s
  (struct.set %[2]s $len (local.get $list) (i32.sub (struct.get %[2]s $len (local.get $list)) (i32.const 1)))
  (local.get $list))
`, string(s), list, arr, clearTail)
}

func watListReverseBody(s watSpec) string {
	list, arr, _ := watSpecList(s), watSpecArr(s), watElemRepr(s)
	return fmt.Sprintf(`
;; list.reverse: fresh reversed copy sharing elements in one exact allocation.
(func $zhex_list_reverse_%[1]s (param $src (ref %[2]s)) (result (ref %[2]s))
  (local $srcItems (ref null %[3]s))
  (local $arr (ref null %[3]s))
  (local $i i32)
  (local $n i32)
  (local.set $srcItems (struct.get %[2]s $items (local.get $src)))
  (local.set $n (struct.get %[2]s $len (local.get $src)))
  (local.set $arr (array.new_default %[3]s (local.get $n)))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (array.set %[3]s (ref.as_non_null (local.get $arr)) (local.get $i)
        (array.get %[3]s (ref.as_non_null (local.get $srcItems))
          (i32.sub (i32.sub (local.get $n) (i32.const 1)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (struct.new %[2]s (local.get $arr) (local.get $n) (i32.const 0)))
`, string(s), list, arr)
}

func watListUniqueI64Body() string {
	return `
;; list.unique (Int): first occurrence order, O(n) via hash map.
(func $zhex_list_unique_i64 (param $src (ref $zhex_list_i64)) (result (ref $zhex_list_i64))
  (local $out (ref $zhex_list_i64))
  (local $seen (ref $zhex_map_i64_i32))
  (local $i i32)
  (local $n i32)
  (local $item i64)
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $src)))
  (local.set $out (call $zhex_list_new_i64))
  (local.set $seen (call $zhex_map_new_i64_i32))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $item (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $src)) (local.get $i)))
      (if (i32.eqz (call $zhex_map_contains_i64_i32 (local.get $seen) (local.get $item)))
        (then
          (drop (call $zhex_map_put_i64_i32 (local.get $seen) (local.get $item) (i32.const 1)))
          (local.set $out (call $zhex_list_append_i64 (local.get $out) (local.get $item)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $scan)))
  (local.get $out))
`
}

func watListUniqueRefBody() string {
	return `
;; list.unique (String): first occurrence order, O(n) via hash map; exact code-point equality.
(func $zhex_list_unique_ref (param $src (ref $zhex_list_ref)) (result (ref $zhex_list_ref))
  (local $out (ref $zhex_list_ref))
  (local $seen (ref $zhex_map_str_i32))
  (local $i i32)
  (local $n i32)
  (local $item (ref null eq))
  (local $s (ref null $zhex_string))
  (local.set $n (struct.get $zhex_list_ref $len (local.get $src)))
  (local.set $out (call $zhex_list_new_ref))
  (local.set $seen (call $zhex_map_new_str_i32))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $item (array.get $zhex_arr_ref (struct.get $zhex_list_ref $items (local.get $src)) (local.get $i)))
      (local.set $s (ref.cast (ref $zhex_string) (local.get $item)))
      (if (i32.eqz (call $zhex_map_contains_str_i32 (local.get $seen) (ref.as_non_null (local.get $s))))
        (then
          (drop (call $zhex_map_put_str_i32 (local.get $seen) (ref.as_non_null (local.get $s)) (i32.const 1)))
          (local.set $out (call $zhex_list_append_ref (local.get $out) (local.get $item)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $scan)))
  (local.get $out))
`
}

func watListMapIndexedBody(in, out watSpec) string {
	inList, inArr := watSpecList(in), watSpecArr(in)
	outList, outArr := watSpecList(out), watSpecArr(out)
	clo := watCloType([]watSpec{watSpecI64, in}, out)
	return fmt.Sprintf(`
;; list.map-indexed: calls transform(index, item) left to right, holding
;; the source traversal guard, filling one exact-sized output array.
(func $zhex_list_map_indexed_%[1]s_%[2]s (param $src (ref %[3]s)) (param $clo (ref $zhex_closure)) (result (ref %[4]s))
  (local $items (ref null %[5]s))
  (local $arr (ref null %[7]s))
  (local $i i32)
  (local $n i32)
  (local.set $items (struct.get %[3]s $items (local.get $src)))
  (local.set $n (struct.get %[3]s $len (local.get $src)))
  (local.set $arr (array.new_default %[7]s (local.get $n)))
  (struct.set %[3]s $active (local.get $src)
    (i32.add (struct.get %[3]s $active (local.get $src)) (i32.const 1)))
  (block $done
    (loop $map
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (array.set %[7]s (ref.as_non_null (local.get $arr)) (local.get $i)
        (local.get $clo)
        (i64.extend_i32_u (local.get $i))
        (array.get %[5]s (ref.as_non_null (local.get $items)) (local.get $i))
        (local.get $clo)
        (struct.get $zhex_closure $fn)
        (ref.cast (ref %[6]s))
        (call_ref %[6]s))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $map)))
  (struct.set %[3]s $active (local.get $src)
    (i32.sub (struct.get %[3]s $active (local.get $src)) (i32.const 1)))
  (struct.new %[4]s (local.get $arr) (local.get $n) (i32.const 0)))
`, string(in), string(out), inList, outList, inArr, clo, outArr)
}

func watListZipWithBody(a, b, out watSpec) string {
	aList, aArr := watSpecList(a), watSpecArr(a)
	bList, bArr := watSpecList(b), watSpecArr(b)
	outList, outArr := watSpecList(out), watSpecArr(out)
	clo := watCloType([]watSpec{a, b}, out)
	return fmt.Sprintf(`
;; list.zip-with: pairs up to the shorter list, holding both guards,
;; filling one exact-sized output array.
(func $zhex_list_zip_with_%[1]s_%[2]s_%[3]s (param $a (ref %[4]s)) (param $b (ref %[5]s)) (param $clo (ref $zhex_closure)) (result (ref %[6]s))
  (local $aitems (ref null %[7]s))
  (local $bitems (ref null %[8]s))
  (local $arr (ref null %[10]s))
  (local $i i32)
  (local $n i32)
  (local.set $aitems (struct.get %[4]s $items (local.get $a)))
  (local.set $bitems (struct.get %[5]s $items (local.get $b)))
  (local.set $n (struct.get %[4]s $len (local.get $a)))
  (if (i32.lt_u (struct.get %[5]s $len (local.get $b)) (local.get $n))
    (then (local.set $n (struct.get %[5]s $len (local.get $b)))))
  (local.set $arr (array.new_default %[10]s (local.get $n)))
  (struct.set %[4]s $active (local.get $a)
    (i32.add (struct.get %[4]s $active (local.get $a)) (i32.const 1)))
  (struct.set %[5]s $active (local.get $b)
    (i32.add (struct.get %[5]s $active (local.get $b)) (i32.const 1)))
  (block $done
    (loop $zip
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (array.set %[10]s (ref.as_non_null (local.get $arr)) (local.get $i)
        (local.get $clo)
        (array.get %[7]s (ref.as_non_null (local.get $aitems)) (local.get $i))
        (array.get %[8]s (ref.as_non_null (local.get $bitems)) (local.get $i))
        (local.get $clo)
        (struct.get $zhex_closure $fn)
        (ref.cast (ref %[9]s))
        (call_ref %[9]s))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $zip)))
  (struct.set %[4]s $active (local.get $a)
    (i32.sub (struct.get %[4]s $active (local.get $a)) (i32.const 1)))
  (struct.set %[5]s $active (local.get $b)
    (i32.sub (struct.get %[5]s $active (local.get $b)) (i32.const 1)))
  (struct.new %[6]s (local.get $arr) (local.get $n) (i32.const 0)))
`, string(a), string(b), string(out), aList, bList, outList, aArr, bArr, clo, outArr)
}

func watListSortWithMsortBody(t watSpec) string {
	arr := watSpecArr(t)
	clo := watCloType([]watSpec{t, t}, watSpecI64)
	return fmt.Sprintf(`
;; stable merge-sort pass for list.sort-with; compare(right, left) < 0
;; moves the right element first, keeping equal elements in source order.
(func $zhex_list_msort_with_%[1]s (param $src (ref null %[2]s)) (param $dst (ref null %[2]s)) (param $n i32) (param $w i32) (param $clo (ref $zhex_closure))
  (local $i i32)
  (local $l i32)
  (local $r i32)
  (local $le i32)
  (local $re i32)
  (local $o i32)
  (local $left i32)
  (block $chunks
    (loop $chunk
      (br_if $chunks (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $le (i32.add (local.get $i) (local.get $w)))
      (if (i32.gt_u (local.get $le) (local.get $n))
        (then (local.set $le (local.get $n))))
      (local.set $re (i32.add (local.get $le) (local.get $w)))
      (if (i32.gt_u (local.get $re) (local.get $n))
        (then (local.set $re (local.get $n))))
      (local.set $l (local.get $i))
      (local.set $r (local.get $le))
      (local.set $o (local.get $i))
      (block $chunkdone
        (loop $merge
          (local.set $left
            (if (result i32) (i32.lt_u (local.get $l) (local.get $le))
              (then
                (if (result i32) (i32.ge_u (local.get $r) (local.get $re))
                  (then (i32.const 1))
                  (else
                    (if (result i32)
                      (i64.lt_s
                        (local.get $clo)
                        (array.get %[2]s (local.get $src) (local.get $r))
                        (array.get %[2]s (local.get $src) (local.get $l))
                        (local.get $clo)
                        (struct.get $zhex_closure $fn)
                        (ref.cast (ref %[3]s))
                        (call_ref %[3]s)
                        (i64.const 0))
                      (then (i32.const 0))
                      (else (i32.const 1)))))
              )(else (i32.const 0))))
          (if (local.get $left)
            (then
              (array.set %[2]s (local.get $dst) (local.get $o)
                (array.get %[2]s (local.get $src) (local.get $l)))
              (local.set $l (i32.add (local.get $l) (i32.const 1)))
              (local.set $o (i32.add (local.get $o) (i32.const 1)))
              (br $merge)))
          (if (i32.lt_u (local.get $r) (local.get $re))
            (then
              (array.set %[2]s (local.get $dst) (local.get $o)
                (array.get %[2]s (local.get $src) (local.get $r)))
              (local.set $r (i32.add (local.get $r) (i32.const 1)))
              (local.set $o (i32.add (local.get $o) (i32.const 1)))
              (br $merge)))
      )
      (local.set $i (i32.add (local.get $i) (i32.mul (local.get $w) (i32.const 2))))
      (br $chunk)))))
`, string(t), arr, clo)
}

func watListSortWithBody(t watSpec) string {
	list, arr := watSpecList(t), watSpecArr(t)
	return fmt.Sprintf(`
;; list.sort-with: stable ascending copy; no comparator calls on 0/1 elements.
(func $zhex_list_sort_with_%[1]s (param $src (ref %[2]s)) (param $clo (ref $zhex_closure)) (result (ref %[2]s))
  (local $items (ref null %[3]s))
  (local $arr (ref null %[3]s))
  (local $buf (ref null %[3]s))
  (local $n i32)
  (local $w i32)
  (local $i i32)
  (local $out (ref %[2]s))
  (local.set $items (struct.get %[2]s $items (local.get $src)))
  (local.set $n (struct.get %[2]s $len (local.get $src)))
  (local.set $arr (array.new_default %[3]s (local.get $n)))
  (local.set $buf (array.new_default %[3]s (local.get $n)))
  (struct.set %[2]s $active (local.get $src)
    (i32.add (struct.get %[2]s $active (local.get $src)) (i32.const 1)))
  (block $copied
    (loop $copy
      (br_if $copied (i32.ge_u (local.get $i) (local.get $n)))
      (array.set %[3]s (local.get $arr) (local.get $i)
        (array.get %[3]s (local.get $items) (local.get $i)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.set $w (i32.const 1))
  (block $sorted
    (loop $level
      (br_if $sorted (i32.ge_u (local.get $w) (local.get $n)))
      (call $zhex_list_msort_with_%[1]s (local.get $arr) (local.get $buf) (local.get $n) (local.get $w) (local.get $clo))
      (local.set $i (i32.const 0))
      (block $restored
        (loop $restore
          (br_if $restored (i32.ge_u (local.get $i) (local.get $n)))
          (array.set %[3]s (local.get $arr) (local.get $i)
            (array.get %[3]s (local.get $buf) (local.get $i)))
          (local.set $i (i32.add (local.get $i) (i32.const 1)))
          (br $restore)))
      (local.set $w (i32.add (local.get $w) (local.get $w)))
      (br $level)))
  (struct.set %[2]s $active (local.get $src)
    (i32.sub (struct.get %[2]s $active (local.get $src)) (i32.const 1)))
  (local.set $out (struct.new %[2]s (local.get $arr) (local.get $n) (i32.const 0)))
  (local.get $out))
`, string(t), list, arr)
}

func watListTryMapBody(in, out watSpec) string {
	inList, inArr := watSpecList(in), watSpecArr(in)
	outList := watSpecList(out)
	clo := watCloType([]watSpec{in}, watSpecRef)
	appendExpr := ""
	switch out {
	case watSpecI64:
		appendExpr = `(local.set $out (call $zhex_list_append_i64 (local.get $out)
        (struct.get $zhex_some_i64 $value
          (ref.cast (ref $zhex_some_i64) (local.get $payload)))))`
	case watSpecI32:
		appendExpr = `(local.set $out (call $zhex_list_append_i32 (local.get $out)
        (call $zhex_unbox_i32 (local.get $payload))))`
	default:
		appendExpr = `(local.set $out (call $zhex_list_append_ref (local.get $out)
        (local.get $payload)))`
	}
	return fmt.Sprintf(`
;; list.try-map: stops at the first failing callback and returns its Result
;; unchanged; holds the source guard through the whole call.
(func $zhex_list_try_map_%[1]s_%[2]s (param $src (ref %[3]s)) (param $clo (ref $zhex_closure)) (result (ref $zhex_result))
  (local $out (ref %[4]s))
  (local $i i32)
  (local $n i32)
  (local $res (ref $zhex_result))
  (local $payload (ref null eq))
  (local.set $n (struct.get %[3]s $len (local.get $src)))
  (local.set $out (call $zhex_list_new_%[2]s))
  (struct.set %[3]s $active (local.get $src)
    (i32.add (struct.get %[3]s $active (local.get $src)) (i32.const 1)))
  (block $done
    (loop $map
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $res
        (ref.cast (ref $zhex_result)
          (local.get $clo)
          (array.get %[5]s (struct.get %[3]s $items (local.get $src)) (local.get $i))
          (local.get $clo)
          (struct.get $zhex_closure $fn)
          (ref.cast (ref %[6]s))
          (call_ref %[6]s)))
      (if (struct.get $zhex_result $tag (local.get $res))
        (then
          (struct.set %[3]s $active (local.get $src)
            (i32.sub (struct.get %[3]s $active (local.get $src)) (i32.const 1)))
          (return (local.get $res))))
      (local.set $payload (struct.get $zhex_result $payload (local.get $res)))
      %[7]s
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $map)))
  (struct.set %[3]s $active (local.get $src)
    (i32.sub (struct.get %[3]s $active (local.get $src)) (i32.const 1)))
  (struct.new $zhex_result (i32.const 0) (local.get $out)))
`, string(in), string(out), inList, outList, inArr, clo, appendExpr)
}
