package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"zhex/internal/lang"
	"zhex/internal/wasm"
)

// cacheEntry records one artifact's last compiled input set; Note caches a
// fenced example's diagnostic so a cached fence needs no recompile.
type cacheEntry struct {
	Hash string `json:"hash"`
	Note string `json:"note,omitempty"`
}

// wasmCache reuses artifacts whose full input set is unchanged: the source,
// every transitively imported sibling module, the entry path, the compiler packages'
// sources, and the Go toolchain version. A hash miss, a missing or empty
// artifact, or any manifest doubt recompiles.
type wasmCache struct {
	dir      string
	manifest string
	fresh    bool
	fp       string
	entries  map[string]cacheEntry
	// current names the artifacts this build names; prune removes the rest.
	current map[string]bool
	rebuilt int
	total   int
}

// wasmManifestPath records the cache's hashes. It sits outside site/public/,
// which Astro copies into the published site, and is gitignored.
const wasmManifestPath = "site/.wasm-manifest.json"

func newWasmCache(dir, manifest string) (*wasmCache, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	c := &wasmCache{dir: dir, manifest: manifest, fresh: os.Getenv("ZHEX_WASM_FRESH") != "", entries: map[string]cacheEntry{}, current: map[string]bool{}}
	if !c.fresh {
		// A manifest that fails to read or parse stays empty: full rebuild.
		if b, err := os.ReadFile(manifest); err == nil {
			json.Unmarshal(b, &c.entries)
		}
	}
	fp, err := compilerFingerprint()
	if err != nil {
		return nil, err
	}
	c.fp = fp
	return c, nil
}

// compileArtifact runs wasm.CompileWithOptions (stripping custom sections
// including `name`) and turns a not-available-in-build diagnostic into a fence
// note instead of a hard build error.
func compileArtifact(dir, name, path, source, label string) (string, error) {
	if err := wasm.CompileWithOptions(path, source, filepath.Join(dir, name), resolveSibling(path), lang.WatSkinBrowser, wasm.CompileOptions{Strip: true}); err != nil {
		reportJSON, ok := lang.Report(err)
		var report struct{ Code, Message string }
		if !ok || json.Unmarshal([]byte(reportJSON), &report) != nil || report.Code != string(lang.CodeNotAvailableInBuild) {
			return "", fmt.Errorf("compile %s: %w", label, err)
		}
		return report.Message, nil
	}
	return "", nil
}

// compile compiles one artifact unless the cache proves it fresh; the
// returned note is empty when the artifact exists, or the cached fence
// diagnostic for out-of-subset sources. label names the artifact in errors.
func (c *wasmCache) compile(name, path, source, label string) (string, error) {
	c.total++
	c.current[name] = true
	hash, err := artifactHash(path, source, c.fp)
	if err != nil {
		return "", err
	}
	if !c.fresh {
		if e, ok := c.entries[name]; ok && e.Hash == hash && (e.Note != "" || artifactFresh(filepath.Join(c.dir, name))) {
			// A fenced source compiles no artifact; its cached note is fresh.
			return e.Note, nil
		}
	}
	note, err := compileArtifact(c.dir, name, path, source, label)
	if err != nil {
		return "", err
	}
	c.entries[name] = cacheEntry{Hash: hash, Note: note}
	c.rebuilt++
	if os.Getenv("ZHEX_WASM_DEBUG") != "" {
		fmt.Fprintln(os.Stderr, "rebuilt:", name)
	}
	return note, nil
}

func (c *wasmCache) save() error {
	b, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}
	return os.WriteFile(c.manifest, b, 0o644)
}

// prune removes what the current set no longer names: an example deleted or
// newly fenced kept its .wasm forever otherwise, and the verify step then
// failed the build on the stale artifact until someone deleted it by hand.
// The manifest this tool used to keep here, which Astro copied into the
// published site, goes with it. Nothing else in the dir is this tool's to
// remove.
func (c *wasmCache) prune() error {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if c.current[name] || (!strings.HasSuffix(name, ".wasm") && name != ".manifest.json") {
			continue
		}
		if err := os.Remove(filepath.Join(c.dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// artifactFresh requires a non-empty regular file; anything else recompiles.
func artifactFresh(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func hashFile(h hash.Hash, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	fmt.Fprintf(h, "%s %x\n", filepath.ToSlash(path), sha256.Sum256(b))
	return nil
}

func hashDirFiles(h hash.Hash, dir string, include func(name string) bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, d := range entries {
		if d.IsDir() || !include(d.Name()) {
			continue
		}
		if err := hashFile(h, filepath.Join(dir, d.Name())); err != nil {
			return err
		}
	}
	return nil
}

// compilerFingerprint hashes only the Wasm-relevant compiler sources outside
// the artifact inputs — internal/lang non-native .go files, embedded std
// modules, internal/wasm .go files, this cache file, and the Go toolchain
// version — so unrelated changes (zhexrt, catalog prose, site specs/roadmap/
// highlighting, native emitter) do not invalidate every cached .wasm.
func compilerFingerprint() (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "go %s\n", runtime.Version())
	if err := hashDirFiles(h, "internal/lang", func(name string) bool {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") && !strings.HasPrefix(name, "native")
	}); err != nil {
		return "", err
	}
	if err := hashDirFiles(h, "internal/lang/std", func(name string) bool {
		return strings.HasSuffix(name, ".zhex")
	}); err != nil {
		return "", err
	}
	if err := hashDirFiles(h, "internal/wasm", func(name string) bool {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	}); err != nil {
		return "", err
	}
	if err := hashFile(h, "tools/site-data/wasm_cache.go"); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// useLine extracts the module name from a `use <name> [as ...] [needs ...]`
// statement line; any other line yields "".
func useLine(line string) string {
	line, _, _ = strings.Cut(line, "#")
	line = strings.TrimSpace(line)
	rest, ok := strings.CutPrefix(line, "use")
	if !ok || rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return ""
	}
	rest = strings.NewReplacer(" / ", "/", " /", "/", "/ ", "/").Replace(strings.TrimSpace(rest))
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	name := fields[0]
	if strings.ContainsRune(name, ';') {
		return ""
	}
	if len(fields) > 1 && fields[1] != "as" && fields[1] != "needs" {
		return ""
	}
	return name
}

// moduleDeps collects the transitive sibling-module paths a source imports
// through `use`, following the same sibling resolution the interpreter
// applies. A `use` in string data can over-include (harmless recompile);
// the import syntax itself has no other form to miss.
func moduleDeps(path, source string, seen map[string]bool) error {
	for _, name := range strings.Split(source, "\n") {
		n := useLine(name)
		if n == "" {
			continue
		}
		modPath := filepath.Join(filepath.Dir(path), n+".zhex")
		if seen[modPath] {
			continue
		}
		seen[modPath] = true
		b, err := os.ReadFile(modPath)
		if err != nil {
			// Absent: the compile reports the missing module with its own
			// diagnostic, which hashing must not pre-empt.
			continue
		}
		if err := moduleDeps(modPath, string(b), seen); err != nil {
			return err
		}
	}
	return nil
}

// artifactHash hashes one artifact's full input set: the entry's source,
// every transitively imported sibling module, its path (it feeds
// diagnostics), and the compiler fingerprint.
func artifactHash(path, source, fp string) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n%s\n", path, source, fp)
	deps := map[string]bool{path: true}
	if err := moduleDeps(path, source, deps); err != nil {
		return "", err
	}
	names := make([]string, 0, len(deps))
	for n := range deps {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if n == path {
			continue // entry source is already hashed above
		}
		b, err := os.ReadFile(n)
		if errors.Is(err, fs.ErrNotExist) {
			continue // the compile reports an absent module with its own diagnostic
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s %x\n", n, sha256.Sum256(b))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type wasmJob struct {
	name   string
	path   string
	source string
	label  string
	apply  func(note string) error
}

type wasmJobResult struct {
	hash    string
	note    string
	rebuilt bool
	err     error
}

// runWasmJobs compiles cache misses across a bounded worker pool
// (runtime.GOMAXPROCS(0)) and merges results back in job order so cache
// state, debug output, errors, and pageData stay deterministic.
func (c *wasmCache) runWasmJobs(jobs []wasmJob, compile func(dir, name, path, source, label string) (string, error)) error {
	for _, job := range jobs {
		c.total++
		c.current[job.name] = true
	}
	if len(jobs) == 0 {
		return nil
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}
	results := make([]wasmJobResult, len(jobs))
	var next atomic.Int64
	var stop atomic.Bool
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				idx := int(next.Add(1) - 1)
				if idx >= len(jobs) {
					return
				}
				job := jobs[idx]
				hash, err := artifactHash(job.path, job.source, c.fp)
				if err != nil {
					results[idx] = wasmJobResult{err: err}
					stop.Store(true)
					return
				}
				if !c.fresh {
					if e, ok := c.entries[job.name]; ok && e.Hash == hash && (e.Note != "" || artifactFresh(filepath.Join(c.dir, job.name))) {
						results[idx] = wasmJobResult{hash: hash, note: e.Note}
						continue
					}
				}
				note, err := compile(c.dir, job.name, job.path, job.source, job.label)
				if err != nil {
					results[idx] = wasmJobResult{err: err}
					stop.Store(true)
					return
				}
				results[idx] = wasmJobResult{hash: hash, note: note, rebuilt: true}
			}
		}()
	}
	wg.Wait()
	debug := os.Getenv("ZHEX_WASM_DEBUG") != ""
	for i, job := range jobs {
		res := results[i]
		if res.err != nil {
			return res.err
		}
		if res.rebuilt {
			c.entries[job.name] = cacheEntry{Hash: res.hash, Note: res.note}
			c.rebuilt++
			if debug {
				fmt.Fprintln(os.Stderr, "rebuilt:", job.name)
			}
		}
		if err := job.apply(res.note); err != nil {
			return err
		}
	}
	return nil
}

// compileExamples writes each in-subset example's browser WebAssembly
// artifact into dir (flat names: modules/main becomes modules-main.wasm,
// demos join as demo-<id>.wasm) and records on the matching Example the
// relative artifact URL (Wasm) or the fence diagnostic message (WasmNote),
// skipping artifacts whose inputs are unchanged since the last run; when it
// returns, dir holds exactly the current artifacts.
// Any other failure — a missing assembler, an emitter bug — fails the build
// loudly: no silent button-less site.
func compileExamples(data *pageData, dir string) error {
	cache, err := newWasmCache(dir, wasmManifestPath)
	if err != nil {
		return err
	}
	var jobs []wasmJob
	for i, spec := range exampleSpecs {
		example := &data.Examples[i]
		path := filepath.Join("examples", spec.id+".zhex")
		name := strings.ReplaceAll(spec.id, "/", "-") + ".wasm"
		jobs = append(jobs, wasmJob{
			name:   name,
			path:   path,
			source: example.Source,
			label:  "example " + spec.id + ".zhex",
			apply: func(note string) error {
				if note == "" {
					example.Wasm = "wasm/" + name
				} else {
					example.WasmNote = note
				}
				return nil
			},
		})
	}
	// A demo artifact is required, never fenced: a demos page without its
	// artifact fails the build loudly, like a missing example compile does.
	for i, spec := range demoSpecs {
		path := filepath.Join("examples", spec.file)
		source, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read demo %s: %w", spec.file, err)
		}
		name := "demo-" + spec.id + ".wasm"
		idx := i
		file := spec.file
		jobs = append(jobs, wasmJob{
			name:   name,
			path:   path,
			source: string(source),
			label:  "demo " + file,
			apply: func(note string) error {
				if note != "" {
					return fmt.Errorf("demo %s: %s", file, note)
				}
				data.Demos[idx].Wasm = "wasm/" + name
				return nil
			},
		})
	}
	// A solved door's run panel needs its artifact; a solution outside the
	// compiled subset takes the fence note naming the construct instead —
	// exactly like a fenced example, never a fake run. Empty and working
	// days compile nothing: their doors keep the honest status line (#128).
	for i, day := range data.Aoc {
		if day.Status != "part1" && day.Status != "solved" {
			continue
		}
		path := filepath.Join("aoc", fmt.Sprintf("%d", day.Year), aocSolutionPath(day.Day))
		source, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read aoc %d day %d solution: %w", day.Year, day.Day, err)
		}
		name := fmt.Sprintf("aoc-%d-day%02d.wasm", day.Year, day.Day)
		idx := i
		jobs = append(jobs, wasmJob{
			name:   name,
			path:   path,
			source: string(source),
			label:  fmt.Sprintf("aoc %d day %d", day.Year, day.Day),
			apply: func(note string) error {
				if note == "" {
					data.Aoc[idx].Wasm = "wasm/" + name
				} else {
					data.Aoc[idx].WasmNote = note
				}
				return nil
			},
		})
	}
	if err := cache.runWasmJobs(jobs, compileArtifact); err != nil {
		return err
	}
	if err := cache.prune(); err != nil {
		return err
	}
	if err := cache.save(); err != nil {
		return err
	}
	// stderr: stdout carries the data.json payload.
	fmt.Fprintf(os.Stderr, "wasm: %d of %d artifacts rebuilt\n", cache.rebuilt, cache.total)
	return nil
}
