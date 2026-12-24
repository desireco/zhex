package lang

// Milestone-8 names shared between the WAT emitter (wat.go), the M8 runtime
// prelude (watprelude_m8.go), and the two host skin layers: the user-facing
// byte-backed Buffer (#342). The type and helper names are referenced
// verbatim by the emitter and pinned by watprelude_m8_test.go.
const (
	// $data is the backing packed i8 array (M7's $zhex_bytes) with capacity
	// slack, $len the logical byte length, $empty-line the marker that
	// add-line("") leaves on an otherwise empty buffer.
	watTypeBuffer = "$zhex_buffer"

	// buffer.*: pure runtime, no imports, no element limit. Mutation words
	// return their receiver; the line views and to-text fail UTF-8 first.
	watBufferNew          = "$zhex_buffer_new"
	watBufferAddLine      = "$zhex_buffer_add_line"       // (b, s) -> Buffer
	watBufferLineCount    = "$zhex_buffer_line_count"     // (b) -> i64, traps 26 on invalid UTF-8
	watBufferLine         = "$zhex_buffer_line"           // (b, i) -> Result<String, Error>
	watBufferSetLine      = "$zhex_buffer_set_line"       // (b, i, s) -> Result<Buffer, Error>
	watBufferLinePlain    = "$zhex_buffer_line_plain"     // (b, i) -> String, traps 28
	watBufferSetLinePlain = "$zhex_buffer_set_line_plain" // (b, i, s) -> Buffer, traps 28
	watBufferToText       = "$zhex_buffer_to_text"        // (b) -> Result<String, Error>
	watBufferAppend       = "$zhex_buffer_append"         // (b, s) -> Buffer
	watBufferAppendBytes  = "$zhex_buffer_append_bytes"   // (b, bytes) -> Buffer
	watBufferClear        = "$zhex_buffer_clear"          // (b) -> Buffer
	watBufferByteLength   = "$zhex_buffer_byte_length"    // (b) -> i64
	watBufferToBytes      = "$zhex_buffer_to_bytes"       // (b) -> Bytes (fresh exact copy)
	watBufferToTextLossy  = "$zhex_buffer_to_text_lossy"  // (b) -> String

	// prelude-private growth and line-view helpers.
	watBufferReserve       = "$zhex_buffer_reserve"        // (b, need) -> i32 (0 = past the cap)
	watBufferSettle        = "$zhex_buffer_settle"         // (b) clears the marker once bytes exist
	watBufferUTF8Valid     = "$zhex_buffer_utf8_valid"     // (b) -> i32 over the logical bytes
	watBufferLineCountRaw  = "$zhex_buffer_line_count_raw" // (b) -> i32 (no UTF-8 check)
	watBufferLineSpan      = "$zhex_buffer_line_span"      // (b, i) -> i64 start | end << 32
	watBufferRangeError    = "$zhex_buffer_range_error"    // (i, count) -> Error value
	watBufferLineUTF8Error = "$zhex_buffer_utf8_error"     // () -> Error value (buffer-utf8)
)

// M8 fail codes (DESIGN-M3 §8 numbering continues after #334's fixed
// temporal-range code 25). Never renumber: 26 is a fixed text in the
// runner and WASI tables; 27 stages its message via $zhex_fail_msg so one
// prelude literal serves the trap and the set-line Result failure.
const (
	watFailBufferUTF8  = 26 // buffer-utf8: buffer content is not valid UTF-8
	watFailBufferLimit = 27 // bytes-limit: buffer exceeds 64 MiB limit (staged)
	watFailBufferLine  = 28 // plain buffer.line/set-line: buffer-range, buffer-utf8, bytes-limit (staged)
)
