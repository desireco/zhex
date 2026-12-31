package lang

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// The wasm milestone-4 runtime prelude (internal/wasm/DESIGN-M4.md §2-§4):
// the six void-result closure grid rows (§3a), the checked List index read
// (§4), and the xml.decode runtime (§2) — a pure-computation element-tree
// parser plus a schema-directed decode that reuses the M3 json schema,
// clone-memo, and failure-envelope machinery verbatim. Every xml failure is
// Results through $zjson_fail_d's "<message> at \"<path>\"" shape; unhandled
// top-level failures stage via the M3 code-16 path (runners unchanged).
var (
	watPreludeM4Once sync.Once
	watPreludeM4Val  string
)

func watPreludeM4() string {
	watPreludeM4Once.Do(func() {
		watPreludeM4Val = strings.Join([]string{
			watM4Types,
			watM4CloVoidRows,
			watM4CheckedReads,
			watM4XmlLiterals(),
			watM4XmlHelpers,
			watM4XmlParse,
			watM4XmlDecode,
			watM4DataErrors,
		}, "")
	})
	return watPreludeM4Val
}

// watM4Types: the xml element tree (§2a) — one rec group; attrs are
// $zxml_attr structs and children are elem refs, both boxed into the
// nullable-eqref array; text and children accumulate in vectors until
// the close tag finalizes the exact decoder representation. The names
// global pairs schema-node refs with their Zhex type names: the emitter's schema builders fill it (wat.go
// appendSchemaFuncs), $zxml_node_name reads it back so `expected <Type>`
// failures render the interpreter's jsonSchema.typ string, aliases included.
const watM4Types = `
;; zhex wasm runtime prelude, milestone 4 (DESIGN-M4 2-4)
(rec
  (type $zxml_elem
    (struct (field $name (ref $zhex_string))
            (field $attrs (ref null $zhex_arr_ref))
            (field $text (mut (ref null $zhex_string)))
            (field $children (mut (ref null $zhex_arr_ref)))
            (field $text_chunks (mut (ref null $zhex_refvec)))
            (field $child_items (mut (ref null $zhex_refvec)))))
  (type $zxml_attr (struct (field $name (ref $zhex_string)) (field $value (ref $zhex_string)))))
(type $zxml_cpvec (struct (field $items (mut (ref $zhex_string))) (field $len (mut i32))))
(global $zxml_i (mut i32) (i32.const 0))
(global $zxml_name (mut (ref null $zhex_string)) (ref.null $zhex_string))
(global $zxml_err (mut (ref null $zhex_result)) (ref.null $zhex_result))
(global $zxml_line (mut i32) (i32.const 1))
(global $zxml_src (mut (ref null $zhex_string)) (ref.null $zhex_string))
(global $zxml_ent (mut (ref null $zhex_string)) (ref.null $zhex_string))
(global $zxml_int_val (mut i64) (i64.const 0))
`

// watM4CloVoidRows: the `v` result marker of the closure functype grid
// (§3a) — void rows for arities 1-2 over the three element reprs, and all
// four rows for a word without parameters that is passed on (#538).
const watM4CloVoidRows = `
(type $zhex_clo_r_i64 (func (param (ref $zhex_closure)) (result i64)))
(type $zhex_clo_r_i32 (func (param (ref $zhex_closure)) (result i32)))
(type $zhex_clo_r_ref (func (param (ref $zhex_closure)) (result (ref null eq))))
(type $zhex_clo_r_v (func (param (ref $zhex_closure))))
(type $zhex_clo_i64_r_v (func (param (ref $zhex_closure)) (param i64)))
(type $zhex_clo_i32_r_v (func (param (ref $zhex_closure)) (param i32)))
(type $zhex_clo_ref_r_v (func (param (ref $zhex_closure)) (param (ref null eq))))
(type $zhex_clo_i64_i64_r_v (func (param (ref $zhex_closure)) (param i64) (param i64)))
(type $zhex_clo_i64_i32_r_v (func (param (ref $zhex_closure)) (param i64) (param i32)))
(type $zhex_clo_i64_ref_r_v (func (param (ref $zhex_closure)) (param i64) (param (ref null eq))))
(type $zhex_clo_i32_i64_r_v (func (param (ref $zhex_closure)) (param i32) (param i64)))
(type $zhex_clo_i32_i32_r_v (func (param (ref $zhex_closure)) (param i32) (param i32)))
(type $zhex_clo_i32_ref_r_v (func (param (ref $zhex_closure)) (param i32) (param (ref null eq))))
(type $zhex_clo_ref_i64_r_v (func (param (ref $zhex_closure)) (param (ref null eq)) (param i64)))
(type $zhex_clo_ref_i32_r_v (func (param (ref $zhex_closure)) (param (ref null eq)) (param i32)))
(type $zhex_clo_ref_ref_r_v (func (param (ref $zhex_closure)) (param (ref null eq)) (param (ref null eq))))
`

// watM4CheckedReads: the checked List index read (§4) — in bounds wraps the
// element with M1 boxing, out of bounds is list-range with the interpreter
// listRead message
const watM4CheckedReads = `
(func $zhex_list_get_checked_i64 (param $list (ref $zhex_list_i64)) (param $index i64) (result (ref $zhex_result))
  (local $n i64) (local $given i64)
  (local.set $given (local.get $index))
  (local.set $n (i64.extend_i32_u (struct.get $zhex_list_i64 $len (local.get $list))))
  (if (i64.lt_s (local.get $index) (i64.const 0))
    (then (local.set $index (i64.add (local.get $index) (local.get $n)))))
  (if (i64.ge_u (local.get $index) (local.get $n))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_errv_pairs (call $ec_list_range) (call $mx_list_range) (call $ek_index) (call $zhex_int_to_string (local.get $given)) (call $ek_length) (call $zhex_int_to_string (local.get $n)))))))
  (struct.new $zhex_result (i32.const 0)
    (struct.new $zhex_some_i64
      (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $list)) (i32.wrap_i64 (local.get $index))))))

(func $zhex_list_get_checked_i32 (param $list (ref $zhex_list_i32)) (param $index i64) (result (ref $zhex_result))
  (local $n i64) (local $given i64)
  (local.set $given (local.get $index))
  (local.set $n (i64.extend_i32_u (struct.get $zhex_list_i32 $len (local.get $list))))
  (if (i64.lt_s (local.get $index) (i64.const 0))
    (then (local.set $index (i64.add (local.get $index) (local.get $n)))))
  (if (i64.ge_u (local.get $index) (local.get $n))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_errv_pairs (call $ec_list_range) (call $mx_list_range) (call $ek_index) (call $zhex_int_to_string (local.get $given)) (call $ek_length) (call $zhex_int_to_string (local.get $n)))))))
  (struct.new $zhex_result (i32.const 0)
    (ref.i31
      (array.get $zhex_arr_i32 (struct.get $zhex_list_i32 $items (local.get $list)) (i32.wrap_i64 (local.get $index))))))

(func $zhex_list_get_checked_ref (param $list (ref $zhex_list_ref)) (param $index i64) (result (ref $zhex_result))
  (local $n i64) (local $given i64)
  (local.set $given (local.get $index))
  (local.set $n (i64.extend_i32_u (struct.get $zhex_list_ref $len (local.get $list))))
  (if (i64.lt_s (local.get $index) (i64.const 0))
    (then (local.set $index (i64.add (local.get $index) (local.get $n)))))
  (if (i64.ge_u (local.get $index) (local.get $n))
    (then (return (struct.new $zhex_result (i32.const 1)
      (call $zhex_errv_pairs (call $ec_list_range) (call $mx_list_range) (call $ek_index) (call $zhex_int_to_string (local.get $given)) (call $ek_length) (call $zhex_int_to_string (local.get $n)))))))
  (struct.new $zhex_result (i32.const 0)
    (array.get $zhex_arr_ref (struct.get $zhex_list_ref $items (local.get $list)) (i32.wrap_i64 (local.get $index)))))
`

// watM4XmlLiterals renders the xml message fragments as zero-arg string
// funcs (watStrFn), literals pinned from the interpreter (xml_codec.go) and
// Go 1.27's encoding/xml error phrasing; nothing derives from Go at emit or
// test time.
func watM4XmlLiterals() string {
	literals := map[string]string{
		"$mx_inv_pre":      "invalid XML: XML syntax error on line ",
		"$mx_colon":        ": ",
		"$mx_unexp_eof":    "unexpected EOF",
		"$mx_cdata_eof":    "unexpected EOF in CDATA section",
		"$mx_cdata_end":    "unescaped ]]> not in CDATA section",
		"$mx_lt_quoted":    "unescaped < inside quoted string",
		"$mx_bad_comment":  "invalid sequence <!- not part of <!--",
		"$mx_dashes":       "invalid sequence \"--\" not allowed in comments",
		"$mx_exp_target":   "expected target name after <?",
		"$mx_exp_attr":     "expected attribute name in element",
		"$mx_between":      "invalid characters between </",
		"$mx_and_gt":       " and >",
		"$mx_in_space":     "> in space ",
		"$mx_end_in_space": "> in space ",
		"$mx_closed_by_sp": " closed by </",
		"$mx_version_pre":  "invalid XML: xml: unsupported version ",
		"$mx_version_suf":  "; only version 1.0 is supported",
		"$mx_enc_pre":      "invalid XML: xml: encoding ",
		"$mx_enc_suf":      " declared but Decoder.CharsetReader is nil",
		"$mx_version_eq":   "version=",
		"$mx_encoding_eq":  "encoding=",
		"$mx_version_1":    "1.0",
		"$mx_utf8":         "utf-8",
		"$mx_target_xml":   "xml",
		"$mx_cdata_open":   "CDATA[",
		"$mx_exp_name":     "expected element name after <",
		"$mx_exp_name_sl":  "expected element name after </",
		"$mx_inv_name":     "invalid XML name: ",
		"$mx_gt":           ">",
		"$mx_unexp_end":    "unexpected end element </",
		"$mx_elem_pre":     "element <",
		"$mx_closed_by":    "> closed by </",
		"$mx_inv_cdata":    "invalid <![ sequence",
		"$mx_exp_sl_gt":    "expected /> in element",
		"$mx_attr_no_eq":   "attribute name without = in element",
		"$mx_attr_unq":     "unquoted or missing attribute value in element",
		"$mx_ent_pre_bare": "invalid character entity ",
		"$mx_nosemi":       " (no semicolon)",
		"$mx_bad_cp":       "illegal character code U+",
		"$mx_ns_mid":       "namespace-qualified name ",
		"$mx_ns_suf":       " is not supported",
		"$mx_pi":           "processing instruction outside the prolog",
		"$mx_dtd":          "DTD and entity declarations are rejected",
		"$mx_multiple":     "multiple root elements",
		"$mx_doc_limit":    "document exceeds element limit",
		"$mx_nest_limit":   "XML nesting limit exceeded",
		"$mx_no_root":      "no root element",
		"$mx_outer_text":   "character data outside root element",
		"$mx_not_utf8":     "XML is not valid UTF-8",
		"$mx_mixed":        "mixed content is not supported",
		"$mx_dup_attr":     "duplicate attribute ",
		"$mx_dup_key":      "duplicate map key",
		"$mx_unknown_attr": "unknown attribute ",
		"$mx_unknown_elem": "unknown element ",
		"$mx_elem_word":    "element ",
		"$mx_attr_word":    "attribute ",
		"$mx_coll_attr":    " collides with a child element",
		"$mx_coll_elem":    " collides with an attribute",
		"$mx_dup_elem":     "duplicate element ",
		"$mx_missing":      "missing required field ",
		"$mx_expected":     "expected ",
		"$mx_true":         "true",
		"$mx_false":        "false",
		"$mx_list_range":   "list index is out of range",
		"$mx_slash":        "/",
	}
	keys := make([]string, 0, len(literals))
	for k := range literals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	writeRanges := func(name string, ranges []uint16) {
		fmt.Fprintf(&b, "(global %s (ref $zhex_arr_i32)\n  (array.new_fixed $zhex_arr_i32 %d", name, len(ranges))
		for _, c := range ranges {
			fmt.Fprintf(&b, " (i32.const %d)", c)
		}
		b.WriteString("))\n")
	}
	b.WriteString("\n;; XML name characters as sorted [first, last] pairs\n")
	writeRanges("$zxml_name_start_ranges", xmlNameStartRanges[:])
	writeRanges("$zxml_name_ranges", xmlNameRanges[:])
	b.WriteString("\n;; xml message fragments (DESIGN-M4 2)\n")
	for _, k := range keys {
		b.WriteString(watStrFn(k, literals[k]))
	}
	return b.String()
}

// watM4XmlHelpers: cursor primitives over the code-point string (line
// counting is raw-\n and counts every consumed newline, entity-decoded
// ones never), encoding/xml's name grammar over the tables in
// watxmlnames.go, the prefix cut for the always-fatal namespace rule,
// character legality, hex rendering, and the type-name lookup over the
// names table.
const watM4XmlHelpers = `
(func $zxml_peek (param $s (ref $zhex_string)) (result i32)
  (if (i32.ge_u (global.get $zxml_i) (array.len (local.get $s)))
    (then (return (i32.const -1))))
  (array.get $zhex_string (local.get $s) (global.get $zxml_i)))

(func $zxml_peek_at (param $s (ref $zhex_string)) (param $k i32) (result i32)
  (if (i32.ge_u (i32.add (global.get $zxml_i) (local.get $k)) (array.len (local.get $s)))
    (then (return (i32.const -1))))
  (array.get $zhex_string (local.get $s) (i32.add (global.get $zxml_i) (local.get $k))))

(func $zxml_next (param $s (ref $zhex_string)) (result i32)
  (local $c i32)
  (local.set $c (call $zxml_peek (local.get $s)))
  (if (i32.eq (local.get $c) (i32.const -1))
    (then (return (i32.const -1))))
  (global.set $zxml_i (i32.add (global.get $zxml_i) (i32.const 1)))
  (if (i32.eq (local.get $c) (i32.const 10))
    (then (global.set $zxml_line (i32.add (global.get $zxml_line) (i32.const 1)))))
  (local.get $c))

(func $zxml_is_ws (param $c i32) (result i32)
  (i32.or (i32.or (i32.eq (local.get $c) (i32.const 32)) (i32.eq (local.get $c) (i32.const 9)))
          (i32.or (i32.eq (local.get $c) (i32.const 10)) (i32.eq (local.get $c) (i32.const 13)))))

(func $zxml_skip_ws (param $s (ref $zhex_string))
  (block $done
    (loop $ws
      (br_if $done (i32.eqz (call $zxml_is_ws (call $zxml_peek (local.get $s)))))
      (drop (call $zxml_next (local.get $s)))
      (br $ws))))

;; whether c falls in a sorted table of [first, last] pairs
(func $zxml_in_ranges (param $t (ref $zhex_arr_i32)) (param $c i32) (result i32)
  (local $lo i32) (local $hi i32) (local $mid i32) (local $at i32)
  (local.set $hi (i32.div_u (array.len (local.get $t)) (i32.const 2)))
  (block $done
    (loop $l
      (br_if $done (i32.ge_u (local.get $lo) (local.get $hi)))
      (local.set $mid (i32.div_u (i32.add (local.get $lo) (local.get $hi)) (i32.const 2)))
      (local.set $at (i32.mul (local.get $mid) (i32.const 2)))
      (if (i32.lt_u (local.get $c) (array.get $zhex_arr_i32 (local.get $t) (local.get $at)))
        (then (local.set $hi (local.get $mid)))
        (else
          (if (i32.gt_u (local.get $c) (array.get $zhex_arr_i32 (local.get $t) (i32.add (local.get $at) (i32.const 1))))
            (then (local.set $lo (i32.add (local.get $mid) (i32.const 1))))
            (else (return (i32.const 1))))))
      (br $l)))
  (i32.const 0))

;; the bytes a name is read from, as encoding/xml reads it: ASCII letters,
;; digits, _ : . - and anything outside ASCII, validated afterwards
(func $zxml_name_byte (param $c i32) (result i32)
  (if (i32.eq (local.get $c) (i32.const -1)) (then (return (i32.const 0))))
  (if (i32.ge_u (local.get $c) (i32.const 128)) (then (return (i32.const 1))))
  (i32.or
    (i32.or (i32.and (i32.ge_u (local.get $c) (i32.const 65)) (i32.le_u (local.get $c) (i32.const 90)))
            (i32.and (i32.ge_u (local.get $c) (i32.const 97)) (i32.le_u (local.get $c) (i32.const 122))))
    (i32.or (i32.and (i32.ge_u (local.get $c) (i32.const 48)) (i32.le_u (local.get $c) (i32.const 58)))
            (i32.or (i32.eq (local.get $c) (i32.const 95))
                    (i32.or (i32.eq (local.get $c) (i32.const 46)) (i32.eq (local.get $c) (i32.const 45)))))))

(func $zxml_is_name (param $s (ref $zhex_string)) (result i32)
  (local $i i32)
  (if (i32.eqz (array.len (local.get $s))) (then (return (i32.const 0))))
  (if (i32.eqz (call $zxml_in_ranges (global.get $zxml_name_start_ranges) (array.get $zhex_string (local.get $s) (i32.const 0))))
    (then (return (i32.const 0))))
  (local.set $i (i32.const 1))
  (block $done
    (loop $l
      (br_if $done (i32.ge_u (local.get $i) (array.len (local.get $s))))
      (if (i32.eqz (call $zxml_in_ranges (global.get $zxml_name_ranges) (array.get $zhex_string (local.get $s) (local.get $i))))
        (then (return (i32.const 0))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $l)))
  (i32.const 1))

;; read a name at the cursor into $zxml_name. 0: a name; 1: none here; 2:
;; the input ended; 3: not a valid XML name.
(func $zxml_read_name (param $s (ref $zhex_string)) (result i32)
  (local $b i32)
  (global.set $zxml_name (array.new_fixed $zhex_string 0))
  (if (i32.eq (call $zxml_peek (local.get $s)) (i32.const -1))
    (then (return (i32.const 2))))
  (if (i32.eqz (call $zxml_name_byte (call $zxml_peek (local.get $s))))
    (then (return (i32.const 1))))
  (local.set $b (global.get $zxml_i))
  (block $done
    (loop $sc
      (br_if $done (i32.eqz (call $zxml_name_byte (call $zxml_peek (local.get $s)))))
      (drop (call $zxml_next (local.get $s)))
      (br $sc)))
  (if (i32.eq (call $zxml_peek (local.get $s)) (i32.const -1))
    (then (return (i32.const 2))))
  (global.set $zxml_name (call $zhex_str_sub (local.get $s) (local.get $b) (global.get $zxml_i)))
  (if (i32.eqz (call $zxml_is_name (ref.as_non_null (global.get $zxml_name))))
    (then (return (i32.const 3))))
  (i32.const 0))

;; the index of the colon splitting a prefix from a local name, or -1: a
;; leading or trailing colon is part of the name
(func $zxml_cut (param $s (ref $zhex_string)) (result i32)
  (local $i i32) (local $n i32)
  (local.set $n (array.len (local.get $s)))
  (block $done
    (loop $l
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (if (i32.eq (array.get $zhex_string (local.get $s) (local.get $i)) (i32.const 58))
        (then
          (if (i32.or (i32.eqz (local.get $i)) (i32.eq (local.get $i) (i32.sub (local.get $n) (i32.const 1))))
            (then (return (i32.const -1))))
          (return (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $l)))
  (i32.const -1))

;; an element or attribute name, which holds one colon at most
(func $zxml_read_nsname (param $s (ref $zhex_string)) (result i32)
  (local $st i32) (local $i i32) (local $colons i32)
  (local.set $st (call $zxml_read_name (local.get $s)))
  (if (local.get $st) (then (return (local.get $st))))
  (block $done
    (loop $l
      (br_if $done (i32.ge_u (local.get $i) (array.len (ref.as_non_null (global.get $zxml_name)))))
      (if (i32.eq (array.get $zhex_string (ref.as_non_null (global.get $zxml_name)) (local.get $i)) (i32.const 58))
        (then (local.set $colons (i32.add (local.get $colons) (i32.const 1)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $l)))
  (i32.gt_u (local.get $colons) (i32.const 1)))

;; Go's isInCharacterRange: 9, 10, 13, 0x20-0xD7FF, 0xE000-0xFFFD, astral
(func $zxml_char_ok (param $c i32) (result i32)
  (i32.or (i32.or (i32.eq (local.get $c) (i32.const 9))
                  (i32.or (i32.eq (local.get $c) (i32.const 10)) (i32.eq (local.get $c) (i32.const 13))))
          (i32.or (i32.and (i32.ge_u (local.get $c) (i32.const 32)) (i32.le_u (local.get $c) (i32.const 55295)))
                  (i32.or (i32.and (i32.ge_u (local.get $c) (i32.const 57344)) (i32.le_u (local.get $c) (i32.const 65533)))
                          (i32.ge_u (local.get $c) (i32.const 65536))))))

(func $zxml_hex_digit (param $v i32) (result i32)
  (select (i32.add (local.get $v) (i32.const 55)) (i32.add (local.get $v) (i32.const 48)) (i32.gt_u (local.get $v) (i32.const 9))))

;; uppercase hex, zero-padded to at least four digits (Go %U)
(func $zxml_hex_min4 (param $c i32) (result (ref $zhex_string))
  (local $w i32)
  (local $r (ref null $zhex_string))
  (local $k i32)
  (local.set $w (i32.const 4))
  (if (i32.gt_u (local.get $c) (i32.const 65535))
    (then (local.set $w (i32.const 6))))
  (local.set $r (array.new_default $zhex_string (local.get $w)))
  (block $d
    (loop $l
      (br_if $d (i32.ge_u (local.get $k) (local.get $w)))
      (array.set $zhex_string (ref.as_non_null (local.get $r)) (local.get $k)
        (call $zxml_hex_digit
          (i32.and (i32.shr_u (local.get $c) (i32.mul (i32.sub (i32.sub (local.get $w) (local.get $k)) (i32.const 1)) (i32.const 4))) (i32.const 15))))
      (local.set $k (i32.add (local.get $k) (i32.const 1)))
      (br $l)))
  (ref.as_non_null (local.get $r)))

;; Code points grow geometrically; finish copies only the logical length.
(func $zxml_cp_push (param $v (ref null $zxml_cpvec)) (param $cp i32) (result (ref $zxml_cpvec))
  (local $items (ref $zhex_string))
  (local $fresh (ref $zhex_string))
  (local $n i32)
  (if (ref.is_null (local.get $v))
    (then
      (local.set $v (struct.new $zxml_cpvec
        (array.new_default $zhex_string (i32.const 4)) (i32.const 0)))))
  (local.set $items (struct.get $zxml_cpvec $items (ref.as_non_null (local.get $v))))
  (local.set $n (struct.get $zxml_cpvec $len (ref.as_non_null (local.get $v))))
  (if (i32.eq (local.get $n) (array.len (local.get $items)))
    (then
      (local.set $fresh (array.new_default $zhex_string (i32.mul (local.get $n) (i32.const 2))))
      (array.copy $zhex_string $zhex_string (local.get $fresh) (i32.const 0)
        (local.get $items) (i32.const 0) (local.get $n))
      (struct.set $zxml_cpvec $items (ref.as_non_null (local.get $v)) (local.get $fresh))
      (local.set $items (local.get $fresh))))
  (array.set $zhex_string (local.get $items) (local.get $n) (local.get $cp))
  (struct.set $zxml_cpvec $len (ref.as_non_null (local.get $v)) (i32.add (local.get $n) (i32.const 1)))
  (ref.as_non_null (local.get $v)))

(func $zxml_cps_str (param $v (ref null $zxml_cpvec)) (result (ref $zhex_string))
  (local $items (ref $zhex_string))
  (local $n i32)
  (local $r (ref $zhex_string))
  (if (ref.is_null (local.get $v))
    (then (return (array.new_fixed $zhex_string 0))))
  (local.set $items (struct.get $zxml_cpvec $items (ref.as_non_null (local.get $v))))
  (local.set $n (struct.get $zxml_cpvec $len (ref.as_non_null (local.get $v))))
  (if (i32.eq (local.get $n) (array.len (local.get $items)))
    (then (return (local.get $items))))
  (local.set $r (array.new_default $zhex_string (local.get $n)))
  (array.copy $zhex_string $zhex_string (local.get $r) (i32.const 0)
    (local.get $items) (i32.const 0) (local.get $n))
  (local.get $r))

;; a module string is invalid UTF-8 exactly when it holds a surrogate
(func $zxml_utf8_ok (param $s (ref $zhex_string)) (result i32)
  (local $n i32)
  (local $i i32)
  (local $c i32)
  (local.set $n (array.len (local.get $s)))
  (block $ok
    (loop $l
      (br_if $ok (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $c (array.get $zhex_string (local.get $s) (local.get $i)))
      (if (i32.and (i32.ge_u (local.get $c) (i32.const 55296)) (i32.le_u (local.get $c) (i32.const 57343)))
        (then (return (i32.const 0))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $l)))
  (i32.const 1))

;; $zxml_names holds [schema node, type name] pairs filled by the emitter's
;; schema builders; a miss is unreachable (every node registers when built)
`

// watM4XmlParse follows encoding/xml's decoder read by read, so a failure
// has its message and line (#413; internal/wasm's
// TestCompiledXMLMatchesTheInterpreter compares them), with the
// interpreter's own checks in its exact order: element-name prefix (or a
// default xmlns=, which Go resolves onto the element) -> multiple roots ->
// element count -> depth -> prefixed attributes. Entity decoding has Go's
// failure texts (a surrogate numeric reference decodes as U+FFFD). Every
// read advances the cursor, so parsing stays linear.
const watM4XmlParse = `
(func $zxml_syntax_err (param $detail (ref $zhex_string)) (result (ref $zhex_result))
  (call $zxml_syn (call $zhex_cat4 (call $mx_inv_pre)
      (call $zhex_int_to_string (i64.extend_i32_s (global.get $zxml_line)))
      (call $mx_colon) (local.get $detail)) (array.new_fixed $zhex_string 0)))

;; a failed name read, as a syntax error: missing is the message when no
;; name starts there
(func $zxml_name_err (param $st i32) (param $missing (ref $zhex_string)) (result (ref $zhex_result))
  (if (i32.eq (local.get $st) (i32.const 2))
    (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
  (if (i32.eq (local.get $st) (i32.const 3))
    (then (return (call $zxml_syntax_err
      (call $zhex_str_concat (call $mx_inv_name) (ref.as_non_null (global.get $zxml_name)))))))
  (call $zxml_syntax_err (local.get $missing)))

(func $zxml_run_fail (param $detail (ref $zhex_string)) (result (ref null $zhex_string))
  (global.set $zxml_err (call $zxml_syntax_err (local.get $detail)))
  (ref.null $zhex_string))

;; One run of character data, as encoding/xml's text reads it: up to the
;; next '<' (quote -1), up to the closing quote of an attribute value, or a
;; CDATA section up to ']]>'. Line ends become \n, entities decode outside
;; CDATA, and the characters are checked once the run is read. null means
;; the failure is in $zxml_err.
(func $zxml_run (param $s (ref $zhex_string)) (param $quote i32) (param $cdata i32) (result (ref null $zhex_string))
  (local $cps (ref null $zxml_cpvec))
  (local $text (ref null $zhex_string))
  (local $c i32)
  (local $r i32)
  (local $b0 i32)
  (local $b1 i32)
  (local $trim i32)
  (local $closed i32)
  (local $i i32)
  (local $n i32)
  (block $end
    (loop $l
      (local.set $c (call $zxml_next (local.get $s)))
      (if (i32.eq (local.get $c) (i32.const -1))
        (then
          (if (local.get $cdata)
            (then (return (call $zxml_run_fail (call $mx_cdata_eof)))))
          (br $end)))
      (if (i32.and (i32.lt_s (local.get $quote) (i32.const 0))
                   (i32.and (i32.and (i32.eq (local.get $b0) (i32.const 93)) (i32.eq (local.get $b1) (i32.const 93)))
                            (i32.eq (local.get $c) (i32.const 62))))
        (then
          (if (i32.eqz (local.get $cdata))
            (then (return (call $zxml_run_fail (call $mx_cdata_end)))))
          (local.set $trim (i32.const 2))
          (br $end)))
      (if (i32.and (i32.eq (local.get $c) (i32.const 60)) (i32.eqz (local.get $cdata)))
        (then
          (if (i32.ge_s (local.get $quote) (i32.const 0))
            (then (return (call $zxml_run_fail (call $mx_lt_quoted)))))
          (global.set $zxml_i (i32.sub (global.get $zxml_i) (i32.const 1)))
          (br $end)))
      (br_if $end (i32.eq (local.get $c) (local.get $quote)))
      (if (i32.and (i32.eq (local.get $c) (i32.const 38)) (i32.eqz (local.get $cdata)))
        (then
          (local.set $r (call $zxml_entity (local.get $s)))
          (if (i32.eq (local.get $r) (i32.const -2))
            (then (return (call $zxml_run_fail (call $mx_unexp_eof)))))
          (if (i32.eq (local.get $r) (i32.const -1))
            (then (return (call $zxml_run_fail
              (call $zhex_str_concat (call $mx_ent_pre_bare) (ref.as_non_null (global.get $zxml_ent)))))))
          (local.set $cps (call $zxml_cp_push (local.get $cps) (local.get $r)))
          (local.set $b0 (i32.const 0))
          (local.set $b1 (i32.const 0))
          (br $l)))
      (if (i32.eq (local.get $c) (i32.const 13))
        (then (local.set $cps (call $zxml_cp_push (local.get $cps) (i32.const 10))))
        (else
          (if (i32.eqz (i32.and (i32.eq (local.get $b1) (i32.const 13)) (i32.eq (local.get $c) (i32.const 10))))
            (then (local.set $cps (call $zxml_cp_push (local.get $cps) (local.get $c)))))))
      (local.set $b0 (local.get $b1))
      (local.set $b1 (local.get $c))
      (br $l)))
  (local.set $text (call $zxml_cps_str (local.get $cps)))
  (if (local.get $trim)
    (then (local.set $text (call $zhex_str_sub (ref.as_non_null (local.get $text)) (i32.const 0)
      (i32.sub (array.len (ref.as_non_null (local.get $text))) (local.get $trim))))))
  (local.set $n (array.len (ref.as_non_null (local.get $text))))
  (block $checked
    (loop $ck
      (br_if $checked (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $c (array.get $zhex_string (ref.as_non_null (local.get $text)) (local.get $i)))
      (if (i32.eqz (call $zxml_char_ok (local.get $c)))
        (then (return (call $zxml_run_fail
          (call $zhex_str_concat (call $mx_bad_cp) (call $zxml_hex_min4 (local.get $c)))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $ck)))
  (local.get $text))

;; whether s holds needle at i
(func $zxml_has_at (param $s (ref $zhex_string)) (param $i i32) (param $needle (ref $zhex_string)) (result i32)
  (local $k i32)
  (if (i32.gt_u (i32.add (local.get $i) (array.len (local.get $needle))) (array.len (local.get $s)))
    (then (return (i32.const 0))))
  (block $done
    (loop $l
      (br_if $done (i32.ge_u (local.get $k) (array.len (local.get $needle))))
      (if (i32.ne (array.get $zhex_string (local.get $s) (i32.add (local.get $i) (local.get $k)))
                  (array.get $zhex_string (local.get $needle) (local.get $k)))
        (then (return (i32.const 0))))
      (local.set $k (i32.add (local.get $k) (i32.const 1)))
      (br $l)))
  (i32.const 1))

;; encoding/xml's procInst: the quoted value after "param=" in an XML
;; declaration, or "" when there is none
(func $zxml_proc_param (param $s (ref $zhex_string)) (param $param (ref $zhex_string)) (result (ref $zhex_string))
  (local $i i32)
  (local $at i32)
  (local $j i32)
  (local $c i32)
  (local $sep i32)
  (local $n i32)
  (local.set $n (array.len (local.get $s)))
  (block $found
    (loop $find
      (br_if $found (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $at (local.get $i))
      (block $hit
        (loop $scan
          (br_if $hit (call $zxml_has_at (local.get $s) (local.get $at) (local.get $param)))
          (br_if $found (i32.ge_u (local.get $at) (local.get $n)))
          (local.set $at (i32.add (local.get $at) (i32.const 1)))
          (br $scan)))
      ;; the parameter must be followed by something
      (br_if $found (i32.ge_u (i32.add (local.get $at) (array.len (local.get $param))) (local.get $n)))
      (local.set $i (i32.add (i32.add (local.get $at) (array.len (local.get $param))) (i32.const 1)))
      (local.set $c (array.get $zhex_string (local.get $s) (i32.sub (local.get $i) (i32.const 1))))
      (if (i32.or (i32.eq (local.get $c) (i32.const 34)) (i32.eq (local.get $c) (i32.const 39)))
        (then
          (local.set $sep (local.get $c))
          (br $found)))
      (br $find)))
  (if (i32.eqz (local.get $sep))
    (then (return (array.new_fixed $zhex_string 0))))
  (local.set $j (local.get $i))
  (block $closed
    (loop $close
      (if (i32.ge_u (local.get $j) (local.get $n))
        (then (return (array.new_fixed $zhex_string 0))))
      (br_if $closed (i32.eq (array.get $zhex_string (local.get $s) (local.get $j)) (local.get $sep)))
      (local.set $j (i32.add (local.get $j) (i32.const 1)))
      (br $close)))
  (call $zhex_str_sub (local.get $s) (local.get $i) (local.get $j)))

;; "utf-8" in any ASCII case
(func $zxml_is_utf8 (param $s (ref $zhex_string)) (result i32)
  (local $i i32)
  (local $c i32)
  (if (i32.ne (array.len (local.get $s)) (i32.const 5)) (then (return (i32.const 0))))
  (block $done
    (loop $l
      (br_if $done (i32.ge_u (local.get $i) (i32.const 5)))
      (local.set $c (array.get $zhex_string (local.get $s) (local.get $i)))
      (if (i32.and (i32.ge_u (local.get $c) (i32.const 65)) (i32.le_u (local.get $c) (i32.const 90)))
        (then (local.set $c (i32.add (local.get $c) (i32.const 32)))))
      (if (i32.ne (local.get $c) (array.get $zhex_string (call $mx_utf8) (local.get $i)))
        (then (return (i32.const 0))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $l)))
  (i32.const 1))

;; a processing instruction, the cursor just past "<?"; null when it reads
(func $zxml_proc_inst (param $s (ref $zhex_string)) (result (ref null $zhex_result))
  (local $st i32)
  (local $b i32)
  (local $c i32)
  (local $b0 i32)
  (local $target (ref $zhex_string))
  (local $content (ref $zhex_string))
  (local $value (ref $zhex_string))
  (local.set $st (call $zxml_read_name (local.get $s)))
  (if (local.get $st)
    (then (return (call $zxml_name_err (local.get $st) (call $mx_exp_target)))))
  (local.set $target (ref.as_non_null (global.get $zxml_name)))
  (call $zxml_skip_ws (local.get $s))
  (local.set $b (global.get $zxml_i))
  (block $done
    (loop $l
      (local.set $c (call $zxml_next (local.get $s)))
      (if (i32.eq (local.get $c) (i32.const -1))
        (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
      (br_if $done (i32.and (i32.eq (local.get $b0) (i32.const 63)) (i32.eq (local.get $c) (i32.const 62))))
      (local.set $b0 (local.get $c))
      (br $l)))
  (if (i32.eqz (call $zhex_str_eq (local.get $target) (call $mx_target_xml)))
    (then (return (ref.null $zhex_result))))
  (local.set $content (call $zhex_str_sub (local.get $s) (local.get $b) (i32.sub (global.get $zxml_i) (i32.const 2))))
  (local.set $value (call $zxml_proc_param (local.get $content) (call $mx_version_eq)))
  (if (i32.and (i32.ne (array.len (local.get $value)) (i32.const 0))
               (i32.eqz (call $zhex_str_eq (local.get $value) (call $mx_version_1))))
    (then (return (call $zxml_syn (call $zhex_cat3 (call $mx_version_pre) (call $zhex_quote (local.get $value)) (call $mx_version_suf)) (array.new_fixed $zhex_string 0)))))
  (local.set $value (call $zxml_proc_param (local.get $content) (call $mx_encoding_eq)))
  (if (i32.and (i32.ne (array.len (local.get $value)) (i32.const 0))
               (i32.eqz (call $zxml_is_utf8 (local.get $value))))
    (then (return (call $zxml_syn (call $zhex_cat3 (call $mx_enc_pre) (call $zhex_quote (local.get $value)) (call $mx_enc_suf)) (array.new_fixed $zhex_string 0)))))
  (ref.null $zhex_result))

;; "<!--", the cursor just past "<!-"; null when it reads
(func $zxml_comment (param $s (ref $zhex_string)) (result (ref null $zhex_result))
  (local $c i32)
  (local $b0 i32)
  (local $b1 i32)
  (local.set $c (call $zxml_next (local.get $s)))
  (if (i32.eq (local.get $c) (i32.const -1))
    (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
  (if (i32.ne (local.get $c) (i32.const 45))
    (then (return (call $zxml_syntax_err (call $mx_bad_comment)))))
  (loop $l
    (local.set $c (call $zxml_next (local.get $s)))
    (if (i32.eq (local.get $c) (i32.const -1))
      (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
    (if (i32.and (i32.eq (local.get $b0) (i32.const 45)) (i32.eq (local.get $b1) (i32.const 45)))
      (then
        (if (i32.ne (local.get $c) (i32.const 62))
          (then (return (call $zxml_syntax_err (call $mx_dashes)))))
        (return (ref.null $zhex_result))))
    (local.set $b0 (local.get $b1))
    (local.set $b1 (local.get $c))
    (br $l))
  (unreachable))

;; "<!DOCTYPE ...>" and the like, the cursor just past its first character:
;; read to the matching '>', counting nested brackets outside quotes and
;; skipping comments, only to report an unterminated one as Go does
(func $zxml_directive (param $s (ref $zhex_string)) (result (ref $zhex_result))
  (local $c i32)
  (local $q i32)
  (local $depth i32)
  (local $k i32)
  (local $b0 i32)
  (local $b1 i32)
  (block $done
    (loop $l
      (local.set $c (call $zxml_next (local.get $s)))
      (if (i32.eq (local.get $c) (i32.const -1))
        (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
      (br_if $done (i32.and (i32.eqz (local.get $q))
        (i32.and (i32.eq (local.get $c) (i32.const 62)) (i32.eqz (local.get $depth)))))
      (block $handled
        (loop $handle
          (if (local.get $q)
            (then
              (if (i32.eq (local.get $c) (local.get $q)) (then (local.set $q (i32.const 0))))
              (br $handled)))
          (if (i32.or (i32.eq (local.get $c) (i32.const 34)) (i32.eq (local.get $c) (i32.const 39)))
            (then
              (local.set $q (local.get $c))
              (br $handled)))
          (if (i32.eq (local.get $c) (i32.const 62))
            (then
              (local.set $depth (i32.sub (local.get $depth) (i32.const 1)))
              (br $handled)))
          (br_if $handled (i32.ne (local.get $c) (i32.const 60)))
          ;; '<': a comment, or one level deeper
          (local.set $k (i32.const 0))
          (loop $open
            (local.set $c (call $zxml_next (local.get $s)))
            (if (i32.eq (local.get $c) (i32.const -1))
              (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
            (if (i32.ne (local.get $c) (select (i32.const 33) (i32.const 45) (i32.eqz (local.get $k))))
              (then
                (local.set $depth (i32.add (local.get $depth) (i32.const 1)))
                (br $handle)))
            (local.set $k (i32.add (local.get $k) (i32.const 1)))
            (br_if $open (i32.lt_u (local.get $k) (i32.const 3))))
          (local.set $b0 (i32.const 0))
          (local.set $b1 (i32.const 0))
          (loop $comment
            (local.set $c (call $zxml_next (local.get $s)))
            (if (i32.eq (local.get $c) (i32.const -1))
              (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
            (br_if $handled (i32.and (i32.eq (local.get $c) (i32.const 62))
              (i32.and (i32.eq (local.get $b0) (i32.const 45)) (i32.eq (local.get $b1) (i32.const 45)))))
            (local.set $b0 (local.get $b1))
            (local.set $b1 (local.get $c))
            (br $comment))))
      (br $l)))
  (call $zxml_syn (call $mx_dtd) (array.new_fixed $zhex_string 0)))

;; decode one entity; the cursor sits just past '&', at start. Result >= 0
;; is the code point; -1 an invalid entity, its text left in $zxml_ent; -2
;; the input ended inside it. The character it names is checked with the
;; rest of its text run.
(func $zxml_entity (param $s (ref $zhex_string)) (result i32)
  (local $amp i32)
  (local $b i32)
  (local $c i32)
  (local $base i64)
  (local $v i64)
  (local $digs i32)
  (local $d i32)
  (local $r i32)
  (local.set $r (i32.const -1))
  (local.set $amp (i32.sub (global.get $zxml_i) (i32.const 1)))
  (local.set $c (call $zxml_peek (local.get $s)))
  (if (i32.eq (local.get $c) (i32.const -1)) (then (return (i32.const -2))))
  (block $decided
    (if (i32.eq (local.get $c) (i32.const 35))
      (then
        (drop (call $zxml_next (local.get $s)))
        (local.set $base (i64.const 10))
        (if (i32.eq (call $zxml_peek (local.get $s)) (i32.const 120))
          (then
            (drop (call $zxml_next (local.get $s)))
            (local.set $base (i64.const 16))))
        (block $digits
          (loop $dl
            (local.set $c (call $zxml_peek (local.get $s)))
            (if (i32.eq (local.get $c) (i32.const -1)) (then (return (i32.const -2))))
            (local.set $d (i32.const -1))
            (if (i32.and (i32.ge_u (local.get $c) (i32.const 48)) (i32.le_u (local.get $c) (i32.const 57)))
              (then (local.set $d (i32.sub (local.get $c) (i32.const 48)))))
            (if (i64.eq (local.get $base) (i64.const 16))
              (then
                (if (i32.and (i32.ge_u (i32.or (local.get $c) (i32.const 32)) (i32.const 97))
                             (i32.le_u (i32.or (local.get $c) (i32.const 32)) (i32.const 102)))
                  (then (local.set $d (i32.sub (i32.or (local.get $c) (i32.const 32)) (i32.const 87)))))))
            (br_if $digits (i32.lt_s (local.get $d) (i32.const 0)))
            (drop (call $zxml_next (local.get $s)))
            (local.set $digs (i32.const 1))
            ;; past the last code point the value stays out of range
            (if (i64.le_u (local.get $v) (i64.const 1114111))
              (then (local.set $v (i64.add (i64.mul (local.get $v) (local.get $base)) (i64.extend_i32_u (local.get $d))))))
            (br $dl)))
        (br_if $decided (i32.ne (local.get $c) (i32.const 59)))
        (drop (call $zxml_next (local.get $s)))
        (br_if $decided (i32.eqz (local.get $digs)))
        (br_if $decided (i64.gt_u (local.get $v) (i64.const 1114111)))
        (local.set $r (i32.wrap_i64 (local.get $v)))
        (if (i32.and (i32.ge_u (local.get $r) (i32.const 55296)) (i32.le_u (local.get $r) (i32.const 57343)))
          (then (local.set $r (i32.const 65533))))
        (return (local.get $r))))
    (local.set $b (global.get $zxml_i))
    (if (call $zxml_name_byte (local.get $c))
      (then
        (block $named
          (loop $nl
            (br_if $named (i32.eqz (call $zxml_name_byte (call $zxml_peek (local.get $s)))))
            (drop (call $zxml_next (local.get $s)))
            (br $nl)))))
    (local.set $c (call $zxml_peek (local.get $s)))
    (if (i32.eq (local.get $c) (i32.const -1)) (then (return (i32.const -2))))
    (br_if $decided (i32.ne (local.get $c) (i32.const 59)))
    (global.set $zxml_ent (call $zhex_str_sub (local.get $s) (local.get $b) (global.get $zxml_i)))
    (drop (call $zxml_next (local.get $s)))
    (if (call $zhex_str_eq (ref.as_non_null (global.get $zxml_ent)) (call $zxml_lit_lt))
      (then (return (i32.const 60))))
    (if (call $zhex_str_eq (ref.as_non_null (global.get $zxml_ent)) (call $zxml_lit_gt))
      (then (return (i32.const 62))))
    (if (call $zhex_str_eq (ref.as_non_null (global.get $zxml_ent)) (call $zxml_lit_amp))
      (then (return (i32.const 38))))
    (if (call $zhex_str_eq (ref.as_non_null (global.get $zxml_ent)) (call $zxml_lit_apos))
      (then (return (i32.const 39))))
    (if (call $zhex_str_eq (ref.as_non_null (global.get $zxml_ent)) (call $zxml_lit_quot))
      (then (return (i32.const 34)))))
  (global.set $zxml_ent (call $zhex_str_sub (local.get $s) (local.get $amp) (global.get $zxml_i)))
  (if (i32.ne (array.get $zhex_string (local.get $s) (i32.sub (global.get $zxml_i) (i32.const 1))) (i32.const 59))
    (then (global.set $zxml_ent (call $zhex_str_concat (ref.as_non_null (global.get $zxml_ent)) (call $mx_nosemi)))))
  (i32.const -1))

(func $zxml_lit_lt (result (ref $zhex_string)) (array.new_fixed $zhex_string 2 (i32.const 108) (i32.const 116)))
(func $zxml_lit_gt (result (ref $zhex_string)) (array.new_fixed $zhex_string 2 (i32.const 103) (i32.const 116)))
(func $zxml_lit_amp (result (ref $zhex_string)) (array.new_fixed $zhex_string 3 (i32.const 97) (i32.const 109) (i32.const 112)))
(func $zxml_lit_apos (result (ref $zhex_string)) (array.new_fixed $zhex_string 4 (i32.const 97) (i32.const 112) (i32.const 111) (i32.const 115)))
(func $zxml_lit_quot (result (ref $zhex_string)) (array.new_fixed $zhex_string 4 (i32.const 113) (i32.const 117) (i32.const 111) (i32.const 116)))

;; "/" + join(names, "/") — the interpreter xmlStackPath; empty stack is "/"
(func $zxml_stack_path (param $stack (ref null $zhex_arr_ref)) (param $depth i32) (result (ref $zhex_string))
  (local $r (ref null $zhex_string))
  (local $i i32)
  (local.set $r (array.new_fixed $zhex_string 1 (i32.const 47)))
  (block $done
    (loop $l
      (br_if $done (i32.ge_u (local.get $i) (local.get $depth)))
      (if (i32.gt_u (local.get $i) (i32.const 0))
        (then (local.set $r (call $zhex_str_concat (ref.as_non_null (local.get $r)) (call $mx_slash)))))
      (local.set $r (call $zhex_str_concat (ref.as_non_null (local.get $r))
        (struct.get $zxml_elem $name
          (ref.cast (ref $zxml_elem) (array.get $zhex_arr_ref (ref.as_non_null (local.get $stack)) (local.get $i))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $l)))
  (ref.as_non_null (local.get $r)))

(func $zxml_field_path (param $path (ref $zhex_string)) (param $name (ref $zhex_string)) (result (ref $zhex_string))
  (call $zhex_str_concat (local.get $path) (call $zhex_str_concat (call $mx_slash) (local.get $name))))

(func $zxml_path_index (param $path (ref $zhex_string)) (param $i i32) (result (ref $zhex_string))
  (call $zhex_str_concat (local.get $path)
    (call $zhex_str_concat (call $mx_slash) (call $zhex_int_to_string (i64.extend_i32_u (local.get $i))))))

(func $zxml_ns_fail (param $local (ref $zhex_string)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (call $zxml_field_err (call $zhex_cat3 (call $mx_ns_mid) (call $zhex_quote (local.get $local)) (call $mx_ns_suf)) (local.get $path) (call $ev_prefixed)))

(func $zxml_attr_name (param $a (ref null eq)) (result (ref $zhex_string))
  (struct.get $zxml_attr $name (ref.cast (ref $zxml_attr) (local.get $a))))

(func $zxml_attr_value (param $a (ref null eq)) (result (ref $zhex_string))
  (struct.get $zxml_attr $value (ref.cast (ref $zxml_attr) (local.get $a))))

(func $zxml_child (param $arr (ref $zhex_arr_ref)) (param $i i32) (result (ref $zxml_elem))
  (ref.cast (ref $zxml_elem) (array.get $zhex_arr_ref (local.get $arr) (local.get $i))))

(func $zxml_text (param $e (ref $zxml_elem)) (result (ref $zhex_string))
  (ref.as_non_null (struct.get $zxml_elem $text (local.get $e))))

;; Build text and children in vectors, then finalize once at close.
(func $zxml_add_text (param $e (ref $zxml_elem)) (param $chunk (ref $zhex_string))
  (struct.set $zxml_elem $text_chunks (local.get $e)
    (call $zjson_vec_push (struct.get $zxml_elem $text_chunks (local.get $e)) (local.get $chunk))))

(func $zxml_finish (param $e (ref $zxml_elem))
  (local $chunks (ref null $zhex_refvec))
  (local.set $chunks (struct.get $zxml_elem $text_chunks (local.get $e)))
  (if (i32.eqz (ref.is_null (local.get $chunks)))
    (then
      (struct.set $zxml_elem $text (local.get $e) (call $zjson_sb_str (ref.as_non_null (local.get $chunks))))
      (struct.set $zxml_elem $text_chunks (local.get $e) (ref.null $zhex_refvec))))
  (if (i32.eqz (ref.is_null (struct.get $zxml_elem $child_items (local.get $e))))
    (then
      (struct.set $zxml_elem $children (local.get $e)
        (call $zjson_vec_arr (struct.get $zxml_elem $child_items (local.get $e))))
      (struct.set $zxml_elem $child_items (local.get $e) (ref.null $zhex_refvec)))))

(func $zxml_parse (param $s (ref $zhex_string)) (result (ref $zhex_result))
  (local $n i32)
  (local $c i32)
  (local $root (ref null eq))
  (local $seen i32)
  (local $count i32)
  (local $stack (ref null $zhex_arr_ref))
  (local $depth i32)
  (local $name (ref null $zhex_string))
  (local $clo (ref null $zhex_string))
  (local $loc (ref null $zhex_string))
  (local $attrs (ref null $zhex_arr_ref))
  (local $attr_items (ref null $zhex_refvec))
  (local $an (ref null $zhex_string))
  (local $sc i32)
  (local $top (ref $zxml_elem))
  (local $elm (ref $zxml_elem))
  (local $run (ref null $zhex_string))
  (local $fail (ref null $zhex_result))
  (local $st i32)
  (local $j i32)
  (local $k i32)
  (local $q i32)
  (local $cut i32)
  (local $ac i32)
  (local $seen_attrs (ref null $zhex_map_str_i32))
  ;; The nesting limit bounds the stack, so push/pop only change its slots.
  (local.set $stack (array.new_default $zhex_arr_ref (i32.const 256)))
  (global.set $zxml_i (i32.const 0))
  (global.set $zxml_line (i32.const 1))
  (local.set $n (array.len (local.get $s)))
  (block $eof
    (loop $main
      (br_if $eof (i32.ge_u (global.get $zxml_i) (local.get $n)))
      ;; ---- one text run until '<' ----
      (if (i32.ne (call $zxml_peek (local.get $s)) (i32.const 60))
        (then
          (local.set $run (call $zxml_run (local.get $s) (i32.const -1) (i32.const 0)))
          (if (ref.is_null (local.get $run))
            (then (return (ref.as_non_null (global.get $zxml_err)))))
          (if (i32.gt_u (local.get $depth) (i32.const 0))
            (then
              (if (i32.ne (array.len (ref.as_non_null (local.get $run))) (i32.const 0))
                (then
                  (local.set $top (call $zxml_child (ref.as_non_null (local.get $stack)) (i32.sub (local.get $depth) (i32.const 1))))
                  (call $zxml_add_text (local.get $top) (ref.as_non_null (local.get $run))))))
            (else
              (if (i32.ne (array.len (call $zhex_text_trim (ref.as_non_null (local.get $run)))) (i32.const 0))
                (then (return (call $zxml_syn (call $mx_outer_text) (array.new_fixed $zhex_string 0)))))))
          (br $main)))
      (drop (call $zxml_next (local.get $s)))
      (local.set $c (call $zxml_peek (local.get $s)))
      (if (i32.eq (local.get $c) (i32.const -1))
        (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
      ;; ---- close tag ----
      (if (i32.eq (local.get $c) (i32.const 47))
        (then
          (drop (call $zxml_next (local.get $s)))
          (local.set $st (call $zxml_read_nsname (local.get $s)))
          (if (local.get $st)
            (then (return (call $zxml_name_err (local.get $st) (call $mx_exp_name_sl)))))
          (local.set $clo (global.get $zxml_name))
          (local.set $loc (local.get $clo))
          (local.set $cut (call $zxml_cut (ref.as_non_null (local.get $clo))))
          (if (i32.ge_s (local.get $cut) (i32.const 0))
            (then (local.set $loc (call $zhex_str_sub (ref.as_non_null (local.get $clo))
              (i32.add (local.get $cut) (i32.const 1)) (array.len (ref.as_non_null (local.get $clo)))))))
          (call $zxml_skip_ws (local.get $s))
          (local.set $c (call $zxml_next (local.get $s)))
          (if (i32.eq (local.get $c) (i32.const -1))
            (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
          (if (i32.ne (local.get $c) (i32.const 62))
            (then (return (call $zxml_syntax_err
              (call $zhex_cat3 (call $mx_between) (ref.as_non_null (local.get $loc)) (call $mx_and_gt))))))
          (if (i32.eqz (local.get $depth))
            (then (return (call $zxml_syntax_err
              (call $zhex_cat3 (call $mx_unexp_end) (ref.as_non_null (local.get $loc)) (call $mx_gt))))))
          (local.set $top (call $zxml_child (ref.as_non_null (local.get $stack)) (i32.sub (local.get $depth) (i32.const 1))))
          (if (i32.eqz (call $zhex_str_eq (struct.get $zxml_elem $name (local.get $top)) (ref.as_non_null (local.get $loc))))
            (then (return (call $zxml_syntax_err
              (call $zhex_cat5 (call $mx_elem_pre) (struct.get $zxml_elem $name (local.get $top)) (call $mx_closed_by) (ref.as_non_null (local.get $loc)) (call $mx_gt))))))
          (if (i32.ge_s (local.get $cut) (i32.const 0))
            (then (return (call $zxml_syntax_err
              (call $zhex_str_concat
                (call $zhex_cat5 (call $mx_elem_pre) (struct.get $zxml_elem $name (local.get $top)) (call $mx_in_space) (call $mx_closed_by_sp) (ref.as_non_null (local.get $loc)))
                (call $zhex_str_concat (call $mx_end_in_space)
                  (call $zhex_str_sub (ref.as_non_null (local.get $clo)) (i32.const 0) (local.get $cut))))))))
          (local.set $depth (i32.sub (local.get $depth) (i32.const 1)))
          (call $zxml_finish (local.get $top))
          (array.set $zhex_arr_ref (ref.as_non_null (local.get $stack)) (local.get $depth) (ref.null eq))
          (br $main)))
      ;; ---- ProcInst ----
      (if (i32.eq (local.get $c) (i32.const 63))
        (then
          (drop (call $zxml_next (local.get $s)))
          (local.set $fail (call $zxml_proc_inst (local.get $s)))
          (if (i32.eqz (ref.is_null (local.get $fail)))
            (then (return (ref.as_non_null (local.get $fail)))))
          (if (i32.or (i32.gt_u (local.get $depth) (i32.const 0)) (local.get $seen))
            (then (return (call $zxml_syn (call $mx_pi) (array.new_fixed $zhex_string 0)))))
          (br $main)))
      ;; ---- comment / CDATA / directive ----
      (if (i32.eq (local.get $c) (i32.const 33))
        (then
          (drop (call $zxml_next (local.get $s)))
          (local.set $c (call $zxml_next (local.get $s)))
          (if (i32.eq (local.get $c) (i32.const -1))
            (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
          (if (i32.eq (local.get $c) (i32.const 45))
            (then
              (local.set $fail (call $zxml_comment (local.get $s)))
              (if (i32.eqz (ref.is_null (local.get $fail)))
                (then (return (ref.as_non_null (local.get $fail)))))
              (br $main)))
          (if (i32.eq (local.get $c) (i32.const 91))
            (then
              (local.set $k (i32.const 0))
              (loop $open
                (local.set $c (call $zxml_next (local.get $s)))
                (if (i32.eq (local.get $c) (i32.const -1))
                  (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
                (if (i32.ne (local.get $c) (array.get $zhex_string (call $mx_cdata_open) (local.get $k)))
                  (then (return (call $zxml_syntax_err (call $mx_inv_cdata)))))
                (local.set $k (i32.add (local.get $k) (i32.const 1)))
                (br_if $open (i32.lt_u (local.get $k) (i32.const 6))))
              (local.set $run (call $zxml_run (local.get $s) (i32.const -1) (i32.const 1)))
              (if (ref.is_null (local.get $run))
                (then (return (ref.as_non_null (global.get $zxml_err)))))
              (if (i32.gt_u (local.get $depth) (i32.const 0))
                (then
                  (if (i32.ne (array.len (ref.as_non_null (local.get $run))) (i32.const 0))
                    (then
                      (local.set $top (call $zxml_child (ref.as_non_null (local.get $stack)) (i32.sub (local.get $depth) (i32.const 1))))
                      (call $zxml_add_text (local.get $top) (ref.as_non_null (local.get $run))))))
                (else
                  (if (i32.ne (array.len (call $zhex_text_trim (ref.as_non_null (local.get $run)))) (i32.const 0))
                    (then (return (call $zxml_syn (call $mx_outer_text) (array.new_fixed $zhex_string 0)))))))
              (br $main)))
          (return (call $zxml_directive (local.get $s)))))
      ;; ---- start tag ----
      (local.set $st (call $zxml_read_nsname (local.get $s)))
      (if (local.get $st)
        (then (return (call $zxml_name_err (local.get $st) (call $mx_exp_name)))))
      (local.set $name (global.get $zxml_name))
      (local.set $attr_items (ref.null $zhex_refvec))
      (local.set $sc (i32.const 0))
      (block $attdone
        (loop $al
          (call $zxml_skip_ws (local.get $s))
          (local.set $c (call $zxml_peek (local.get $s)))
          (if (i32.eq (local.get $c) (i32.const -1))
            (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
          (if (i32.eq (local.get $c) (i32.const 62))
            (then
              (drop (call $zxml_next (local.get $s)))
              (br $attdone)))
          (if (i32.eq (local.get $c) (i32.const 47))
            (then
              (drop (call $zxml_next (local.get $s)))
              (local.set $c (call $zxml_next (local.get $s)))
              (if (i32.eq (local.get $c) (i32.const -1))
                (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
              (if (i32.ne (local.get $c) (i32.const 62))
                (then (return (call $zxml_syntax_err (call $mx_exp_sl_gt)))))
              (local.set $sc (i32.const 1))
              (br $attdone)))
          (local.set $st (call $zxml_read_nsname (local.get $s)))
          (if (local.get $st)
            (then (return (call $zxml_name_err (local.get $st) (call $mx_exp_attr)))))
          (local.set $an (global.get $zxml_name))
          (call $zxml_skip_ws (local.get $s))
          (local.set $c (call $zxml_next (local.get $s)))
          (if (i32.eq (local.get $c) (i32.const -1))
            (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
          (if (i32.ne (local.get $c) (i32.const 61))
            (then (return (call $zxml_syntax_err (call $mx_attr_no_eq)))))
          (call $zxml_skip_ws (local.get $s))
          (local.set $q (call $zxml_next (local.get $s)))
          (if (i32.eq (local.get $q) (i32.const -1))
            (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
          (if (i32.and (i32.ne (local.get $q) (i32.const 34)) (i32.ne (local.get $q) (i32.const 39)))
            (then (return (call $zxml_syntax_err (call $mx_attr_unq)))))
          (local.set $run (call $zxml_run (local.get $s) (local.get $q) (i32.const 0)))
          (if (ref.is_null (local.get $run))
            (then (return (ref.as_non_null (global.get $zxml_err)))))
          (local.set $attr_items (call $zjson_vec_push (local.get $attr_items)
            (struct.new $zxml_attr (ref.as_non_null (local.get $an)) (ref.as_non_null (local.get $run)))))
          (br $al)))
      (local.set $attrs (ref.null $zhex_arr_ref))
      (if (i32.eqz (ref.is_null (local.get $attr_items)))
        (then (local.set $attrs (call $zjson_vec_arr (local.get $attr_items)))))
      (local.set $ac (i32.const 0))
      (if (i32.eqz (ref.is_null (local.get $attrs)))
        (then (local.set $ac (array.len (ref.as_non_null (local.get $attrs))))))
      ;; 1. element namespace: a prefixed name, or a last xmlns= that is not
      ;;    empty (which Go resolves onto the element) — path excludes it
      (local.set $cut (call $zxml_cut (ref.as_non_null (local.get $name))))
      (if (i32.ge_s (local.get $cut) (i32.const 0))
        (then (return (call $zxml_ns_fail
          (call $zhex_str_sub (ref.as_non_null (local.get $name)) (i32.add (local.get $cut) (i32.const 1)) (array.len (ref.as_non_null (local.get $name))))
          (call $zxml_stack_path (local.get $stack) (local.get $depth))))))
      (local.set $k (i32.const 0))
      (local.set $j (i32.const 0))
      (block $xd
        (loop $xl
          (br_if $xd (i32.ge_u (local.get $j) (local.get $ac)))
          (if (call $zhex_str_eq (call $zxml_attr_name (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $j))) (call $zxml_lit_xmlns))
            (then (local.set $k (array.len (call $zxml_attr_value (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $j)))))))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br $xl)))
      (if (i32.and (i32.ne (local.get $k) (i32.const 0))
                   (i32.eqz (call $zhex_str_eq (ref.as_non_null (local.get $name)) (call $zxml_lit_xmlns))))
        (then (return (call $zxml_ns_fail (ref.as_non_null (local.get $name))
          (call $zxml_stack_path (local.get $stack) (local.get $depth))))))
      ;; 2. multiple roots  3. element count  4. nesting depth
      (if (i32.and (local.get $seen) (i32.eqz (local.get $depth)))
        (then (return (call $zxml_syn (call $mx_multiple) (call $zxml_stack_path (local.get $stack) (local.get $depth))))))
      (local.set $count (i32.add (local.get $count) (i32.const 1)))
      (if (i32.gt_u (local.get $count) (i32.const 1000000))
        (then (return (call $zxml_range (call $mx_doc_limit) (call $zxml_stack_path (local.get $stack) (local.get $depth)) (call $ev_element_limit) (ref.null $zhex_string) (ref.null $zhex_string)))))
      (if (i32.ge_u (local.get $depth) (i32.const 256))
        (then (return (call $zxml_depth (call $mx_nest_limit) (call $zxml_stack_path (local.get $stack) (local.get $depth))))))
      ;; 5. prefixed and duplicate attributes, left to right
      (local.set $seen_attrs (ref.null $zhex_map_str_i32))
      (if (i32.gt_u (local.get $ac) (i32.const 16))
        (then (local.set $seen_attrs (call $zhex_map_new_str_i32))))
      (local.set $j (i32.const 0))
      (block $yd
        (loop $yl
          (br_if $yd (i32.ge_u (local.get $j) (local.get $ac)))
          (local.set $an (call $zxml_attr_name (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $j))))
          (local.set $cut (call $zxml_cut (ref.as_non_null (local.get $an))))
          (if (i32.ge_s (local.get $cut) (i32.const 0))
            (then
              (local.set $loc (call $zhex_str_sub (ref.as_non_null (local.get $an)) (i32.add (local.get $cut) (i32.const 1)) (array.len (ref.as_non_null (local.get $an)))))
              (return (call $zxml_ns_fail (ref.as_non_null (local.get $loc))
                (call $zxml_field_path (call $zxml_stack_path (local.get $stack) (local.get $depth)) (ref.as_non_null (local.get $loc)))))))
          (if (ref.is_null (local.get $seen_attrs))
            (then
              (local.set $k (i32.const 0))
              (block $dd
                (loop $dl
                  (br_if $dd (i32.ge_u (local.get $k) (local.get $j)))
                  (if (call $zhex_str_eq (ref.as_non_null (local.get $an))
                        (call $zxml_attr_name (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $k))))
                    (then (return (call $zxml_syn
                      (call $zhex_str_concat (call $mx_dup_attr) (call $zhex_quote (ref.as_non_null (local.get $an))))
                      (array.new_fixed $zhex_string 0)))))
                  (local.set $k (i32.add (local.get $k) (i32.const 1)))
                  (br $dl))))
            (else
              (if (call $zhex_map_contains_str_i32 (ref.as_non_null (local.get $seen_attrs)) (ref.as_non_null (local.get $an)))
                (then (return (call $zxml_syn
                  (call $zhex_str_concat (call $mx_dup_attr) (call $zhex_quote (ref.as_non_null (local.get $an))))
                  (array.new_fixed $zhex_string 0)))))
              (drop (call $zhex_map_put_str_i32 (ref.as_non_null (local.get $seen_attrs)) (ref.as_non_null (local.get $an)) (i32.const 1)))))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br $yl)))
      (local.set $elm (struct.new $zxml_elem (ref.as_non_null (local.get $name))
        (local.get $attrs)
        (array.new_fixed $zhex_string 0)
        (array.new_fixed $zhex_arr_ref 0)
        (ref.null $zhex_refvec) (ref.null $zhex_refvec)))
      (if (i32.eqz (local.get $depth))
        (then
          (local.set $root (local.get $elm))
          (local.set $seen (i32.const 1)))
        (else
          (local.set $top (call $zxml_child (ref.as_non_null (local.get $stack)) (i32.sub (local.get $depth) (i32.const 1))))
          (struct.set $zxml_elem $child_items (local.get $top)
            (call $zjson_vec_push (struct.get $zxml_elem $child_items (local.get $top)) (local.get $elm)))))
      (if (i32.eqz (local.get $sc))
        (then
          (array.set $zhex_arr_ref (ref.as_non_null (local.get $stack)) (local.get $depth) (local.get $elm))
          (local.set $depth (i32.add (local.get $depth) (i32.const 1)))))
      (br $main)))
  (if (i32.gt_u (local.get $depth) (i32.const 0))
    (then (return (call $zxml_syntax_err (call $mx_unexp_eof)))))
  (if (i32.eqz (local.get $seen))
    (then (return (call $zxml_syn (call $mx_no_root) (array.new_fixed $zhex_string 0)))))
  (struct.new $zhex_result (i32.const 0) (ref.as_non_null (local.get $root))))

(func $zxml_lit_xmlns (result (ref $zhex_string)) (array.new_fixed $zhex_string 5 (i32.const 120) (i32.const 109) (i32.const 108) (i32.const 110) (i32.const 115)))
`

// watM4XmlDecode: the schema-directed decode (§2b) over the M3 json schema
// machinery — the linear ref.eq clone memo for aliasing-preserving default
// fills, the make/get record thunks, and $zjson_fail's envelope. Option
// values wrap per the inner element's repr (Int keeps its $zhex_some_i64
// payload as the Option repr, Bool re-boxes as i31, refs wrap some_ref) —
// the interpreter's uniform choice value, not the M3 json prelude's
// always-some_ref shortcut.
const watM4XmlDecode = `
;; exactXMLInt with ParseInt's split: all-digit overflow is a range failure,
;; any non-digit or empty digit run a type failure
(func $zxml_exact_int (param $t (ref $zhex_string)) (result i32)
  (local $n i32)
  (local $i i32)
  (local $neg i32)
  (local $d i32)
  (local $acc i64)
  (local $ovf i32)
  (local $start i32)
  (local.set $t (call $zhex_text_trim (local.get $t)))
  (local.set $n (array.len (local.get $t)))
  (if (i32.gt_u (local.get $n) (i32.const 0))
    (then
      ;; nested tests: the leading char read must not run on empty text
      ;; (wasm's i32.and does not short-circuit)
      (if (i32.or (i32.eq (array.get $zhex_string (local.get $t) (i32.const 0)) (i32.const 45))
                  (i32.eq (array.get $zhex_string (local.get $t) (i32.const 0)) (i32.const 43)))
        (then
          (local.set $neg (i32.eq (array.get $zhex_string (local.get $t) (i32.const 0)) (i32.const 45)))
          (local.set $i (i32.const 1))))))
  (local.set $start (local.get $i))
  (block $digits
    (loop $dl
      (br_if $digits (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $d (i32.sub (array.get $zhex_string (local.get $t) (local.get $i)) (i32.const 48)))
      (if (i32.or (i32.lt_s (local.get $d) (i32.const 0)) (i32.gt_s (local.get $d) (i32.const 9)))
        (then (return (i32.const 2))))
      ;; the to-int overflow steps, latched: once ovf is set, skip them all
      (if (i32.eqz (local.get $ovf))
        (then
          (if (i64.lt_s (local.get $acc) (i64.const -922337203685477580))
            (then (local.set $ovf (i32.const 1))))))
      (if (i32.eqz (local.get $ovf))
        (then (local.set $acc (i64.mul (local.get $acc) (i64.const 10)))))
      (if (i32.eqz (local.get $ovf))
        (then
          (if (i64.lt_s (local.get $acc) (i64.add (i64.const -9223372036854775808) (i64.extend_i32_u (local.get $d))))
            (then (local.set $ovf (i32.const 1))))))
      (if (i32.eqz (local.get $ovf))
        (then (local.set $acc (i64.sub (local.get $acc) (i64.extend_i32_u (local.get $d))))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $dl)))
  (if (i32.eq (local.get $i) (local.get $start))
    (then (return (i32.const 2))))
  (if (local.get $ovf)
    (then (return (i32.const 1))))
  (if (i32.and (i32.eqz (local.get $neg)) (i64.eq (local.get $acc) (i64.const -9223372036854775808)))
    (then (return (i32.const 1))))
  (global.set $zxml_int_val
    (if (result i64) (local.get $neg) (then (local.get $acc)) (else (i64.sub (i64.const 0) (local.get $acc)))))
  (i32.const 0))

(func $zxml_expected_fail (param $s (ref $zjson_schema)) (param $path (ref $zhex_string)) (param $actual (ref $zhex_string)) (result (ref $zhex_result))
  (call $zxml_type (call $zhex_str_concat (call $mx_expected) (call $zxml_node_name (local.get $s))) (local.get $path) (call $zxml_node_name (local.get $s)) (local.get $actual)))

;; Option wrap by the inner schema's repr: Int payloads already are the
;; $zhex_some_i64 Option repr, Bool re-boxes the i31, refs wrap some_ref
(func $zxml_wrap_some (param $v (ref null eq)) (param $inner (ref $zjson_schema)) (result (ref null eq))
  (if (i32.eq (struct.get $zjson_schema $kind (local.get $inner)) (i32.const 0))
    (then (return (local.get $v))))
  (if (i32.eq (struct.get $zjson_schema $kind (local.get $inner)) (i32.const 1))
    (then (return (struct.new $zhex_some_i32 (i31.get_u (ref.cast (ref i31) (local.get $v)))))))
  (struct.new $zhex_some_ref (local.get $v)))

;; decodeXMLText: attribute or element text against a scalar or Option
;; schema (structure-bearing schemas fail with "expected <Type>")
(func $zxml_decode_text (param $t (ref $zhex_string)) (param $s (ref $zjson_schema)) (param $def (ref null eq)) (param $m (ref $zjson_memo)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (local $kind i32)
  (local $r (ref $zhex_result))
  (local $code i32)
  (local.set $kind (struct.get $zjson_schema $kind (local.get $s)))
  (if (i32.eq (local.get $kind) (i32.const 3))
    (then
      (local.set $r (call $zxml_decode_text (local.get $t)
        (ref.as_non_null (struct.get $zjson_schema $element (local.get $s)))
        (if (result (ref null eq))
          (ref.test (ref $zhex_some_ref) (local.get $def))
          (then (struct.get $zhex_some_ref $value (ref.cast (ref $zhex_some_ref) (local.get $def))))
          (else (ref.null eq)))
        (local.get $m) (local.get $path)))
      (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
        (then (return (local.get $r))))
      (return (struct.new $zhex_result (i32.const 0)
        (call $zxml_wrap_some (struct.get $zhex_result $payload (local.get $r))
          (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))))))))
  (if (i32.eq (local.get $kind) (i32.const 0))
    (then
      (local.set $code (call $zxml_exact_int (local.get $t)))
      (if (i32.eq (local.get $code) (i32.const 0))
        (then (return (struct.new $zhex_result (i32.const 0) (struct.new $zhex_some_i64 (global.get $zxml_int_val))))))
      (if (i32.eq (local.get $code) (i32.const 1))
        (then (return (call $zxml_range (call $mj_exp_intform) (local.get $path) (ref.null $zhex_string) (call $ev_int_type) (call $zhex_text_trim (local.get $t))))))
      (return (call $zxml_type (call $mj_exp_int) (local.get $path) (call $ev_int_type) (call $ev_text)))))
  (if (i32.eq (local.get $kind) (i32.const 1))
    (then
      (local.set $t (call $zhex_text_trim (local.get $t)))
      (if (call $zhex_str_eq (local.get $t) (call $mx_true))
        (then (return (struct.new $zhex_result (i32.const 0) (ref.i31 (i32.const 1))))))
      (if (call $zhex_str_eq (local.get $t) (call $mx_false))
        (then (return (struct.new $zhex_result (i32.const 0) (ref.i31 (i32.const 0))))))
      (return (call $zxml_type (call $mj_exp_bool) (local.get $path) (call $ev_bool_type) (call $ev_text)))))
  (if (i32.eq (local.get $kind) (i32.const 2))
    (then (return (struct.new $zhex_result (i32.const 0) (local.get $t)))))
  (call $zxml_expected_fail (local.get $s) (local.get $path) (call $ev_text)))

;; decodeXMLValue: the element-tree walk. Records map attributes and child
;; elements onto fields verbatim by name (unknown/collision/duplicate rules
;; pinned from the interpreter, in its scan order), lists and maps decode
;; per element repr, missing fields clone the defaults through the identity
;; memo (aliasing preserved).
(func $zxml_decode_value (param $n (ref $zxml_elem)) (param $s (ref $zjson_schema)) (param $def (ref null eq)) (param $m (ref $zjson_memo)) (param $path (ref $zhex_string)) (result (ref $zhex_result))
  (local $kind i32)
  (local $elkind i32)
  (local $i i32)
  (local $i2 i32)
  (local $j i32)
  (local $k i32)
  (local $found i32)
  (local $ac i32)
  (local $cc i32)
  (local $fc i32)
  (local $attrs (ref null $zhex_arr_ref))
  (local $children (ref null $zhex_arr_ref))
  (local $fields (ref null $zhex_arr_ref))
  (local $deff (ref null $zhex_arr_ref))
  (local $fdef (ref null $zjson_def_fn))
  (local $fresh (ref null $zhex_arr_ref))
  (local $items (ref null $zhex_arr_ref))
  (local $i64s (ref null $zhex_arr_i64))
  (local $i32s (ref null $zhex_arr_i32))
  (local $mi64 (ref null $zhex_map_str_i64))
  (local $mi32 (ref null $zhex_map_str_i32))
  (local $map (ref $zhex_map_str_ref))
  (local $r (ref $zhex_result))
  (local $child (ref $zxml_elem))
  (local $fs (ref $zjson_schema))
  (local $fname (ref $zhex_string))
  (local $cname (ref $zhex_string))
  (local $p (ref $zhex_string))
  (local $v (ref null eq))
  (local.set $kind (struct.get $zjson_schema $kind (local.get $s)))
  (local.set $attrs (struct.get $zxml_elem $attrs (local.get $n)))
  (local.set $children (struct.get $zxml_elem $children (local.get $n)))
  (local.set $ac (i32.const 0))
  (if (i32.eqz (ref.is_null (local.get $attrs)))
    (then (local.set $ac (array.len (ref.as_non_null (local.get $attrs))))))
  (local.set $cc (i32.const 0))
  (if (i32.eqz (ref.is_null (local.get $children)))
    (then (local.set $cc (array.len (ref.as_non_null (local.get $children))))))
  ;; Option: an element or attribute present wraps Some of the inner decode
  (if (i32.eq (local.get $kind) (i32.const 3))
    (then
      (local.set $r (call $zxml_decode_value (local.get $n)
        (ref.as_non_null (struct.get $zjson_schema $element (local.get $s)))
        (if (result (ref null eq))
          (ref.test (ref $zhex_some_ref) (local.get $def))
          (then (struct.get $zhex_some_ref $value (ref.cast (ref $zhex_some_ref) (local.get $def))))
          (else (ref.null eq)))
        (local.get $m) (local.get $path)))
      (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
        (then (return (local.get $r))))
      (return (struct.new $zhex_result (i32.const 0)
        (call $zxml_wrap_some (struct.get $zhex_result $payload (local.get $r))
          (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))))))))
  ;; scalars: attributes, then children, are shape errors; else the text
  (if (i32.lt_u (local.get $kind) (i32.const 3))
    (then
      (if (i32.gt_u (local.get $ac) (i32.const 0))
        (then (return (call $zxml_expected_fail (local.get $s) (local.get $path) (call $ev_attribute)))))
      (if (i32.gt_u (local.get $cc) (i32.const 0))
        (then (return (call $zxml_expected_fail (local.get $s) (local.get $path) (call $ev_element)))))
      (return (call $zxml_decode_text (call $zxml_text (local.get $n)) (local.get $s) (ref.null eq) (local.get $m) (local.get $path)))))
  ;; list and map share the preamble
  (if (i32.or (i32.eq (local.get $kind) (i32.const 4)) (i32.eq (local.get $kind) (i32.const 5)))
    (then
      (if (i32.gt_u (local.get $ac) (i32.const 0))
        (then (return (call $zxml_expected_fail (local.get $s) (local.get $path) (call $ev_attribute)))))
      (if (i32.gt_u (array.len (call $zhex_text_trim (call $zxml_text (local.get $n)))) (i32.const 0))
        (then (return (call $zxml_type (call $mx_mixed) (local.get $path) (call $zxml_node_name (local.get $s)) (call $ev_text)))))
      (if (i32.gt_u (local.get $cc) (i32.const 1000000))
        (then
          (if (i32.eq (local.get $kind) (i32.const 5))
            (then (return (call $zxml_range (call $mj_map_limit) (local.get $path) (call $ev_map_limit) (ref.null $zhex_string) (ref.null $zhex_string)))))
          (return (call $zxml_range (call $mj_list_limit) (local.get $path) (call $ev_list_limit) (ref.null $zhex_string) (ref.null $zhex_string)))))))
  (if (i32.eq (local.get $kind) (i32.const 4))
    (then
      (local.set $elkind (struct.get $zjson_schema $kind (ref.as_non_null (struct.get $zjson_schema $element (local.get $s)))))
      (if (i32.eq (local.get $elkind) (i32.const 0))
        (then
          (local.set $i64s (array.new_default $zhex_arr_i64 (local.get $cc)))
          (block $dec (loop $dl
            (br_if $dec (i32.ge_u (local.get $i) (local.get $cc)))
            (local.set $r (call $zxml_decode_value (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $i))
              (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))) (ref.null eq) (local.get $m)
              (call $zxml_path_index (local.get $path) (local.get $i))))
            (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
              (then (return (local.get $r))))
            (array.set $zhex_arr_i64 (ref.as_non_null (local.get $i64s)) (local.get $i)
              (struct.get $zhex_some_i64 $value (ref.cast (ref $zhex_some_i64) (struct.get $zhex_result $payload (local.get $r)))))
            (local.set $i (i32.add (local.get $i) (i32.const 1)))
            (br $dl)))
          (return (struct.new $zhex_result (i32.const 0)
            (struct.new $zhex_list_i64 (ref.as_non_null (local.get $i64s)) (local.get $cc) (i32.const 0))))))
      (if (i32.eq (local.get $elkind) (i32.const 1))
        (then
          (local.set $i32s (array.new_default $zhex_arr_i32 (local.get $cc)))
          (block $dec (loop $dl
            (br_if $dec (i32.ge_u (local.get $i) (local.get $cc)))
            (local.set $r (call $zxml_decode_value (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $i))
              (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))) (ref.null eq) (local.get $m)
              (call $zxml_path_index (local.get $path) (local.get $i))))
            (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
              (then (return (local.get $r))))
            (array.set $zhex_arr_i32 (ref.as_non_null (local.get $i32s)) (local.get $i)
              (i31.get_u (ref.cast (ref i31) (struct.get $zhex_result $payload (local.get $r)))))
            (local.set $i (i32.add (local.get $i) (i32.const 1)))
            (br $dl)))
          (return (struct.new $zhex_result (i32.const 0)
            (struct.new $zhex_list_i32 (ref.as_non_null (local.get $i32s)) (local.get $cc) (i32.const 0))))))
      (local.set $items (array.new_default $zhex_arr_ref (local.get $cc)))
      (block $dec (loop $dl
        (br_if $dec (i32.ge_u (local.get $i) (local.get $cc)))
        (local.set $r (call $zxml_decode_value (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $i))
          (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))) (ref.null eq) (local.get $m)
          (call $zxml_path_index (local.get $path) (local.get $i))))
        (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
          (then (return (local.get $r))))
        (array.set $zhex_arr_ref (ref.as_non_null (local.get $items)) (local.get $i)
          (struct.get $zhex_result $payload (local.get $r)))
        (local.set $i (i32.add (local.get $i) (i32.const 1)))
        (br $dl)))
      (return (struct.new $zhex_result (i32.const 0)
        (struct.new $zhex_list_ref (ref.as_non_null (local.get $items)) (local.get $cc) (i32.const 0))))))
  (if (i32.eq (local.get $kind) (i32.const 5))
    (then
      ;; duplicate tag names are duplicate map keys (first offender reported);
      ;; $mi32 is the set of names seen so far, so the check stays linear
      (local.set $mi32 (call $zhex_map_new_str_i32))
      (local.set $j (i32.const 0))
      (block $kd (loop $kl
        (br_if $kd (i32.ge_u (local.get $j) (local.get $cc)))
        (local.set $child (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j)))
        (if (call $zhex_map_contains_str_i32 (ref.as_non_null (local.get $mi32)) (struct.get $zxml_elem $name (local.get $child)))
          (then (return (call $zxml_field_err (call $mx_dup_key) (call $zxml_field_path (local.get $path) (struct.get $zxml_elem $name (local.get $child))) (call $ev_duplicate)))))
        (drop (call $zhex_map_put_str_i32 (ref.as_non_null (local.get $mi32)) (struct.get $zxml_elem $name (local.get $child)) (i32.const 1)))
        (local.set $j (i32.add (local.get $j) (i32.const 1)))
        (br $kl)))
      (local.set $elkind (struct.get $zjson_schema $kind (ref.as_non_null (struct.get $zjson_schema $element (local.get $s)))))
      (if (i32.eq (local.get $elkind) (i32.const 0))
        (then
          (local.set $mi64 (call $zhex_map_new_str_i64))
          (block $dec (loop $dl
            (br_if $dec (i32.ge_u (local.get $i) (local.get $cc)))
            (local.set $child (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $i)))
            (local.set $r (call $zxml_decode_value (local.get $child)
              (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))) (ref.null eq) (local.get $m)
              (call $zxml_field_path (local.get $path) (struct.get $zxml_elem $name (local.get $child)))))
            (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
              (then (return (local.get $r))))
            (drop (call $zhex_map_put_str_i64 (ref.as_non_null (local.get $mi64)) (struct.get $zxml_elem $name (local.get $child))
              (struct.get $zhex_some_i64 $value (ref.cast (ref $zhex_some_i64) (struct.get $zhex_result $payload (local.get $r))))))
            (local.set $i (i32.add (local.get $i) (i32.const 1)))
            (br $dl)))
          (return (struct.new $zhex_result (i32.const 0) (ref.as_non_null (local.get $mi64))))))
      (if (i32.eq (local.get $elkind) (i32.const 1))
        (then
          (local.set $mi32 (call $zhex_map_new_str_i32))
          (block $dec (loop $dl
            (br_if $dec (i32.ge_u (local.get $i) (local.get $cc)))
            (local.set $child (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $i)))
            (local.set $r (call $zxml_decode_value (local.get $child)
              (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))) (ref.null eq) (local.get $m)
              (call $zxml_field_path (local.get $path) (struct.get $zxml_elem $name (local.get $child)))))
            (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
              (then (return (local.get $r))))
            (drop (call $zhex_map_put_str_i32 (ref.as_non_null (local.get $mi32)) (struct.get $zxml_elem $name (local.get $child))
              (i31.get_u (ref.cast (ref i31) (struct.get $zhex_result $payload (local.get $r))))))
            (local.set $i (i32.add (local.get $i) (i32.const 1)))
            (br $dl)))
          (return (struct.new $zhex_result (i32.const 0) (ref.as_non_null (local.get $mi32))))))
      (local.set $map (call $zhex_map_new_str_ref))
      (block $dec (loop $dl
        (br_if $dec (i32.ge_u (local.get $i) (local.get $cc)))
        (local.set $child (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $i)))
        (local.set $r (call $zxml_decode_value (local.get $child)
          (ref.as_non_null (struct.get $zjson_schema $element (local.get $s))) (ref.null eq) (local.get $m)
          (call $zxml_field_path (local.get $path) (struct.get $zxml_elem $name (local.get $child)))))
        (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
          (then (return (local.get $r))))
        (drop (call $zhex_map_put_str_ref (local.get $map) (struct.get $zxml_elem $name (local.get $child))
          (struct.get $zhex_result $payload (local.get $r))))
        (local.set $i (i32.add (local.get $i) (i32.const 1)))
        (br $dl)))
      (return (struct.new $zhex_result (i32.const 0) (local.get $map)))))
  ;; ---- record ----
  (local.set $fields (ref.as_non_null (struct.get $zjson_schema $fields (local.get $s))))
  (local.set $fc (array.len (ref.as_non_null (local.get $fields))))
  ;; unknown attributes
  (local.set $i (i32.const 0))
  (block $ad (loop $al
    (br_if $ad (i32.ge_u (local.get $i) (local.get $ac)))
    (local.set $cname (call $zxml_attr_name (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $i))))
    (local.set $found (i32.const 0))
    (local.set $j (i32.const 0))
    (block $fd (loop $fl
      (br_if $fd (i32.ge_u (local.get $j) (local.get $fc)))
      (if (call $zhex_str_eq (struct.get $zjson_field $name (ref.cast (ref $zjson_field) (array.get $zhex_arr_ref (ref.as_non_null (local.get $fields)) (local.get $j)))) (local.get $cname))
        (then (local.set $found (i32.const 1))))
      (local.set $j (i32.add (local.get $j) (i32.const 1)))
      (br $fl)))
    (if (i32.eqz (local.get $found))
      (then (return (call $zxml_field_err (call $zhex_str_concat (call $mx_unknown_attr) (call $zhex_quote (local.get $cname))) (call $zxml_field_path (local.get $path) (local.get $cname)) (call $ev_unknown)))))
    (local.set $i (i32.add (local.get $i) (i32.const 1)))
    (br $al)))
  ;; unknown / colliding / duplicate child elements, in scan order
  (local.set $i (i32.const 0))
  (block $cd (loop $cl
    (br_if $cd (i32.ge_u (local.get $i) (local.get $cc)))
    (local.set $child (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $i)))
    (local.set $cname (struct.get $zxml_elem $name (local.get $child)))
    (local.set $found (i32.const -1))
    (local.set $j (i32.const 0))
    (block $fd (loop $fl
      (br_if $fd (i32.ge_u (local.get $j) (local.get $fc)))
      (if (call $zhex_str_eq (struct.get $zjson_field $name (ref.cast (ref $zjson_field) (array.get $zhex_arr_ref (ref.as_non_null (local.get $fields)) (local.get $j)))) (local.get $cname))
        (then (local.set $found (local.get $j))))
      (local.set $j (i32.add (local.get $j) (i32.const 1)))
      (br $fl)))
    (if (i32.lt_s (local.get $found) (i32.const 0))
      (then (return (call $zxml_field_err (call $zhex_str_concat (call $mx_unknown_elem) (call $zhex_quote (local.get $cname))) (call $zxml_field_path (local.get $path) (local.get $cname)) (call $ev_unknown)))))
    ;; collision: the name is also an attribute of this element
    (local.set $j (i32.const 0))
    (block $xa (loop $xl
      (br_if $xa (i32.ge_u (local.get $j) (local.get $ac)))
      (if (call $zhex_str_eq (call $zxml_attr_name (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $j))) (local.get $cname))
        (then (return (call $zxml_field_err (call $zhex_cat3 (call $mx_elem_word) (call $zhex_quote (local.get $cname)) (call $mx_coll_elem)) (call $zxml_field_path (local.get $path) (local.get $cname)) (call $ev_collision)))))
      (local.set $j (i32.add (local.get $j) (i32.const 1)))
      (br $xl)))
    ;; duplicate: a non-list field seen before
    (if (i32.ne (struct.get $zjson_schema $kind
          (ref.as_non_null (struct.get $zjson_field $schema (ref.cast (ref $zjson_field) (array.get $zhex_arr_ref (ref.as_non_null (local.get $fields)) (local.get $found)))))) (i32.const 4))
      (then
        (local.set $j (i32.const 0))
        (block $dc (loop $dl
          (br_if $dc (i32.ge_u (local.get $j) (local.get $i)))
          (if (call $zhex_str_eq (struct.get $zxml_elem $name (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))) (local.get $cname))
            (then (return (call $zxml_field_err (call $zhex_str_concat (call $mx_dup_elem) (call $zhex_quote (local.get $cname))) (call $zxml_field_path (local.get $path) (local.get $cname)) (call $ev_duplicate)))))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br $dl)))))
    (local.set $i (i32.add (local.get $i) (i32.const 1)))
    (br $cl)))
  ;; non-whitespace text among children
  (if (i32.gt_u (array.len (call $zhex_text_trim (call $zxml_text (local.get $n)))) (i32.const 0))
    (then (return (call $zxml_type (call $mx_mixed) (local.get $path) (call $zxml_node_name (local.get $s)) (call $ev_text)))))
  ;; the defaults' boxed fields, when a defaults value was supplied
  (if (i32.eqz (ref.is_null (local.get $def)))
    (then
      (local.set $deff (call_ref $zjson_get_fn (local.get $def)
        (ref.cast (ref $zjson_get_fn) (struct.get $zjson_schema $get (local.get $s)))))))
  ;; fill fields in declaration order
  (local.set $fresh (array.new_default $zhex_arr_ref (local.get $fc)))
  (local.set $i (i32.const 0))
  (block $fld (loop $fl2
    (br_if $fld (i32.ge_u (local.get $i) (local.get $fc)))
    (local.set $fs (ref.as_non_null (struct.get $zjson_field $schema (ref.cast (ref $zjson_field) (array.get $zhex_arr_ref (ref.as_non_null (local.get $fields)) (local.get $i))))))
    (local.set $fname (struct.get $zjson_field $name (ref.cast (ref $zjson_field) (array.get $zhex_arr_ref (ref.as_non_null (local.get $fields)) (local.get $i)))))
    (local.set $v (ref.null eq))
    (if (i32.eqz (ref.is_null (local.get $deff)))
      (then (local.set $v (array.get $zhex_arr_ref (ref.as_non_null (local.get $deff)) (local.get $i)))))
    (local.set $p (call $zxml_field_path (local.get $path) (local.get $fname)))
    ;; an attribute supplies text; else children; else the cloned default
    (local.set $found (i32.const -1))
    (local.set $j (i32.const 0))
    (block $fa (loop $fal
      (br_if $fa (i32.ge_u (local.get $j) (local.get $ac)))
      (if (call $zhex_str_eq (call $zxml_attr_name (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $j))) (local.get $fname))
        (then (local.set $found (local.get $j))))
      (local.set $j (i32.add (local.get $j) (i32.const 1)))
      (br $fal)))
    (if (i32.ge_s (local.get $found) (i32.const 0))
      (then
        (local.set $r (call $zxml_decode_text
          (call $zxml_attr_value (array.get $zhex_arr_ref (ref.as_non_null (local.get $attrs)) (local.get $found)))
          (local.get $fs) (local.get $v) (local.get $m) (local.get $p)))
        (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
          (then (return (local.get $r))))
        (array.set $zhex_arr_ref (ref.as_non_null (local.get $fresh)) (local.get $i) (struct.get $zhex_result $payload (local.get $r))))
      (else
        ;; count matching child elements
        (local.set $k (i32.const 0))
        (local.set $j (i32.const 0))
        (block $cc2 (loop $cl2
          (br_if $cc2 (i32.ge_u (local.get $j) (local.get $cc)))
          (if (call $zhex_str_eq (struct.get $zxml_elem $name (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))) (local.get $fname))
            (then (local.set $k (i32.add (local.get $k) (i32.const 1)))))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br $cl2)))
        (if (i32.gt_u (local.get $k) (i32.const 0))
          (then
            (if (i32.eq (struct.get $zjson_schema $kind (local.get $fs)) (i32.const 4))
              (then
                ;; list field: every matching child decodes at <path>/<j>
                (local.set $i2 (i32.const 0))
                (local.set $elkind (struct.get $zjson_schema $kind (ref.as_non_null (struct.get $zjson_schema $element (local.get $fs)))))
                (if (i32.eq (local.get $elkind) (i32.const 0))
                  (then
                    (local.set $i64s (array.new_default $zhex_arr_i64 (local.get $k)))
                    (local.set $j (i32.const 0))
                    (block $li (loop $lil
                      (br_if $li (i32.ge_u (local.get $j) (local.get $cc)))
                      (if (call $zhex_str_eq (struct.get $zxml_elem $name (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))) (local.get $fname))
                        (then
                          (local.set $r (call $zxml_decode_value (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))
                            (ref.as_non_null (struct.get $zjson_schema $element (local.get $fs))) (ref.null eq) (local.get $m)
                            (call $zxml_path_index (local.get $p) (local.get $i2))))
                          (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
                            (then (return (local.get $r))))
                          (array.set $zhex_arr_i64 (ref.as_non_null (local.get $i64s)) (local.get $i2)
                            (struct.get $zhex_some_i64 $value (ref.cast (ref $zhex_some_i64) (struct.get $zhex_result $payload (local.get $r)))))
                          (local.set $i2 (i32.add (local.get $i2) (i32.const 1)))))
                      (local.set $j (i32.add (local.get $j) (i32.const 1)))
                      (br $lil)))
                    (array.set $zhex_arr_ref (ref.as_non_null (local.get $fresh)) (local.get $i)
                      (struct.new $zhex_list_i64 (ref.as_non_null (local.get $i64s)) (local.get $k) (i32.const 0)))))
                (if (i32.eq (local.get $elkind) (i32.const 1))
                  (then
                    (local.set $i32s (array.new_default $zhex_arr_i32 (local.get $k)))
                    (local.set $j (i32.const 0))
                    (block $li (loop $lil
                      (br_if $li (i32.ge_u (local.get $j) (local.get $cc)))
                      (if (call $zhex_str_eq (struct.get $zxml_elem $name (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))) (local.get $fname))
                        (then
                          (local.set $r (call $zxml_decode_value (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))
                            (ref.as_non_null (struct.get $zjson_schema $element (local.get $fs))) (ref.null eq) (local.get $m)
                            (call $zxml_path_index (local.get $p) (local.get $i2))))
                          (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
                            (then (return (local.get $r))))
                          (array.set $zhex_arr_i32 (ref.as_non_null (local.get $i32s)) (local.get $i2)
                            (i31.get_u (ref.cast (ref i31) (struct.get $zhex_result $payload (local.get $r)))))
                          (local.set $i2 (i32.add (local.get $i2) (i32.const 1)))))
                      (local.set $j (i32.add (local.get $j) (i32.const 1)))
                      (br $lil)))
                    (array.set $zhex_arr_ref (ref.as_non_null (local.get $fresh)) (local.get $i)
                      (struct.new $zhex_list_i32 (ref.as_non_null (local.get $i32s)) (local.get $k) (i32.const 0)))))
                (if (i32.and (i32.ne (local.get $elkind) (i32.const 0)) (i32.ne (local.get $elkind) (i32.const 1)))
                  (then
                    (local.set $items (array.new_default $zhex_arr_ref (local.get $k)))
                    (local.set $j (i32.const 0))
                    (block $li (loop $lil
                      (br_if $li (i32.ge_u (local.get $j) (local.get $cc)))
                      (if (call $zhex_str_eq (struct.get $zxml_elem $name (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))) (local.get $fname))
                        (then
                          (local.set $r (call $zxml_decode_value (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))
                            (ref.as_non_null (struct.get $zjson_schema $element (local.get $fs))) (ref.null eq) (local.get $m)
                            (call $zxml_path_index (local.get $p) (local.get $i2))))
                          (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
                            (then (return (local.get $r))))
                          (array.set $zhex_arr_ref (ref.as_non_null (local.get $items)) (local.get $i2)
                            (struct.get $zhex_result $payload (local.get $r)))
                          (local.set $i2 (i32.add (local.get $i2) (i32.const 1)))))
                      (local.set $j (i32.add (local.get $j) (i32.const 1)))
                      (br $lil)))
                    (array.set $zhex_arr_ref (ref.as_non_null (local.get $fresh)) (local.get $i)
                      (struct.new $zhex_list_ref (ref.as_non_null (local.get $items)) (local.get $k) (i32.const 0))))))
              (else
                ;; non-list field: the first matching child element
                (local.set $found (i32.const -1))
                (local.set $j (i32.const 0))
                (block $fc2 (loop $fcl
                  (br_if $fc2 (i32.ge_u (local.get $j) (local.get $cc)))
                  (if (i32.and (i32.lt_s (local.get $found) (i32.const 0))
                               (call $zhex_str_eq (struct.get $zxml_elem $name (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $j))) (local.get $fname)))
                    (then (local.set $found (local.get $j))))
                  (local.set $j (i32.add (local.get $j) (i32.const 1)))
                  (br $fcl)))
                (local.set $r (call $zxml_decode_value (call $zxml_child (ref.as_non_null (local.get $children)) (local.get $found))
                  (local.get $fs) (local.get $v) (local.get $m) (local.get $p)))
                (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
                  (then (return (local.get $r))))
                (array.set $zhex_arr_ref (ref.as_non_null (local.get $fresh)) (local.get $i) (struct.get $zhex_result $payload (local.get $r))))))
          (else
            ;; neither: the cloned default, the type's default, or the
            ;; missing-field failure
            (if (ref.is_null (local.get $v))
              (then
                (local.set $fdef (struct.get $zjson_field $def
                  (ref.cast (ref $zjson_field) (array.get $zhex_arr_ref (ref.as_non_null (local.get $fields)) (local.get $i)))))
                (if (ref.is_null (local.get $fdef))
                  (then (return (call $zxml_field_err (call $zhex_str_concat (call $mx_missing) (call $zhex_quote (local.get $fname))) (call $zxml_field_path (local.get $path) (local.get $fname)) (call $ev_missing)))))
                (local.set $v (call_ref $zjson_def_fn (ref.cast (ref $zjson_def_fn) (local.get $fdef))))))
            (array.set $zhex_arr_ref (ref.as_non_null (local.get $fresh)) (local.get $i)
              (call $zjson_clone (local.get $v) (local.get $fs) (local.get $m)))))))
    (local.set $i (i32.add (local.get $i) (i32.const 1)))
    (br $fl2)))
  (struct.new $zhex_result (i32.const 0)
    (call_ref $zjson_make_fn (ref.as_non_null (local.get $fresh))
      (ref.cast (ref $zjson_make_fn) (struct.get $zjson_schema $make (local.get $s))))))

;; xml.decode: surrogate scan (module strings hold code points; an unpaired
;; surrogate cannot UTF-8-encode), parse, then the schema walk
(func $zhex_xml_decode (param $raw (ref $zhex_string)) (param $defaults (ref null eq)) (param $s (ref $zjson_schema)) (result (ref $zhex_result))
  (local $r (ref $zhex_result))
  (global.set $zxml_src (local.get $raw))
  (global.set $zxml_i (i32.const 0))
  (if (i32.eqz (call $zxml_utf8_ok (local.get $raw)))
    (then (return (call $zxml_syn (call $mx_not_utf8) (array.new_fixed $zhex_string 0)))))
  (local.set $r (call $zxml_parse (local.get $raw)))
  (if (i32.ne (struct.get $zhex_result $tag (local.get $r)) (i32.const 0))
    (then (return (local.get $r))))
  (call $zxml_decode_value (ref.cast (ref $zxml_elem) (struct.get $zhex_result $payload (local.get $r)))
    (local.get $s) (local.get $defaults)
    (struct.new $zjson_memo (ref.null $zhex_refvec) (ref.null $zhex_refvec))
    (array.new_fixed $zhex_string 0)))
`
