package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"zhex/internal/lang"
)

// fmtCmd implements `zhex fmt [-w|--write] [--check] [path...]`.
func fmtCmd(args []string, input io.Reader, output, diagnostics io.Writer) int {
	write := false
	check := false
	var paths []string
	for _, arg := range args {
		switch {
		case arg == "-w" || arg == "--write":
			write = true
		case arg == "--check":
			check = true
		case arg == "-":
			paths = append(paths, arg)
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		default:
			paths = append(paths, arg)
		}
	}
	if write && check {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}

	formatStdin := func() (changed bool, code int) {
		raw, err := io.ReadAll(input)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return false, 1
		}
		formatted, err := lang.Format("<stdin>", string(raw))
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return false, 1
		}
		if check {
			return formatted != string(raw), 0
		}
		fmt.Fprint(output, formatted)
		return false, 0
	}

	if len(paths) == 0 {
		changed, code := formatStdin()
		if code != 0 {
			return code
		}
		if check && changed {
			return 1
		}
		return 0
	}

	type target struct {
		path  string
		stdin bool
		mode  fs.FileMode
	}
	var targets []target
	for _, p := range paths {
		if p == "-" {
			targets = append(targets, target{path: "-", stdin: true})
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		if !info.IsDir() {
			targets = append(targets, target{path: p, mode: info.Mode().Perm()})
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(path, ".zhex") {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			targets = append(targets, target{path: path, mode: fi.Mode().Perm()})
			return nil
		})
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
	}

	changed := false
	for _, t := range targets {
		if t.stdin {
			c, code := formatStdin()
			if code != 0 {
				return code
			}
			if c {
				changed = true
			}
			continue
		}
		raw, err := os.ReadFile(t.path)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		formatted, err := lang.Format(t.path, string(raw))
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		differs := formatted != string(raw)
		if check {
			if differs {
				fmt.Fprintln(output, t.path)
				changed = true
			}
		} else if write {
			if differs {
				mode := t.mode
				if mode == 0 {
					mode = 0644
				}
				if err := writeFileAtomic(t.path, []byte(formatted), mode); err != nil {
					fmt.Fprintln(diagnostics, err)
					return 1
				}
			}
		} else {
			fmt.Fprint(output, formatted)
		}
	}
	if check && changed {
		return 1
	}
	return 0
}

// writeFileAtomic replaces path via a sibling temp file and rename so a
// failed write never leaves a truncated source file behind. Symlinks are
// resolved first so formatting through a link updates its target and keeps
// the link intact.
func writeFileAtomic(path string, data []byte, mode fs.FileMode) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".zhex-fmt-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
