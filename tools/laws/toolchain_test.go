package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPinUsesTheVerificationDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test shims use Unix shell scripts")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	for name, script := range map[string]string{
		"lean": "#!/bin/sh\nprintf '%s\\n' 'Lean (version 4.36.0, build)'\n",
		"elan": `#!/bin/sh
if [ "$*" != "run leanprover/lean4:v4.36.0 lean --version" ]; then
  exit 2
fi
if [ -e pinned-version ]; then
  printf '%s\n' 'Lean (version 4.36.0, build)'
else
  printf '%s\n' 'Lean (version 4.35.0, build)'
fi
`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const pin = "leanprover/lean4:v4.36.0"
	command, err := pinnedLean(pin)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := checkLeanVersion(command, work, pin); err == nil || !strings.Contains(err.Error(), "4.35.0") {
		t.Fatalf("the verification environment's version was not checked: %v", err)
	}
	direct, err := workingLean(command, work, pin)
	if err != nil || len(direct) != 1 || filepath.Base(direct[0]) != "lean" {
		t.Fatalf("matching standalone Lean did not satisfy the pin: %q, %v", direct, err)
	}
	if err := os.WriteFile(filepath.Join(work, "pinned-version"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkLeanVersion(command, work, pin); err != nil {
		t.Fatal(err)
	}
}
