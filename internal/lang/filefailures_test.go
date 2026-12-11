package lang

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPathFailuresReportTheirCodes pins the two diagnostics the CLI raises
// for a path it names itself: file is the path as given, line and column
// are 0, the message is the operating system's text, and the hint names
// the fix for the two reasons a command line meets.
func TestPathFailuresReportTheirCodes(t *testing.T) {
	for _, tc := range []struct {
		name, wantCode, wantPath, wantMessage, wantHint string
		failure                                         error
	}{
		{
			name: "missing source", wantCode: "source-unreadable", wantPath: "missing.zhex",
			wantMessage: "open missing.zhex: " + fs.ErrNotExist.Error(),
			wantHint:    "check the path and the working directory",
			failure:     SourceUnreadable("missing.zhex", &os.PathError{Op: "open", Path: "missing.zhex", Err: fs.ErrNotExist}),
		},
		{
			name: "folder as the source", wantCode: "source-unreadable", wantPath: "examples",
			wantMessage: "read examples: is a directory",
			failure:     SourceUnreadable("examples", &os.PathError{Op: "read", Path: "examples", Err: errors.New("is a directory")}),
		},
		{
			name: "unreadable source", wantCode: "source-unreadable", wantPath: "secret.zhex",
			wantMessage: "open secret.zhex: permission denied",
			wantHint:    "check the file's permissions",
			failure:     SourceUnreadable("secret.zhex", &os.PathError{Op: "open", Path: "secret.zhex", Err: fs.ErrPermission}),
		},
		{
			name: "output in a missing folder", wantCode: "output-unwritable", wantPath: filepath.Join("out", "profile.pprof"),
			wantMessage: "open " + filepath.Join("out", "profile.pprof") + ": " + fs.ErrNotExist.Error(),
			wantHint:    "create the folder, or pass a path inside an existing one",
			failure:     OutputUnwritable(filepath.Join("out", "profile.pprof"), &os.PathError{Op: "open", Path: filepath.Join("out", "profile.pprof"), Err: fs.ErrNotExist}),
		},
		{
			name: "output in a closed folder", wantCode: "output-unwritable", wantPath: "profile.pprof",
			wantMessage: "open profile.pprof: permission denied",
			wantHint:    "check the folder's permissions",
			failure:     OutputUnwritable("profile.pprof", &os.PathError{Op: "open", Path: "profile.pprof", Err: fs.ErrPermission}),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Report(tc.failure)
			if !ok {
				t.Fatal("a path failure must report as a diagnostic")
			}
			var fields map[string]any
			if err := json.Unmarshal([]byte(got), &fields); err != nil {
				t.Fatalf("report is not JSON: %v", err)
			}
			for key, want := range map[string]any{
				"code": tc.wantCode, "severity": "error", "file": tc.wantPath, "line": float64(0), "column": float64(0),
				"message": tc.wantMessage, "hint": tc.wantHint,
				"url": "https://desireco.github.io/zhex/errors.html#" + tc.wantCode,
			} {
				if fields[key] != want {
					t.Errorf("%s is %v, want %v: %s", key, fields[key], want, got)
				}
			}
			if strings.Contains(got, "span_") {
				t.Errorf("a path failure has no span: %s", got)
			}
		})
	}
}

// TestPathFailuresCarryTheOperatingSystemsText reads and creates through
// the real operating system, so the message a user sees is the one the
// system wrote.
func TestPathFailuresCarryTheOperatingSystemsText(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.zhex")
	_, err := os.ReadFile(missing)
	if err == nil {
		t.Fatal("expected the read to fail")
	}
	folderAsSource := filepath.Join(dir, "examples")
	if err := os.Mkdir(folderAsSource, 0o700); err != nil {
		t.Fatal(err)
	}
	_, folderErr := os.ReadFile(folderAsSource)
	if folderErr == nil {
		t.Fatal("expected the read to fail")
	}
	output := filepath.Join(dir, "no-such-folder", "profile.pprof")
	file, createErr := os.Create(output)
	if createErr == nil {
		file.Close()
		t.Fatal("expected the create to fail")
	}
	for _, tc := range []struct {
		name, wantCode, wantPath string
		message                  string
		failure                  error
	}{
		{"missing source", "source-unreadable", missing, err.Error(), SourceUnreadable(missing, err)},
		{"folder as the source", "source-unreadable", folderAsSource, folderErr.Error(), SourceUnreadable(folderAsSource, folderErr)},
		{"output", "output-unwritable", output, createErr.Error(), OutputUnwritable(output, createErr)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, ok := UnwrapDiagnostic(tc.failure)
			if !ok {
				t.Fatal("a path failure must report as a diagnostic")
			}
			if info.Code != tc.wantCode || info.File != tc.wantPath || info.Line != 0 || info.Column != 0 || info.Message != tc.message || !strings.Contains(info.Message, tc.wantPath) {
				t.Fatalf("wrong report: %+v", info)
			}
			if tc.name != "folder as the source" && info.Hint == "" {
				t.Fatalf("the hint names the fix: %+v", info)
			}
		})
	}
}
