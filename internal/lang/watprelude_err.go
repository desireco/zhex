package lang

import (
	"sort"
	"strings"
)

// The compiled Error value (#378). $zhex_err carries what the interpreter's
// diagnostic does: the catalog code, message, details, operation, position,
// and cause. A built-in's failure is built without an operation or position;
// the call site stamps them ($zhex_stamp), the way zhexrt.WithOperation does.
//
// Every construction names its code through a $ec_* literal. The field is a
// non-null reference, so a site that leaves the code out does not validate.

// watErrorCodes are the catalog codes compiled WebAssembly builds errors with.
var watErrorCodes = []Code{
	CodeTextToInt, CodeConsoleInput, CodeConsoleUTF8,
	CodeFileOpen, CodeFileRead, CodeFileUTF8, CodeFileWrite, CodeFileList,
	CodeFileSize, CodeFileMakeFolder, CodeFileDelete, CodeFileMove,
	CodeEnvRead, CodeEnvParse, CodeDurationParse, CodeCollectionLimit,
	CodeListRange, CodeBytesRange, CodeBytesLimit, CodeBytesUTF8,
	CodeBufferUTF8, CodeBufferRange,
	CodeJSONSyntax, CodeJSONType, CodeJSONField, CodeJSONRange, CodeJSONDepth,
	CodeXMLSyntax, CodeXMLType, CodeXMLField, CodeXMLRange, CodeXMLDepth,
	CodeTextOnce,
}

// watErrorCodeFunc is the literal function of a code: file-open is $ec_file_open.
func watErrorCodeFunc(c Code) string { return "$ec_" + strings.ReplaceAll(string(c), "-", "_") }

// watStringLiteral renders a function returning a fixed string.
func watStringLiteral(name, text string) string {
	return "(func " + name + " (result (ref $zhex_string))\n  " + watStringExpr(text) + ")\n"
}

// watPreludeErrors is the error runtime: the literals, the constructors, the
// readers, and the call-site stamp.
func watPreludeErrors() string {
	var b strings.Builder
	for _, c := range watErrorCodes {
		b.WriteString(watStringLiteral(watErrorCodeFunc(c), string(c)))
	}
	names := make([]string, 0, len(watErrorStrings))
	for name := range watErrorStrings {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		b.WriteString(watStringLiteral(name, watErrorStrings[name]))
	}
	b.WriteString(watErrorRuntime)
	return b.String()
}

// watErrorStrings are the detail keys and reason texts.
var watErrorStrings = map[string]string{
	"$ev_duplicate":         "duplicate",
	"$ev_unknown":           "unknown",
	"$ev_missing":           "missing",
	"$ev_collision":         "collision",
	"$ev_prefixed":          "prefixed",
	"$ev_list_limit":        "list-limit",
	"$ev_map_limit":         "map-limit",
	"$ev_element_limit":     "element-limit",
	"$ev_number":            "number",
	"$ev_int_type":          "Int",
	"$ev_bool_type":         "Bool",
	"$ev_text":              "text",
	"$ev_attribute":         "attribute",
	"$ev_element":           "element",
	"$ev_null":              "null",
	"$ev_bool":              "bool",
	"$ev_string":            "string",
	"$ev_array":             "array",
	"$ev_object":            "object",
	"$ev_prefix":            "invalid JSON: ",
	"$ek_reason":            "reason",
	"$ek_path":              "path",
	"$ek_target":            "target",
	"$ek_phase":             "phase",
	"$ek_line":              "line",
	"$ek_column":            "column",
	"$ek_offset":            "offset",
	"$ek_expected":          "expected",
	"$ek_actual":            "actual",
	"$ek_index":             "index",
	"$ek_length":            "length",
	"$ek_count":             "count",
	"$m508_once_pre":        "text.replace-once old text occurs ",
	"$m508_once_suf":        " times",
	"$ev_open":              "open",
	"$ev_not_found":         "not-found",
	"$ev_permission_denied": "permission-denied",
	"$ev_other":             "other",
	"$ev_closed":            "closed",
	"$ev_read_failed":       "read-failed",
	"$ev_invalid_utf8":      "invalid-utf8",
}

const watErrorRuntime = `
;; the invocation position of the function value about to run: a partial of a
;; built-in reports its failure where it is invoked, not where it was written
(global $zhex_inv_file (mut (ref null $zhex_string)) (ref.null $zhex_string))
(global $zhex_inv_line (mut i32) (i32.const 0))
(global $zhex_inv_column (mut i32) (i32.const 0))

(func $zhex_errv_d (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $details (ref null $zhex_arr_str)) (result (ref null eq))
  (struct.new $zhex_err (local.get $code) (local.get $msg) (local.get $details)
    (ref.null $zhex_string) (ref.null $zhex_string) (i32.const 0) (i32.const 0) (ref.null eq)))

(func $zhex_errv (param $code (ref $zhex_string)) (param $msg (ref $zhex_string)) (result (ref null eq))
  (call $zhex_errv_d (local.get $code) (local.get $msg) (ref.null $zhex_arr_str)))

(func $zhex_errv_pair (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $k (ref $zhex_string)) (param $v (ref $zhex_string)) (result (ref null eq))
  (call $zhex_errv_d (local.get $code) (local.get $msg)
    (array.new_fixed $zhex_arr_str 2 (local.get $k) (local.get $v))))

(func $zhex_errv_pairs (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $k (ref $zhex_string)) (param $v (ref $zhex_string))
    (param $k2 (ref $zhex_string)) (param $v2 (ref $zhex_string)) (result (ref null eq))
  (call $zhex_errv_d (local.get $code) (local.get $msg)
    (array.new_fixed $zhex_arr_str 4 (local.get $k) (local.get $v) (local.get $k2) (local.get $v2))))

;; a failed path operation: the path and the reason
(func $zhex_errv_path (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $path (ref $zhex_string)) (param $reason (ref $zhex_string)) (result (ref null eq))
  (call $zhex_errv_pairs (local.get $code) (local.get $msg)
    (call $ek_path) (local.get $path) (call $ek_reason) (local.get $reason)))

;; a failed write: the open phase is the only one these hosts report
(func $zhex_errv_write (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $path (ref $zhex_string)) (param $reason (ref $zhex_string)) (result (ref null eq))
  (call $zhex_errv_d (local.get $code) (local.get $msg)
    (array.new_fixed $zhex_arr_str 6
      (call $ek_path) (local.get $path) (call $ek_reason) (local.get $reason)
      (call $ek_phase) (call $ev_open))))

(func $zhex_errv_move (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $source (ref $zhex_string)) (param $target (ref $zhex_string))
    (param $reason (ref $zhex_string)) (result (ref null eq))
  (call $zhex_errv_d (local.get $code) (local.get $msg)
    (array.new_fixed $zhex_arr_str 6
      (call $ek_path) (local.get $source) (call $ek_target) (local.get $target)
      (call $ek_reason) (local.get $reason))))

;; osFailureReason over a WASI errno: ENOENT, EACCES and EPERM, or other
(func $zhex_os_reason (param $e i32) (result (ref $zhex_string))
  (if (i32.eq (local.get $e) (i32.const 44)) (then (return (call $ev_not_found))))
  (if (i32.or (i32.eq (local.get $e) (i32.const 2)) (i32.eq (local.get $e) (i32.const 63)))
    (then (return (call $ev_permission_denied))))
  (call $ev_other))

;; the call-site stamp: a failed Result takes the built-in's name and the
;; call's position, keeping what an already propagated error carries
(func $zhex_stamp (param $r (ref $zhex_result)) (param $op (ref $zhex_string))
    (param $file (ref null $zhex_string)) (param $line i32) (param $column i32) (result (ref $zhex_result))
  (local $p (ref null eq))
  (local $x (ref null $zhex_err))
  (if (i32.eqz (struct.get $zhex_result $tag (local.get $r)))
    (then (return (local.get $r))))
  (local.set $p (struct.get $zhex_result $payload (local.get $r)))
  (if (ref.test (ref $zhex_err) (local.get $p))
    (then
      (local.set $x (ref.cast (ref $zhex_err) (local.get $p)))
      (if (ref.is_null (struct.get $zhex_err $operation (local.get $x)))
        (then (struct.set $zhex_err $operation (local.get $x) (local.get $op))))
      (if (i32.eqz (struct.get $zhex_err $line (local.get $x)))
        (then
          (struct.set $zhex_err $file (local.get $x) (local.get $file))
          (struct.set $zhex_err $line (local.get $x) (local.get $line))
          (struct.set $zhex_err $column (local.get $x) (local.get $column))))))
  (local.get $r))

;; the details of error.new and error.wrap: a copy of the map as key/value
;; pairs, taken at creation
(func $zhex_details_of (param $m (ref null $zhex_map_str_ref)) (result (ref null $zhex_arr_str))
  (local $n i32) (local $i i32)
  (local $d (ref null $zhex_arr_str))
  (if (ref.is_null (local.get $m)) (then (return (ref.null $zhex_arr_str))))
  (call $zhex_map_compact_str_ref (ref.as_non_null (local.get $m)))
  (local.set $n (struct.get $zhex_map_str_ref $len (local.get $m)))
  (if (i32.eqz (local.get $n)) (then (return (ref.null $zhex_arr_str))))
  (local.set $d (array.new $zhex_arr_str (array.new_fixed $zhex_string 0) (i32.mul (local.get $n) (i32.const 2))))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (array.set $zhex_arr_str (local.get $d) (i32.mul (local.get $i) (i32.const 2))
        (array.get $zhex_arr_str (struct.get $zhex_map_str_ref $keys (local.get $m)) (local.get $i)))
      (array.set $zhex_arr_str (local.get $d) (i32.add (i32.mul (local.get $i) (i32.const 2)) (i32.const 1))
        (ref.cast (ref $zhex_string)
          (array.get $zhex_arr_ref (struct.get $zhex_map_str_ref $vals (local.get $m)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.get $d))

(func $zhex_error_new (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $details (ref null $zhex_map_str_ref)) (param $op (ref null $zhex_string))
    (param $file (ref null $zhex_string)) (param $line i32) (param $column i32) (result (ref null eq))
  (struct.new $zhex_err (local.get $code) (local.get $msg) (call $zhex_details_of (local.get $details))
    (local.get $op) (local.get $file) (local.get $line) (local.get $column) (ref.null eq)))

;; a wrapped error stands where its cause happened
(func $zhex_error_wrap (param $code (ref $zhex_string)) (param $msg (ref $zhex_string))
    (param $cause (ref null eq)) (param $details (ref null $zhex_map_str_ref)) (result (ref null eq))
  (local $c (ref $zhex_err))
  (local.set $c (ref.cast (ref $zhex_err) (local.get $cause)))
  (struct.new $zhex_err (local.get $code) (local.get $msg) (call $zhex_details_of (local.get $details))
    (struct.get $zhex_err $operation (local.get $c))
    (struct.get $zhex_err $file (local.get $c))
    (struct.get $zhex_err $line (local.get $c))
    (struct.get $zhex_err $column (local.get $c))
    (local.get $cause)))

(func $zhex_error_code (param $e (ref null eq)) (result (ref $zhex_string))
  (struct.get $zhex_err $code (ref.cast (ref $zhex_err) (local.get $e))))

(func $zhex_error_message (param $e (ref null eq)) (result (ref $zhex_string))
  (ref.as_non_null (struct.get $zhex_err $message (ref.cast (ref $zhex_err) (local.get $e)))))

(func $zhex_error_operation (param $e (ref null eq)) (result (ref $zhex_string))
  (local $s (ref null $zhex_string))
  (local.set $s (struct.get $zhex_err $operation (ref.cast (ref $zhex_err) (local.get $e))))
  (if (ref.is_null (local.get $s)) (then (return (array.new_fixed $zhex_string 0))))
  (ref.as_non_null (local.get $s)))

(func $zhex_error_file (param $e (ref null eq)) (result (ref $zhex_string))
  (local $s (ref null $zhex_string))
  (local.set $s (struct.get $zhex_err $file (ref.cast (ref $zhex_err) (local.get $e))))
  (if (ref.is_null (local.get $s)) (then (return (array.new_fixed $zhex_string 0))))
  (ref.as_non_null (local.get $s)))

(func $zhex_error_line (param $e (ref null eq)) (result i64)
  (i64.extend_i32_s (struct.get $zhex_err $line (ref.cast (ref $zhex_err) (local.get $e)))))

(func $zhex_error_column (param $e (ref null eq)) (result i64)
  (i64.extend_i32_s (struct.get $zhex_err $column (ref.cast (ref $zhex_err) (local.get $e)))))

(func $zhex_error_cause (param $e (ref null eq)) (result (ref eq))
  (local $c (ref null eq))
  (local.set $c (struct.get $zhex_err $cause (ref.cast (ref $zhex_err) (local.get $e))))
  (if (ref.is_null (local.get $c)) (then (return (struct.new $zhex_none))))
  (struct.new $zhex_some_ref (local.get $c)))
`

// CompiledErrorCodes are the codes compiled WebAssembly builds errors with,
// for the differential tests.
func CompiledErrorCodes() []string {
	codes := make([]string, len(watErrorCodes))
	for i, c := range watErrorCodes {
		codes[i] = string(c)
	}
	return codes
}
