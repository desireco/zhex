package lang

// Milestone-8 names shared between the WAT emitter (wat.go), the M8 runtime
// prelude (watprelude_m8.go), and the two host skin layers: the user-facing
// byte-backed Buffer (#342). The type and helper names are referenced
// verbatim by the emitter and pinned by watprelude_m8_test.go.
const (
	watTypeBuffer = "$zhex_buffer" // {data: (mut (ref $zhex_bytes)), len: (mut i32), empty-line: (mut i32)}
)

// buffer.* (DESIGN-M3 §4 moved to M8): pure runtime over a packed i8 array
// ($zhex_bytes, M7), no imports, no element limit.
const (
	watBufferNew       = "$zhex_buffer_new"
	watBufferAddLine   = "$zhex_buffer_add_line"
	watBufferLineCount = "$zhex_buffer_line_count"
	watBufferLine      = "$zhex_buffer_line"     // (b, i) -> Result<String, Error>
	watBufferSetLine   = "$zhex_buffer_set_line" // (b, i, s) -> Result<Buffer, Error>
	watBufferToText    = "$zhex_buffer_to_text"  // (b) -> Result<String, Error>
)
