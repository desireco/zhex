package lang

import (
	"errors"
	"io/fs"
)

// The two diagnostics a command raises for a path it names itself. They
// describe the command line, not a position in a program: file is the path
// as given and line and column are 0. The text report keeps the operating
// system's line, so the CLI prints these only under --report=json.

// SourceUnreadable reports a path the command could not read — a program,
// test, doctest, or input file that is missing, is a folder, or is not
// permitted. The message is the operating system's reason.
func SourceUnreadable(path string, err error) error {
	return &diagnostic{pos: position{file: path}, code: CodeSourceUnreadable, severity: "error", message: err.Error(),
		hint: pathFailureHint(err, "check the path and the working directory", "check the file's permissions")}
}

// OutputUnwritable reports an output file the command could not create —
// the folder is missing or not writable. The message is the operating
// system's reason.
func OutputUnwritable(path string, err error) error {
	return &diagnostic{pos: position{file: path}, code: CodeOutputUnwritable, severity: "error", message: err.Error(),
		hint: pathFailureHint(err, "create the folder, or pass a path inside an existing one", "check the folder's permissions")}
}

// pathFailureHint names the fix for the two reasons a command line meets
// on a path: nothing is there, or the process may not touch what is.
func pathFailureHint(err error, missing, forbidden string) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return missing
	case errors.Is(err, fs.ErrPermission):
		return forbidden
	}
	return ""
}
