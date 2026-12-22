//go:build unix

package lang

import "syscall"

// osNoFollow is the Unix O_NOFOLLOW open flag: file.lock refuses a symlink
// swapped in after the Lstat pre-check. Windows and js/wasip1 have no
// equivalent; their builds compile with the zero value and rely on the
// documented best-effort Lstat check.
const osNoFollow = syscall.O_NOFOLLOW
