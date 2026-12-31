package zhexrt

import "embed"

// rtFiles lists every runtime source copied into a compiled program's
// zhexrt/ directory. zhex compile --target=native emits these verbatim so
// the artifact is a self-contained Go module (no network, no replace
// directives); the accompanying test fails when a file is added without
// being listed here. Build-tagged files embed as raw bytes and their tags
// apply where the copies compile: each platform-split family (movereplace_*,
// syncdir_*, signal_*, terminal_*, process_*, lock_*, net_errno_*,
// netsrv_errno_*) forms a union that builds for every GOOS/GOARCH (embedding
// ignores the tags, so all of them ship).
//
//go:embed int.go diag.go console.go cancel.go linepump.go value.go arith.go coll.go closest.go options.go text.go bytes.go buffer.go encoding.go hash.go random.go net.go net_js.go net_errno_unix.go net_errno_windows.go net_errno_other.go netsrv.go netsrv_errno_unix.go netsrv_errno_windows.go netsrv_errno_other.go temporal.go files.go words.go json.go json_scan.go jsonfield.go jsontyped.go env.go process.go process_unix.go process_windows.go process_other.go proc.go proc_js.go movereplace_unix.go movereplace_windows.go movereplace_other.go syncdir_unix.go syncdir_windows.go syncdir_other.go signal_unix.go signal_windows.go signal_js.go signal_other.go terminal.go terminal_keys.go terminal_linux.go terminal_bsd.go terminal_windows.go terminal_other.go perm.go lock.go lock_unix.go lock_windows.go lock_other.go show.go
var rtFS embed.FS

// Files returns the runtime sources keyed by file name.
func Files() map[string]string {
	out := map[string]string{}
	entries, err := rtFS.ReadDir(".")
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		if source, err := rtFS.ReadFile(entry.Name()); err == nil {
			out[entry.Name()] = string(source)
		}
	}
	return out
}
