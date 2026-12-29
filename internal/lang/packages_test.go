package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestUseSubfolderAndAlias(t *testing.T) {
	files := map[string]ModuleSource{
		"ui/table": {
			Path:   "ui/table.zhex",
			Origin: "ui/table",
			Source: "type Row = record\n    label: String\n\nconst LIMIT = 10\n\nword title(r: Row) -> String\n    r.label\n",
		},
		"db/table": {
			Path:   "db/table.zhex",
			Origin: "db/table",
			Source: "type Row = record\n    id: Int\n\nconst LIMIT = 20\n\nword key(r: Row) -> Int\n    r.id\n",
		},
	}
	resolve := func(name string) (ModuleSource, bool) {
		src, ok := files[name]
		return src, ok
	}
	entry := strings.Join([]string{
		"use ui/table",
		"use db/table as db-table",
		"let as = 5",
		"let r1 = table.Row(\"hi\")",
		"let r2 = db-table.Row(42)",
		"print(table.title(r1) + \":\" + db-table.key(r2) + \":\" + (table.LIMIT + db-table.LIMIT + as))",
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := RunWithModules("main.zhex", entry, strings.NewReader(""), &out, nil, nil, resolve); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out.String() != "hi:42:35\n" {
		t.Fatalf("got %q, want %q", out.String(), "hi:42:35\n")
	}

	// Native and WAT backends must both compile subfolder + aliased modules cleanly.
	if _, err := CompileNativeSource("main.zhex", entry, resolve); err != nil {
		t.Fatalf("native compile failed: %v", err)
	}
	if _, err := CompileWat("main.zhex", entry, resolve, WatSkinBrowser); err != nil {
		t.Fatalf("wat compile failed: %v", err)
	}
}

func TestUseModuleRelativeResolverDistinctSiblings(t *testing.T) {
	// ui/screen imports sibling helper -> ui/helper.zhex;
	// db/store imports sibling helper -> db/helper.zhex.
	// Both must stay isolated via ModuleSource.Origin and ModuleSource.Resolve.
	uiHelper := ModuleSource{Path: "ui/helper.zhex", Origin: "ui/helper", Source: "word tag() -> String\n    \"ui\"\n"}
	dbHelper := ModuleSource{Path: "db/helper.zhex", Origin: "db/helper", Source: "word tag() -> String\n    \"db\"\n"}
	uiScreen := ModuleSource{
		Path:   "ui/screen.zhex",
		Origin: "ui/screen",
		Source: "use helper\nword show() -> String\n    helper.tag()\n",
		Resolve: func(name string) (ModuleSource, bool) {
			if name == "helper" {
				return uiHelper, true
			}
			return ModuleSource{}, false
		},
	}
	dbStore := ModuleSource{
		Path:   "db/store.zhex",
		Origin: "db/store",
		Source: "use helper\nword show() -> String\n    helper.tag()\n",
		Resolve: func(name string) (ModuleSource, bool) {
			if name == "helper" {
				return dbHelper, true
			}
			return ModuleSource{}, false
		},
	}
	rootResolve := func(name string) (ModuleSource, bool) {
		switch name {
		case "ui/screen":
			return uiScreen, true
		case "db/store":
			return dbStore, true
		}
		return ModuleSource{}, false
	}
	entry := "use ui/screen\nuse db/store\nprint(screen.show() + \"-\" + store.show())\n"
	var out bytes.Buffer
	if err := RunWithModules("main.zhex", entry, strings.NewReader(""), &out, nil, nil, rootResolve); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out.String() != "ui-db\n" {
		t.Fatalf("got %q, want %q", out.String(), "ui-db\n")
	}
}

func TestExternalPackageDefaultsToNeedsNothingAndChecksTransitive(t *testing.T) {
	inner := ModuleSource{
		Path:     "mod/weather/inner.zhex",
		Origin:   "pkg:weather/inner",
		Package:  "weather",
		External: true,
		Source:   "word read-host() -> String\n    env.get(\"API_HOST\") catch \"\"\n",
	}
	weather := ModuleSource{
		Path:     "mod/weather/weather.zhex",
		Origin:   "pkg:weather",
		Package:  "weather",
		External: true,
		Source:   "use inner\nword host() -> String\n    inner.read-host()\n",
		Resolve: func(name string) (ModuleSource, bool) {
			if name == "inner" {
				return inner, true
			}
			return ModuleSource{}, false
		},
	}
	runnerPkg := ModuleSource{
		Path:     "mod/exec/exec.zhex",
		Origin:   "pkg:exec",
		Package:  "exec",
		External: true,
		Source:   "use std/process\nword ping() -> Int\n    let r = process.run([\"true\"], process.ProcessOptions()) try\n    r.exit-code\n",
	}
	resolve := func(name string) (ModuleSource, bool) {
		switch name {
		case "weather":
			return weather, true
		case "exec":
			return runnerPkg, true
		}
		return ModuleSource{}, false
	}

	// 1. Default for external package is needs nothing -> transitive env call is refused.
	_, err := CompileModules("main.zhex", "use weather\nprint(weather.host())\n", resolve)
	if err == nil {
		t.Fatal("expected external package reaching env to be refused by default")
	}
	if code, _ := codeOf(t, err); code != string(CodeNeedsLimit) {
		t.Fatalf("code = %q (%v), want %q", code, err, CodeNeedsLimit)
	}
	if !strings.Contains(err.Error(), "allows nothing by default") || !strings.Contains(err.Error(), "inner.read-host → env.get") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), "use weather needs env") {
		t.Fatalf("expected hint naming use weather needs env, got: %v", err)
	}

	// 2. Explicitly granting `use weather needs env` succeeds.
	if _, err := CompileModules("main.zhex", "use weather needs env\nprint(weather.host())\n", resolve); err != nil {
		t.Fatalf("expected allowed service to pass, got: %v", err)
	}

	// 3. Granting the wrong service still fails.
	if _, err := CompileModules("main.zhex", "use weather needs clock\nprint(weather.host())\n", resolve); err == nil {
		t.Fatal("expected weather needing env with only needs clock to fail")
	}

	// 4. External package needing proc carries explicit warning in hint.
	_, procErr := CompileModules("main.zhex", "use exec\nprint(exec.ping() catch 0)\n", resolve)
	if procErr == nil {
		t.Fatal("expected external package needing proc to fail by default")
	}
	if !strings.Contains(procErr.Error(), "proc lets a package run any external program") {
		t.Fatalf("expected proc warning in hint, got: %v", procErr)
	}

	// 5. Pure external package compiles with plain `use` or `use ... needs nothing`.
	purePkg := func(name string) (ModuleSource, bool) {
		if name == "md" {
			return ModuleSource{Path: "mod/md/md.zhex", Origin: "pkg:md", External: true, Source: "word bold(s: String) -> String\n    \"**\" + s + \"**\"\n"}, true
		}
		return ModuleSource{}, false
	}
	if _, err := CompileModules("main.zhex", "use md\nprint(md.bold(\"ok\"))\n", purePkg); err != nil {
		t.Fatalf("pure external package should pass without needs: %v", err)
	}
	if _, err := CompileModules("main.zhex", "use md needs nothing\nprint(md.bold(\"ok\"))\n", purePkg); err != nil {
		t.Fatalf("pure external package should pass with needs nothing: %v", err)
	}
}

func TestFormatUsePathsAliasesAndNeeds(t *testing.T) {
	in := "use ui / screen\nuse db / table as db-table\nuse weather needs file , net\nuse md needs nothing\nprint(1)\n"
	got, err := Format("main.zhex", in)
	if err != nil {
		t.Fatalf("Format failed: %v", err)
	}
	want := "use ui/screen\nuse db/table as db-table\nuse weather needs file, net\nuse md needs nothing\nprint(1)\n"
	if got != want {
		t.Fatalf("Format:\ngot:\n%s\nwant:\n%s", got, want)
	}
}
