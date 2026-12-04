// laws exports or checks a single Zhex law, or checks a project of laws.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"zhex/internal/laws"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if err == flag.ErrHelp {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, output, diagnostics io.Writer) error {
	return laws.Run(args, output, diagnostics)
}

func readProject(path string) ([]laws.ProjectLaw, error) {
	return laws.ReadProject(path)
}

func pinnedLean(toolchain string) ([]string, error) {
	return laws.PinnedLean(toolchain)
}

func checkLeanVersion(lean []string, work, toolchain string) error {
	return laws.CheckLeanVersion(lean, work, toolchain)
}

func workingLean(preferred []string, work, toolchain string) ([]string, error) {
	return laws.WorkingLean(preferred, work, toolchain)
}

func runLean(lean []string, directory string, log io.Writer, args ...string) error {
	return laws.RunLean(lean, directory, log, args...)
}
