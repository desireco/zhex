package main

import (
	"fmt"
	"io"
	"strings"

	"zhex/internal/pkgmod"
)

func modCmd(args []string, output, diagnostics io.Writer) int {
	if len(args) == 2 && args[0] == "init" {
		path, err := pkgmod.Init(".", args[1])
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		fmt.Fprintf(output, "created %s\n", path)
		return 0
	}
	fmt.Fprintln(diagnostics, "usage: zhex mod init <module-path>")
	return 2
}

func getCmd(args []string, output, diagnostics io.Writer) int {
	if len(args) == 0 {
		deps, err := pkgmod.DownloadAll(".")
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		fmt.Fprintf(output, "verified %d package(s)\n", len(deps))
		return 0
	}
	spec := args[0]
	alias := ""
	if len(args) == 3 && args[1] == "as" {
		alias = args[2]
	} else if len(args) != 1 {
		fmt.Fprintln(diagnostics, "usage: zhex get [<source>[@<version>] [as <name>]]")
		return 2
	}
	res, err := pkgmod.Get(".", spec, alias)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	fmt.Fprintf(output, "installed %s %s (%s)\n", res.Dep.Name, res.Dep.Version, res.Dep.Hash[:12])
	if res.NeedsErr != nil {
		fmt.Fprintf(output, "warning: could not inspect package needs: %v\n", res.NeedsErr)
	} else if len(res.Needs) == 0 {
		fmt.Fprintf(output, "needs: nothing (import with `use %s`)\n", res.Dep.Name)
	} else {
		fmt.Fprintf(output, "needs: %s (import with `use %s needs %s`)\n", strings.Join(res.Needs, ", "), res.Dep.Name, strings.Join(res.Needs, ", "))
		if res.ProcWarning {
			fmt.Fprintln(output, "warning: proc lets a package start external programs with your rights")
		}
	}
	return 0
}
