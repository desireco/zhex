package lang

// Milestone-3 names shared between the WAT emitter (wat.go), the M3 runtime
// prelude (watprelude_m3.go), and the two host skin layers
// (wathost_browser.go / wathost_wasi.go), pinned in internal/wasm/DESIGN-M3.md
// §1 (imports, scratch protocol, errno/fail tables), §3-§7 (file/
// duration/json/env helpers), §8 (fail codes 16-18, families 2-5), and §10.
// The user Buffer left M3 for M8's byte-backed suite (watnames_m8.go).
// The prelude and skin layers define these symbols in WAT; the emitter
// references them by these exact spellings.
//
// Emit recipe (wat.go emit(), DESIGN-M3 §1/§10 — wasm-tools requires every
// (import) ahead of all definitions, verified against 1.263):
//
//	out.WriteString(watHostImports(skin))
//	out.WriteString(watStripSeamDefs(watPrelude + watPreludeM2 + watPreludeM3))
//	out.WriteString(watHostFuncs(skin))
//	// program types, words, $zhex_main, thunks, exports — unchanged
//
// watStripSeamDefs removes the three browser-seam definitions the host layer
// replaces ($env.print's M1 import plus the M1 $zhex_fail and M2
// $zhex_fail_msg functions), identically for both skins, so the emitted
// prelude text stays byte-identical between skins and only the host layer
// differs (DESIGN-M3 §1). E's $zhex_main gains `call $zhex_env_init` as its
// first statement (§7).

// WatSkin selects the host layer a compiled module targets (DESIGN-M3 §1c;
// default browser per D4). Part of CompileWat's exported signature.
type WatSkin uint8

const (
	WatSkinBrowser WatSkin = iota
	WatSkinWASI
)

// watHostImports is the skin's import block: browser = the fifteen env.*
// imports of §1a; WASI = the fourteen wasi_snapshot_preview1 imports of §1c.
// It must be written before every module definition (wasm-tools rule).
func watHostImports(skin WatSkin) string {
	if skin == WatSkinWASI {
		return watWasiImports
	}
	return watBrowserImports
}

// watHostFuncs is the skin's host layer: the fifteen $zhex_host_* helpers
// (imports on browser, adapters over WASI on the WASI skin), the $env.print
// seam, and the skin's $zhex_fail/$zhex_fail_msg (browser keeps the M1/M2
// trap semantics; WASI writes the pinned stderr line via fd_write and exits
// through proc_exit(1) — DESIGN-M3 Surprises 8). The WASI layer also exports
// _start. May be written anywhere after the imports.
func watHostFuncs(skin WatSkin) string {
	if skin == WatSkinWASI {
		return watWasiFuncs()
	}
	return watBrowserFuncs
}

// watM1EnvPrintImport is the M1 import line watStripSeamDefs removes; the
// host layers provide $env.print themselves (browser forwards to the env
// import, WASI writes fd 1), so the frozen M1 line must not survive.
const watM1EnvPrintImport = `(import "env" "print" (func $env.print (param i32 i32)))`

// The fifteen $zhex_host_* seam names (DESIGN-M3 §1a). Signatures:
//
//	print          (ptr i32, len i32)                 raw UTF-8 stdout, no newline
//	stdin_read     (ptr i32, cap i32) -> i32          n bytes, 0 = EOF, -1 = failure
//	fs_read_file   (pptr i32, plen i32) -> errno      whole file to scratch
//	fs_write_file  (pptr, plen, dptr, dlen, append) -> errno
//	fs_open_read   (pptr i32, plen i32) -> i32        handle >= 0, < 0 = -errno
//	fs_read_line   (handle i32) -> i32                1 line, 0 EOF, < 0 = -errno
//	fs_close       (handle i32) -> errno              idempotent
//	fs_stat        (pptr i32, plen i32) -> errno      scratch [u32 kind][i64 size]
//	fs_list        (pptr i32, plen i32) -> errno      scratch [u32 count]{[u32 len][bytes]}
//	fs_make_folder (pptr, plen, parents i32) -> errno
//	fs_delete      (pptr i32, plen i32) -> errno
//	fs_delete_tree (pptr, plen i32) -> errno
//	fs_move        (sptr, slen, dptr, dlen, overwrite i32) -> errno
//	env_get        (kptr i32, klen i32) -> i32        1 set, 0 unset, < 0 = -errno
//	env_environ    () -> errno                        scratch [u32 count]{[u32 klen][key][u32 vlen][value]}
//
// Scratch protocol: host->module data always lands at memory offset 0 as
// [u32 byte length][bytes] (the payload starts at offset 4); the host grows
// memory first (§1a). The prelude's own helpers over that layout — payload
// length, lenient and strict byte-to-string reads, and errno rendering —
// are defined and documented in watprelude_m3.go, never emitted from Go.
const (
	watHostPrint        = "$zhex_host_print"
	watHostStdinRead    = "$zhex_host_stdin_read"
	watHostFsReadFile   = "$zhex_host_fs_read_file"
	watHostFsWriteFile  = "$zhex_host_fs_write_file"
	watHostFsOpenRead   = "$zhex_host_fs_open_read"
	watHostFsReadLine   = "$zhex_host_fs_read_line"
	watHostFsClose      = "$zhex_host_fs_close"
	watHostFsStat       = "$zhex_host_fs_stat"
	watHostFsList       = "$zhex_host_fs_list"
	watHostFsMakeFolder = "$zhex_host_fs_make_folder"
	watHostFsDelete     = "$zhex_host_fs_delete"
	watHostFsDeleteTree = "$zhex_host_fs_delete_tree"
	watHostFsMove       = "$zhex_host_fs_move"
	watHostEnvGet       = "$zhex_host_env_get"
	watHostEnvEnviron   = "$zhex_host_env_environ"
)

// Fail codes 16-18 (DESIGN-M3 §8). Each stages its message via
// $zhex_fail_msg; 16 retires M2's code-12 reuse for top-level unhandled
// Results. Never renumber.
const (
	watFailUnhandledResult = 16 // unhandled-result, message staged (§8)
	watFailStreamFile      = 17 // file-open/file-read/file-utf8 in file.stream
	watFailFileExists      = 18 // file-exists stat failure other than not-found
)

// M3 value types (DESIGN-M3 §3/§4/§6). The File struct is the emitter's
// representation for fileType values (reference semantics — two names
// observe one file); the Buffer type is M8's byte-backed $zhex_buffer
// (watnames_m8.go); the Json variants follow the M1 padded-variant scheme
// (variant i gets i i64 pads + trailing i32 discriminant) with ordinals
// Null 0 … Object 5.
const (
	watTypeFile = "$zhex_file" // {path: (ref $zhex_string), handle: i32, closed: (mut i32)}
)

// Internal json types (DESIGN-M3 §6), declared in one rec group by the
// prelude. Parse nodes use kinds 0 null … 5 object; decode schemas use
// kinds 0 int … 6 record.
const (
	watTypeJsonNode   = "$zjson_node"
	watTypeJsonMember = "$zjson_member"
	watTypeJsonSchema = "$zjson_schema"
	watTypeJsonField  = "$zjson_field"
	watTypeJsonMemo   = "$zjson_memo"
	watTypeJsonMakeFn = "$zjson_make_fn" // (func (param (ref $zhex_arr_ref)) (result (ref null eq)))
	watTypeJsonGetFn  = "$zjson_get_fn"  // (func (param (ref null eq)) (result (ref null $zhex_arr_ref)))
	watTypeJsonDefFn  = "$zjson_def_fn"  // (func (result (ref null eq)))
)

// Schema kinds for $zjson_schema nodes and the emitter's per-call-site
// builders. CONTRACT DEVIATION from DESIGN-M3 §6 (flagged for E): the
// pinned three-field $zjson_schema cannot build or read user record
// structs from generic WAT, so the prelude's schema type carries two extra
// nullable-func fields — $make (type $zjson_make_fn) and $get (type
// $zjson_get_fn) — null for every kind except record. E's record schema
// builders pass site thunks that convert between the record struct and an
// eqref array of M1-boxed fields (Int as $zhex_some_i64, Bool as i31).
// Each field node also carries $def (type $zjson_def_fn), the thunk that
// evaluates the type's declared field default afresh (#488), null when the
// field has no default.
const (
	watJsonSchemaInt    = 0
	watJsonSchemaBool   = 1
	watJsonSchemaString = 2
	watJsonSchemaOption = 3
	watJsonSchemaList   = 4
	watJsonSchemaMap    = 5
	watJsonSchemaRecord = 6
)

func watJsonSchemaBuilder(n int) string { return "$zjson_schema" + itoa(n) }
func watJsonMakeThunk(n int) string     { return "$zjson_make" + itoa(n) }
func watJsonGetThunk(n int) string      { return "$zjson_get" + itoa(n) }
func watJsonDefThunk(n int) string      { return "$zjson_def" + itoa(n) }

// Print amendment (§1 Surprises 2): the module owns the newline.
// $zhex_print_line(s) stages s + "\n" at offset 0 and calls
// $zhex_host_print(0, len); run.mjs stops appending.
const watPrintLine = "$zhex_print_line"

// Pure path words (§3), lexical filepath semantics, host-free.
const (
	watPathJoin       = "$zhex_path_join"
	watPathBase       = "$zhex_path_base"
	watPathExtension  = "$zhex_path_extension"
	watPathDirOf      = "$zhex_path_dir_of"
	watPathCleanInner = "$zhex_path_clean" // shared by join/dir-of
)

// read-line (§4): prompt bytes go out raw via $zhex_host_print, then the
// prelude loops $zhex_host_stdin_read (4096-byte chunks at the prelude's
// read slot) over a module-side pending byte array until "\n" or EOF;
// chomp strips one "\n" then one "\r" only when the newline was present.
const (
	watReadLine = "$zhex_read_line" // (prompt) -> Result<String, Error>
	// console.read-all drains the same pending buffer and the host input
	// until EOF, returning Result<String, Error>.
	watReadAll = "$zhex_read_all" // () -> Result<String, Error>
	// console.lines reads through the same pending buffer; null is end of
	// input, and a failure is a hard code-17 error.
	watConsoleLine = "$zhex_console_line" // () -> (ref null String)
)

// error.detail: the reader over the err value, taking the payload the way
// catch binds it (a plain eq reference).
const (
	watErrorMessage = "$zhex_error_message" // (err) -> String
	watErrorDetail  = "$zhex_error_detail"  // (err, key) -> String
)

// file.* over the import surface (§3). Messages quote paths with
// $zhex_quote (M2) and render inner errors via $zhex_os_err; $zhex_file
// handles are the struct above. The stream helpers back
// `for line in file.stream` with hard fail code 17.
const (
	watFileRead       = "$zhex_file_read"        // (path) -> Result<String, Error>
	watFileOpen       = "$zhex_file_open"        // (path) -> Result<File, Error>
	watFileReadLine   = "$zhex_file_read_line"   // (file) -> Result<Option<String>, Error>
	watFileClose      = "$zhex_file_close"       // (file) -> Unit
	watFileWrite      = "$zhex_file_write"       // (contents, path, append) -> Result<Unit, Error>
	watFileList       = "$zhex_file_list"        // (path) -> Result<List<String>, Error>
	watFileExists     = "$zhex_file_exists"      // (path) -> Bool (hard fail 18 on stat errors)
	watFileSize       = "$zhex_file_size"        // (path) -> Result<Int, Error>
	watFileMakeFolder = "$zhex_file_make_folder" // (path, parents) -> Result<Unit, Error>
	watFileDelete     = "$zhex_file_delete"      // (path) -> Result<Unit, Error>
	watFileDeleteTree = "$zhex_file_delete_tree" // (path) -> Result<Unit, Error>
	watFileMove       = "$zhex_file_move"        // (src, dst, overwrite) -> Result<Unit, Error>
	watStreamOpen     = "$zhex_stream_open"      // (path) -> i32 handle, fail_msg 17 on open
	watStreamLine     = "$zhex_stream_line"      // (handle) -> Result: ok-null = clean EOF, ok-string = chomped line; fail_msg 17 on read/UTF-8
	watStreamClose    = "$zhex_stream_close"     // (handle) -> Unit, always closes
)

// duration.* (§5): Duration is unboxed i64 nanoseconds. duration.parse
// reimplements Go's time.ParseDuration (go1.27.3 unsigned arithmetic read
// from the toolchain source) with every failure collapsed to "invalid
// duration" as a common Error; to-string reimplements
// time.Duration.format (µ = U+00B5); from-milliseconds (#334) range-checks
// the count against the signed 64-bit nanosecond bounds before multiplying.
// duration.to-milliseconds needs no helper: it is i64.div_s by 1_000_000,
// time.Duration.Milliseconds' truncation toward zero. duration.sleep is
// fenced (not-available-in-build): no timer, no cancellation, in wasm.
const (
	watDurationParse    = "$zhex_duration_parse"     // (s) -> Result<Duration, Error>
	watDurationToString = "$zhex_duration_to_string" // (i64) -> string
	watDurationFromMs   = "$zhex_duration_from_ms"   // (ms i64) -> i64; fails temporal-range past the bounds
)

// watFailTemporalRange is duration.from-milliseconds' fixed fail code
// (#334): the interpreter's temporal-range message for a count beyond the
// signed 64-bit nanosecond range, the same message as duration.new. A fixed
// text in the WASI table and both browser runners; never renumbered.
const watFailTemporalRange = 25

// json.* (§6). parse returns the Json tree; encode takes the schema ref
// (null schema = Json tree path); decode parses once then schema-walks
// with the defaults ref and a linear ref.eq memo for aliasing-preserving
// default fills. All failures carry a catalog code and ` at "<path>"` suffixes.
const (
	watJsonParse       = "$zhex_json_parse"         // (raw) -> Result<Json, Error>
	watJsonEncode      = "$zhex_json_encode"        // (v, schema|null) -> Result<String, Error>
	watJsonDecode      = "$zhex_json_decode"        // (raw, defaults, schema) -> Result<T, Error>
	watJsonSurrogateOk = "$zhex_json_surrogates_ok" // (s) -> i32, the strictness preamble
)

// env.* (§7): module-side state, a $zhex_map_str_ref seeded once from
// $zhex_host_env_environ; hosts are never mutated. env.get is a plain
// Option (never a Result); env.load applies first-wins puts.
const (
	watEnvInit = "$zhex_env_init" // () -> Unit, idempotent guard; first stmt of $zhex_main
	watEnvGet  = "$zhex_env_get"  // (name) -> Option<String> as eq (some_ref/none)
	watEnvLoad = "$zhex_env_load" // (path) -> Result<Unit, Error>
)

// itoa is the small decimal helper the schema-thunk name builders share.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// The json.* field words (#397), each (tree, name): json.field answers
// Option<Json> as eq, the typed words a Result.
var watJsonFieldWords = map[string]string{
	"json.field":  "$zhex_json_field",
	"json.text":   "$zhex_json_text",
	"json.int":    "$zhex_json_int",
	"json.bool":   "$zhex_json_bool",
	"json.list":   "$zhex_json_list",
	"json.object": "$zhex_json_object",
}
