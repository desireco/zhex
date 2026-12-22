package lang

// Milestone-7 names shared between the WAT emitter (wat.go), the M7 runtime
// prelude (watprelude_m7.go), and the two host skin layers. Bytes is a packed
// i8 array (`$zhex_bytes`); every helper name here is referenced verbatim by
// the emitter and pinned by watprelude_m7_test.go.
const (
	watTypeBytes = "$zhex_bytes" // (array (mut i8))

	watBytesEmpty         = "$zhex_bytes_empty"
	watBytesLength        = "$zhex_bytes_length"
	watBytesEq            = "$zhex_bytes_eq"
	watBytesSummary       = "$zhex_bytes_summary"
	watBytesAtPlain       = "$zhex_bytes_at_plain"
	watBytesAtChecked     = "$zhex_bytes_at_checked"
	watBytesSlice         = "$zhex_bytes_slice"
	watBytesFromList      = "$zhex_bytes_from_list"
	watBytesToList        = "$zhex_bytes_to_list"
	watBytesConcatPlain   = "$zhex_bytes_concat_plain"
	watBytesConcatChecked = "$zhex_bytes_concat_checked"
	watBytesFromUTF8      = "$zhex_bytes_from_utf8"
	watBytesToUTF8        = "$zhex_bytes_to_utf8"
	watBytesToUTF8Lossy   = "$zhex_bytes_to_utf8_lossy"
	watUTF8Lead           = "$zhex_utf8_lead"
	watUTF8Lossy          = "$zhex_utf8_lossy"   // (b, from, to) range-bounded (#342)
	watUTF8Valid          = "$zhex_utf8_valid"   // (b, from, to) range-bounded (#342)
	watUTF8Measure        = "$zhex_utf8_measure" // (s) -> UTF-8 byte length (#342)
	watUTF8Store          = "$zhex_utf8_store"   // (s, out, at) -> bytes written (#342)
	watBytesUTF8Valid     = "$zhex_bytes_utf8_valid"
	watStageBytesAt       = "$zhex_stage_bytes_at"
	watFileWriteBytes     = "$zhex_file_write_bytes"
)

// M7 fail codes (DESIGN: bytes-range / collection-limit / bytes-limit fixed
// messages). Never renumber.
const (
	watFailBytesRange  = 22 // bytes-range: byte index is out of range
	watFailBytesToList = 23 // collection-limit: bytes.to-list exceeds element limit
	watFailBytesLimit  = 24 // bytes-limit: bytes exceeds 64 MiB limit
)
