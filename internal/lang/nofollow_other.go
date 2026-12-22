//go:build !unix

package lang

// osNoFollow is the Unix O_NOFOLLOW open flag; other platforms have no
// equivalent and rely on the documented best-effort Lstat pre-check.
const osNoFollow = 0
