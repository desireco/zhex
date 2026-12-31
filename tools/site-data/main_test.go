package main

import (
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHighlightMarksUpZhexSourceWithTokenClasses(t *testing.T) {
	t.Parallel()
	source := "# show <n>\nword greet(name: String) -> String\nlet n = 15\nif n > 0\n    print(\"hi <b>\")\nflow n\n    greet\n"
	got := string(highlight(source))
	for _, want := range []string{
		`<span class="tok-comment"># show &lt;n&gt;</span>`,
		`<span class="tok-keyword">word</span> <span class="tok-function">greet</span>(`,
		`<span class="tok-variable">name</span>: <span class="tok-type">String</span>`,
		`-&gt; <span class="tok-type">String</span>`,
		`<span class="tok-keyword">let</span> <span class="tok-variable">n</span> = <span class="tok-number">15</span>`,
		`<span class="tok-keyword">if</span>`,
		`<span class="tok-function">print</span>(<span class="tok-string">&#34;hi &lt;b&gt;&#34;</span>)`,
		`<span class="tok-flow">flow</span> <span class="tok-variable">n</span>`,
		`<span class="tok-function">greet</span>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("highlight output misses %q; got %s", want, got)
		}
	}
	if strings.Contains(got, "<n>") || strings.Contains(got, `"hi`) {
		t.Fatalf("highlight output is not fully escaped: %s", got)
	}
}

// then and else of a one-line if value (#525) are keywords, in program and
// inside a $ text.
func TestHighlightOneLineIfKeywords(t *testing.T) {
	t.Parallel()
	for _, source := range []string{
		`let mark = if count == 1 then "ticket" else "tickets"`,
		`print($"a {if count == 1 then "ticket" else "tickets"}")`,
	} {
		got := string(highlight(source))
		for _, want := range []string{
			`<span class="tok-keyword">if</span>`,
			`<span class="tok-keyword">then</span>`,
			`<span class="tok-keyword">else</span>`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("highlight %s misses %s; got %s", source, want, got)
			}
		}
	}
}

// A text with values (#518) is string around its values, and program in them.
func TestHighlightTextWithValues(t *testing.T) {
	t.Parallel()
	str := func(s string) string { return `<span class="tok-string">` + html.EscapeString(s) + `</span>` }
	name := func(s string) string { return `<span class="tok-variable">` + s + `</span>` }
	for source, want := range map[string]string{
		`$"a {b} {{c}} \" d" + e`:     str(`$"a `) + `{` + name("b") + `}` + str(` {{c}} \" d"`) + " + " + name("e"),
		`$"{b["}"]}"`:                 str(`$"`) + `{` + name("b") + `[` + str(`"}"`) + `]}` + str(`"`),
		`$"{$"{b}"}"`:                 str(`$"`) + `{` + str(`$"`) + `{` + name("b") + `}` + str(`"`) + `}` + str(`"`),
		"$\"\"\"\n  # {b}\n  \"\"\"":  str("$\"\"\"\n  # ") + `{` + name("b") + `}` + str("\n  \"\"\""),
		`$"open {b`:                   str(`$"open `) + `{` + name("b"),
		`$"open`:                      str(`$"open`),
		"\"\"\">\n  joined\n  \"\"\"": str("\"\"\">\n  joined\n  \"\"\""),
	} {
		if got := string(highlight(source)); got != want {
			t.Errorf("highlight %s = %s; want %s", source, got, want)
		}
	}
}

// A text block is one string token, from its opening """ through its
// closing line, so nothing inside — a #, a keyword, a quote — is
// highlighted as program, and the text behind the closing marks is.
func TestHighlightUnderscoreIdentifiers(t *testing.T) {
	t.Parallel()
	source := "word _helper_1(my_val: Int) -> Int\n    _helper_1(my_val)\n"
	got := string(highlight(source))
	for _, want := range []string{
		`<span class="tok-function">_helper_1</span>`,
		`<span class="tok-variable">my_val</span>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("highlight underscore identifiers misses %q; got %s", want, got)
		}
	}
}

func TestHighlightKeepsTextBlocksWhole(t *testing.T) {
	t.Parallel()
	source := "let old = \"\"\"\nword a() # not a comment\n    \"\"\"\nprint(old)\n"
	got := string(highlight(source))
	want := `<span class="tok-keyword">let</span> <span class="tok-variable">old</span> = ` +
		`<span class="tok-string">&#34;&#34;&#34;` + "\n" + `word a() # not a comment` + "\n" + `    &#34;&#34;&#34;</span>` + "\n" +
		`<span class="tok-function">print</span>(<span class="tok-variable">old</span>)` + "\n"
	if got != want {
		t.Fatalf("highlight text block = %s; want %s", got, want)
	}
}

func TestRoadmapRejectsMissingOrRenamedMilestones(t *testing.T) {
	t.Parallel()
	for _, source := range []string{
		"", "# Zhex roadmap\n\n## Done\n- Interpreter.\n",
		"# Zhex roadmap\n\n## Done\n- Interpreter.\n## Later\n- REPL.\n## Future\n- Compilation.\n",
	} {
		if _, err := loadRoadmap([]byte(source)); err == nil {
			t.Fatalf("accepted incomplete roadmap %q", source)
		}
	}
}

func TestValidateSpecRejectsWrongRunPanelDeclarations(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		spec exampleSpec
		want string // error substring; empty means accepted
	}{
		{"unknown kind", exampleSpec{id: "x", kind: "number", lines: 1, hint: "h", input: "5\n"}, "kind must be none, int, or text"},
		{"missing hint", exampleSpec{id: "x", kind: "int", lines: 1, input: "5\n"}, "needs a hint"},
		{"lines under one", exampleSpec{id: "x", kind: "int", lines: 0, hint: "h", input: ""}, "at least one line"},
		{"int count disagrees with stdin", exampleSpec{id: "x", kind: "int", lines: 1, hint: "h", input: "5\n7\n"}, "disagrees with kind"},
		{"valid int row", exampleSpec{id: "x", kind: "int", lines: 1, hint: "h", input: "5\n"}, ""},
	} {
		err := validateSpec(tc.spec)
		if tc.want == "" {
			if err != nil {
				t.Fatalf("%s: rejected valid spec: %v", tc.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: wanted error containing %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestRoadmapToleratesCRLFAndRejectsIntroBullets(t *testing.T) {
	t.Parallel()
	crlf := "# Zhex roadmap\r\n\r\nIntro.\r\n\r\n## Done\r\n\r\nBase.\r\n\r\n- Interpreter.\r\n## Next\r\n- REPL.\r\n## Future\r\n- Compilation.\r\n"
	if _, err := loadRoadmap([]byte(crlf)); err != nil {
		t.Fatalf("rejected CRLF roadmap: %v", err)
	}
	stray := "# Zhex roadmap\n\n- Stray bullet.\n## Done\n- Interpreter.\n## Next\n- REPL.\n## Future\n- Compilation.\n"
	if _, err := loadRoadmap([]byte(stray)); err == nil || !strings.Contains(err.Error(), "outside a section") {
		t.Fatalf("wanted outside-a-section error, got %v", err)
	}
}

func TestRoadmapAttachesSubBulletsAsFacts(t *testing.T) {
	t.Parallel()
	source := "# Zhex roadmap\n\n## Done\n\n- Interpreter.\n## Next\n\n- WebAssembly: the WASI runner.\n  - One preopened directory.\n  - Runtime untested.\n- Domain: buy a domain.\n## Future\n- Compilation.\n"
	roadmap, err := loadRoadmap([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	next := roadmap.Sections[1]
	if next.Title != "Next" || len(next.Items) != 2 {
		t.Fatalf("Next is %+v; want two items", next)
	}
	wasm := next.Items[0]
	if itemText(wasm) != "WebAssembly: the WASI runner." || len(wasm.Facts) != 2 ||
		wasm.Facts[0] != "One preopened directory." || wasm.Facts[1] != "Runtime untested." {
		t.Fatalf("facts did not attach: %+v", wasm)
	}
	if len(next.Items[1].Facts) != 0 {
		t.Fatalf("plain bullet grew facts: %+v", next.Items[1])
	}
	orphan := "# Zhex roadmap\n## Next\n  - No bullet above.\n## Future\n- Compilation.\n"
	if _, err := loadRoadmap([]byte(orphan)); err == nil || !strings.Contains(err.Error(), "without a bullet above") {
		t.Fatalf("wanted orphan sub-bullet error, got %v", err)
	}
}

// itemText recomposes a split bullet back into its original words: the
// presentation split must never change what a bullet says.
func itemText(item RoadmapItem) string {
	if item.Lead == "" {
		return item.Text
	}
	return item.Lead + ": " + item.Text
}

func TestRoadmapGroupsDoneBulletsByLeadingPrefix(t *testing.T) {
	t.Parallel()
	source := "# Zhex roadmap\n\nIntro.\n\n## Done\n\nBase.\n\n- Vocabulary: first ships.\n- Language: second ships.\n- Vocabulary: third ships.\n- No prefix here.\n- A leading prefix well past the forty-byte heading limit: demoted.\n## Next\n- REPL.\n## Future\n- Compilation.\n"
	roadmap, err := loadRoadmap([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"Vocabulary", "Language", "More"}
	wantItems := []string{
		"Vocabulary: first ships.\nVocabulary: third ships.",
		"Language: second ships.",
		"No prefix here.\nA leading prefix well past the forty-byte heading limit: demoted.",
	}
	wantLeads := []string{"Vocabulary", "Language", "Vocabulary", "", ""}
	if len(roadmap.DoneGroups) != len(wantNames) {
		t.Fatalf("got %d groups, want %d: %+v", len(roadmap.DoneGroups), len(wantNames), roadmap.DoneGroups)
	}
	for i, group := range roadmap.DoneGroups {
		if group.Name != wantNames[i] {
			t.Fatalf("group %d is %q; want %q", i, group.Name, wantNames[i])
		}
		var got []string
		for _, item := range group.Items {
			got = append(got, itemText(item))
		}
		if strings.Join(got, "\n") != wantItems[i] {
			t.Fatalf("group %q holds %q; want %q", group.Name, strings.Join(got, "\n"), wantItems[i])
		}
		if group.Count != len(group.Items) {
			t.Fatalf("group %q count %d disagrees with %d items", group.Name, group.Count, len(group.Items))
		}
		if group.Anchor != "done-"+strings.ToLower(strings.ReplaceAll(group.Name, " ", "-")) {
			t.Fatalf("group %q anchor %q", group.Name, group.Anchor)
		}
	}
	wantFull := []string{
		"Vocabulary: first ships.",
		"Language: second ships.",
		"Vocabulary: third ships.",
		"No prefix here.",
		"A leading prefix well past the forty-byte heading limit: demoted.",
	}
	for i, item := range roadmap.Sections[0].Items {
		if item.Lead != wantLeads[i] {
			t.Fatalf("item %d lead is %q; want %q", i, item.Lead, wantLeads[i])
		}
		if itemText(item) != wantFull[i] {
			t.Fatalf("item %d does not recompose to %q: %+v", i, wantFull[i], item)
		}
	}
	if roadmap.Sections[0].Title != "Done" || len(roadmap.Sections[0].Items) != 5 {
		t.Fatalf("grouping disturbed the Done section: %+v", roadmap.Sections[0])
	}
}

// TestRoadmapDoneGroupsCoverEveryDoneBullet pins the real ROADMAP.md: the
// changelog grouping partitions the Done section — every bullet exactly once,
// each anchor unique — so neither page can silently drop shipped work.
func TestRoadmapDoneGroupsCoverEveryDoneBullet(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(filepath.Join("..", "..", "ROADMAP.md"))
	if err != nil {
		t.Fatal(err)
	}
	roadmap, err := loadRoadmap(source)
	if err != nil {
		t.Fatal(err)
	}
	anchors := map[string]bool{}
	total := 0
	for _, group := range roadmap.DoneGroups {
		if group.Name == "" || group.Anchor == "" {
			t.Fatalf("group with empty name or anchor: %+v", group)
		}
		if anchors[group.Anchor] {
			t.Fatalf("duplicate changelog anchor %q", group.Anchor)
		}
		anchors[group.Anchor] = true
		if group.Count != len(group.Items) {
			t.Fatalf("group %q count %d disagrees with %d items", group.Name, group.Count, len(group.Items))
		}
		total += len(group.Items)
	}
	if total != len(roadmap.Sections[0].Items) {
		t.Fatalf("changelog groups hold %d bullets; Done section has %d", total, len(roadmap.Sections[0].Items))
	}
}

func TestWebsiteExamplesUseRepositorySourcesAndActualOutputs(t *testing.T) {
	root := filepath.Join("..", "..")
	data, err := loadExamples(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"adventure": "The Quiet Lighthouse\nLight the brass lamp at the top of the tower.\nCourtyard\nSalt wind sweeps the stone yard. The lighthouse door stands north; a weathered shed lies east.\nExits: east, north.\n> Weathered Shed\nOars, coiled rope, and a salt-dusted bench crowd the walls. The courtyard is back to the west.\nYou see: matches.\nExits: west.\n> Taken: matches.\n> Courtyard\nSalt wind sweeps the stone yard. The lighthouse door stands north; a weathered shed lies east.\nExits: east, north.\n> Stone Hall\nA narrow hall smelling of sea air and lamp oil. Stairs climb up to the lantern room; the courtyard is south.\nYou see: oil.\nExits: south, up.\n> Taken: oil.\n> Carrying: matches, oil.\n> Lantern Room\nTall panes of glass look out over dark water. The great brass lamp waits at the center; stairs lead down.\nExits: down.\n> Oil fills the basin. The match catches, and a steady beam sweeps across the dark water.\nYou win.\n", "slug": "small-words-big-ideas\n", "bytes": "length: 24\nfirst byte: 137\nsignature: 89504e470d0a1a0a\ntrue\nsize: 640 by 480\nsha256: e506e2cfd9f9c82f4698bf0a6cdf610c2d951c8db20f372bbd1c77b528948a64\nbase64: iVBORw0KGgoAAAANSUhEUgAAAoAAAAHg\ntrue\nrejected: base64 input contains an invalid character at offset 3\nusing 0 bytes instead\n", "event-stream": ": keep-alive\n\ndata: Hello\n\nevent: usage\nid: 2\ndata: {\"tokens\":7}\n\ndata: two\ndata: lines\n\ndata: [DONE]\n\n--- read back ---\nmessage: Hello\nusage: {\"tokens\":7}\nmessage: two / lines\n", "cleanup": "running backup\nrunning report\njob file closed\nlock released\njobs done: 2\n", "run-command": "sort: exit code 0\n  apple\n  fig\n  pear\ngo frobnicate: exit code 2\n  go frobnicate: unknown command\nslow command: timed out\nzhex-no-such-program: did not run (process-run)\n", "mini-agent": "user: Put these in order: pear, apple, fig\nI will sort them.\n[running sort]\nIn order: apple, fig, pear.\n", "partials": "12\n12\n12\n1\n1\n12\naDa\n7\n1\n8\ntext-to-int\n3\n", "calls": "Hello, Ada\nHello, Grace\n3\n3\n7\n2\n1\n3\n", "word-defaults": "Hello Grace\ndefault ran\nHello Ada\n1\n1\n", "temporal": "2024-03-10T12:00:00-04:00[America/New_York]\n2024-03-10T13:00:00-04:00[America/New_York]\n", "json-config": "3\ntrue\n{\"retries\":3,\"verbose\":true}\n", "json-tree": "nodes: 12\nservice = ingest\nretries = 1.5e1\nendpoints = list of 4\nflags = object of 1\n{\"service\":\"ingest\",\"retries\":1.5e1,\"endpoints\":[\"primary\",443,null,{\"host\":\"db\",\"port\":5432}],\"flags\":{\"dry-run\":true}}\n", "xml-config": "ingest\n3\ntrue\n2\ndb:5432\nowner unset\n", "maps": "1\n3\nAda: 11\nMorgan has no score\nAda: 11\nGrace: 9\nNancy: 23\n4\n4\n", "choices": "running\nCould not start: network unavailable\n7\n0\n", "records": "Ada, age 36\n(cols: 80, rows: 24)\n80\ntrue\n", "collections": "3\nGrace\n3\n0: Ada\ncollection-iterating\n1: Grace\ncollection-iterating\n2: Lin\ncollection-iterating\n2\nLin\n4\n4\n3\n2\n2\n1\n1:b\nx=1\n2\ntext-to-int\n0\n3\n20\n60\n5\n20\n100\nyes\n0\n2:b\n1:a\n3\n20\n60\n2:b\n3\n3\n1\n5\n0,0: 1\n0,1: 2\n0,2: 3\n1,0: 4\n1,1: 5\n1,2: 6\n6\n7\n12\n2\nGrace\n2\n", "composition": "32\n32\n32\n32\n33\n", "with-blocks": "he\n3\n", "hello": "Your name: Hello, Ada!\n", "fibonacci": "Fibonacci index (0..92): 55\n", "factorial": "Factorial of (0..20): 120\n", "palindrome": "Text to check: Palindrome\n", "gcd": "First number: Second number: 6\n", "times-table": "Table for: 7 x 1 = 7\n7 x 2 = 14\n7 x 3 = 21\n7 x 4 = 28\n7 x 5 = 35\n7 x 6 = 42\n7 x 7 = 49\n7 x 8 = 56\n7 x 9 = 63\n7 x 10 = 70\n", "text-stats": "3 lines  11 words  64 chars\n", "line-filter": "shipped: inv-1042, inv-1044\n", "score-report": "Ada: 36 / Grace: 9 / Lin: 41 / Nancy: 23\npassing: 3 of 4\ntotal: 100\nfirst above 40: 41\nsomeone is above 40, but not everyone\n", "sorting": "Grace: 23\nNancy: 23\nAda: 41\nLin: 41\nsource unchanged: Ada: 41\nsorted: apple, fig, pear\n", "file-write": "Save failed: file-write\nNothing was written; the report stays in memory.\nIn-memory report:\ninvoices: 2\ncredits: 7\n\n", "paths": "/tmp/zhex-out/june/invoices.csv\n/tmp/zhex-out/june\ninvoices.csv\n.csv\n/var/run/state.json\n/tmp/archive/old.csv\n", "file-work": "work folder: credits.txt, invoices.txt\ninvoices.txt: 12 bytes\nvolume still has space\nwork folder removed\n", "env-config": "title: Weekly status\nmode: set but empty\nlimit: not in the file\nreport configured\n", "modules/main": "First number: Second number: 30\n6\n144\n", "modules/math.test": "PASS examples/modules/math.test.zhex :: test-gcd\nPASS examples/modules/math.test.zhex :: test-abs\nPASS examples/modules/math.test.zhex :: test-to-int-fallback\nPASS examples/modules/math.test.zhex :: test-min-input\n4 tests: 4 passed, 0 failed\n", "modules/md-report/md.test": "PASS examples/modules/md-report/md.test.zhex :: test-md-parse-edit-and-stats\nPASS examples/modules/md-report/md.test.zhex :: test-md-round-trip-law\nPASS examples/modules/md-report/md.test.zhex :: test-md-html-export\n3 tests: 3 passed, 0 failed\n", "modules/md-report/main": "## Weekly status \\& latency\n\nThree services reported\\; nothing is down\\.\n\n| service            | region   | latency |\n| ------------------ | -------- | ------- |\n| edge\\-cache        | eu\\-west | 12 ms   |\n| search\\-api \\(v2\\) | eu\\-west | 41 ms   |\n| auth               | us\\-east | 87 ms   |\n\n- no renderer\n- no template engine\\, just words\n\n[CommonMark](https://commonmark.org/help)\n\n```zhex\nlet title = md.heading(2, \"Weekly\")\nflow `inline code`\n    text.upper\n```\n", "modules/html-page/main": "<!DOCTYPE html>\n<html>\n<head>\n<title>Zhex services — café &amp; &lt;status&gt;</title>\n</head>\n<body>\n<p>Everything below is escaped unless it arrives through html.raw.</p>\n<ul class=\"status &#34;live&#34; &amp; &lt;fresh&gt;\">\n<li>api: 2 ms</li>\n<li>web: 9 ms</li>\n<li>db: 41 ms &amp; &lt;degraded&gt;</li>\n</ul>\n<hr>\n<a href=\"https://example.io/zhex\">project home</a> / (link rejected: javascript: is not an allowed scheme)\n</body>\n</html>\n", "modules/epub-book/main": "chapters: 2\nbook bytes: 2644\nmimetype first: 97\n", "modules/epub-book/epub.test": "PASS examples/modules/epub-book/epub.test.zhex :: test-utf8-vectors\nPASS examples/modules/epub-book/epub.test.zhex :: test-container-xml\nPASS examples/modules/epub-book/epub.test.zhex :: test-content-opf\nPASS examples/modules/epub-book/epub.test.zhex :: test-nav-xhtml\nPASS examples/modules/epub-book/epub.test.zhex :: test-chapter-xhtml\nPASS examples/modules/epub-book/epub.test.zhex :: test-book-archive\n6 tests: 6 passed, 0 failed\n", "modules/epub-book/zip.test": "PASS examples/modules/epub-book/zip.test.zhex :: test-crc32-vectors\nPASS examples/modules/epub-book/zip.test.zhex :: test-single-entry-archive\nPASS examples/modules/epub-book/zip.test.zhex :: test-multi-entry-archive\nPASS examples/modules/epub-book/zip.test.zhex :: test-empty-edges\n4 tests: 4 passed, 0 failed\n", "modules/text-diff/main": "- release 0.1 draft\n+ release 0.1 final\n  the runner is quiet\n- no news on the wasm gate\n+ the wasm gate is green\n  see you next week\n+ ship it\n  \npatch law holds: the replayed diff reproduces the revision\n", "modules/text-diff/diff.test": "PASS examples/modules/text-diff/diff.test.zhex :: test-basic-diff-shapes\nPASS examples/modules/text-diff/diff.test.zhex :: test-crlf-normalization\nPASS examples/modules/text-diff/diff.test.zhex :: test-patch-round-trip-sweep\nPASS examples/modules/text-diff/diff.test.zhex :: test-misaligned-apply-fails\n4 tests: 4 passed, 0 failed\n", "modules/pdf-doc/main": "chapters: 3\npages: 4\npdf chars (= bytes, the ASCII law): 2991\nheader: %PDF-1.4\ntrailer: %%EOF ends the file\nfont: Helvetica base-14\nwrote pdf-book.pdf\n", "modules/pdf-doc/pdf.test": "PASS examples/modules/pdf-doc/pdf.test.zhex :: test-escape-law\nPASS examples/modules/pdf-doc/pdf.test.zhex :: test-text-block-and-content\nPASS examples/modules/pdf-doc/pdf.test.zhex :: test-document-and-xref\nPASS examples/modules/pdf-doc/pdf.test.zhex :: test-chapter-lines\nPASS examples/modules/pdf-doc/pdf.test.zhex :: test-book-pages-and-assembly\n5 tests: 5 passed, 0 failed\n", "modules/writer/main": "outline of the draft:\n# Field notes on quiet systems\n## What stayed steady\n## What moved\nthe longest sentence in the moving section:\nIt recovered on its own before anyone looked.\na sentence that mentions the cache: The cache had simply gone cold.\nthe moving section holds 20 words, 7 of them longer than five letters\nwhole draft: 80 words in 9 blocks\nthe moving section alone: 22 words in 2 blocks\noutline after the edits:\n# Field notes on quiet systems\n## What stayed steady\n# What moved\nthe edited draft, back as markdown:\n# Field notes on quiet systems\n\nQuiet systems still move. This draft gathers what one week of watching revealed, and where it moved.\n\n## What stayed steady\n\nThe ingest path held its shape all week. Its queues drained every night. No page woke anyone.\n\n- ingest: quiet\n- storage: quiet\n- the on-call rotation: asleep by midnight\n\n# What moved\n\nOne query slowed down on Thursday. It recovered on its own before anyone looked. The cache had simply gone cold.\nthe same draft as an html fragment:\n<h1>Field notes on quiet systems</h1>\n<p>Quiet systems still move. This draft gathers what one week of watching revealed, and where it moved.</p>\n<h2>What stayed steady</h2>\n<p>The ingest path held its shape all week. Its queues drained every night. No page woke anyone.</p>\n<ul>\n<li>ingest: quiet</li>\n<li>storage: quiet</li>\n<li>the on-call rotation: asleep by midnight</li>\n</ul>\n<h1>What moved</h1>\n<p>One query slowed down on Thursday. It recovered on its own before anyone looked. The cache had simply gone cold.</p>\n", "modules/writer/writer.test": "PASS examples/modules/writer/writer.test.zhex :: test-outline\nPASS examples/modules/writer/writer.test.zhex :: test-sentence-and-word-passes\nPASS examples/modules/writer/writer.test.zhex :: test-stats\nPASS examples/modules/writer/writer.test.zhex :: test-edits-and-round-trip\n4 tests: 4 passed, 0 failed\n", "modules/site-gen/main": "built 3 files: index.html, escaping.html, small-words.html\n--- index.html ---\n<!DOCTYPE html>\n<html>\n<head>\n<title>Field Notes</title>\n</head>\n<body>\n<header>\n<h1>Field Notes</h1>\n<p>Small words, static HTML.</p>\n</header>\n<ul class=\"posts\">\n<li><a href=\"escaping.html\">Static HTML &amp; &lt;escaping&gt;</a> <span class=\"date\">2026-12-28</span> <p>One rule: escaped unless raw.</p></li>\n<li><a href=\"small-words.html\">Why small words scale</a> <span class=\"date\">2026-12-20</span> <p>Checked composition keeps programs readable.</p></li>\n</ul>\n</body>\n</html>\n", "modules/site-gen/site.test": "PASS examples/modules/site-gen/site.test.zhex :: test-parse-page\nPASS examples/modules/site-gen/site.test.zhex :: test-parse-errors\nPASS examples/modules/site-gen/site.test.zhex :: test-render-escaping-and-order\nPASS examples/modules/site-gen/site.test.zhex :: test-build-folder-in-memory\nPASS examples/modules/site-gen/site.test.zhex :: test-build-folder-write-failure\n5 tests: 5 passed, 0 failed\n", "recovery": "That is not a whole number. I'll use 3 retries.\nRetries: 3\n", "exit-status": "Exit status (0..255): Exiting with status 0\n", "edit-distance": "kitten → sitting: 3\nempty → abc: 3\ncafé → cafe: 1\n", "collatz": "1: 0\n2: 1\n3: 7\n4: 2\n5: 5\n6: 8\n7: 16\n8: 3\n9: 19\n", "life": "Generation 0\n.......\n.......\n...#...\n....#..\n..###..\n.......\n.......\nGeneration 1\n.......\n.......\n.......\n..#.#..\n...##..\n...#...\n.......\nGeneration 2\n.......\n.......\n.......\n....#..\n..#.#..\n...##..\n.......\nGeneration 3\n.......\n.......\n.......\n...#...\n....##.\n...##..\n.......\nGeneration 4\n.......\n.......\n.......\n....#..\n.....#.\n...###.\n.......\n"}
	wantCommand := map[string]string{
		"text-stats":                  "zhex run examples/text-stats.zhex examples/text-stats-sample.txt",
		"modules/main":                "zhex run examples/modules/main.zhex",
		"modules/math.test":           "zhex test examples/modules/math.test.zhex",
		"modules/md-report/md.test":   "zhex test examples/modules/md-report/md.test.zhex",
		"modules/epub-book/epub.test": "zhex test examples/modules/epub-book/epub.test.zhex",
		"modules/epub-book/zip.test":  "zhex test examples/modules/epub-book/zip.test.zhex",
		"modules/pdf-doc/main":        "zhex run examples/modules/pdf-doc/main.zhex .",
		"modules/pdf-doc/pdf.test":    "zhex test examples/modules/pdf-doc/pdf.test.zhex",
		"modules/text-diff/diff.test": "zhex test examples/modules/text-diff/diff.test.zhex",
		"modules/writer/writer.test":  "zhex test examples/modules/writer/writer.test.zhex",
		"modules/site-gen/site.test":  "zhex test examples/modules/site-gen/site.test.zhex",
		"file-work":                   "zhex run examples/file-work.zhex .",
		"env-config":                  "zhex run examples/env-config.zhex .",
		"cleanup":                     "zhex run examples/cleanup.zhex .",
	}
	if len(data.Examples) != 56 {
		t.Fatalf("got %d examples", len(data.Examples))
	}
	// #238: the group names the five example sections, in the vocabulary the
	// site's pages filter by; one member of each section is pinned by name.
	wantGroup := map[string]string{"hello": "Language", "collections": "Collections and data", "text-stats": "Files and environment", "modules/main": "Modules and documents", "gcd": "Algorithms", "life": "Algorithms", "edit-distance": "Algorithms"}
	sections := map[string]bool{"Language": true, "Collections and data": true, "Files and environment": true, "Modules and documents": true, "Algorithms": true}
	// Every example has its own page and a previous/next link naming its
	// neighbor, so no two examples may share a title (#238).
	titles := map[string]bool{}
	for _, example := range data.Examples {
		if titles[example.Title] {
			t.Fatalf("example %s repeats the title %q", example.ID, example.Title)
		}
		titles[example.Title] = true
		source, err := os.ReadFile(filepath.Join(root, "examples", example.ID+".zhex"))
		if err != nil {
			t.Fatal(err)
		}
		if example.Source != string(source) {
			t.Fatalf("source drifted for %s", example.ID)
		}
		if !sections[example.Group] {
			t.Fatalf("example %s has unknown group %q", example.ID, example.Group)
		}
		if expected := wantGroup[example.ID]; expected != "" && example.Group != expected {
			t.Fatalf("example %s group %q; want %q", example.ID, example.Group, expected)
		}
		if expected := wantCommand[example.ID]; expected != "" {
			if example.Command != expected {
				t.Fatalf("user-facing run command for %s is %q", example.ID, example.Command)
			}
		} else if example.Command != "zhex run examples/"+example.ID+".zhex" {
			t.Fatalf("user-facing run command for %s is %q", example.ID, example.Command)
		}
		if output, ok := want[example.ID]; ok && example.Output != output {
			t.Fatalf("%s output %q; want %q", example.ID, example.Output, output)
		}
		if example.ID == "fizzbuzz" && !strings.HasSuffix(example.Output, "FizzBuzz\n") {
			t.Fatalf("bad FizzBuzz output %q", example.Output)
		}
		if example.ID == "modules/main" {
			if example.File != "main.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "math.zhex" {
				t.Fatalf("modules example labels: file %q, modules %+v", example.File, example.Modules)
			}
			module, err := os.ReadFile(filepath.Join(root, "examples", "modules", "math.zhex"))
			if err != nil || example.Modules[0].Source != string(module) {
				t.Fatalf("module source drifted for %s: %v", example.ID, err)
			}
		}
		if example.ID == "modules/md-report/main" {
			if example.File != "main.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "md.zhex" {
				t.Fatalf("md-report example labels: file %q, modules %+v", example.File, example.Modules)
			}
			module, err := os.ReadFile(filepath.Join(root, "examples", "modules", "md-report", "md.zhex"))
			if err != nil || example.Modules[0].Source != string(module) {
				t.Fatalf("module source drifted for %s: %v", example.ID, err)
			}
		}
		if example.ID == "modules/math.test" {
			if example.File != "math.test.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "math.zhex" {
				t.Fatalf("math.test example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
		if example.ID == "modules/md-report/md.test" {
			if example.File != "md.test.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "md.zhex" {
				t.Fatalf("md.test example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
		if example.ID == "modules/epub-book/main" {
			if example.File != "main.zhex" || len(example.Modules) != 2 || example.Modules[0].File != "epub.zhex" || example.Modules[1].File != "zip.zhex" {
				t.Fatalf("epub-book example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
		if example.ID == "modules/epub-book/epub.test" {
			if example.File != "epub.test.zhex" || len(example.Modules) != 2 || example.Modules[0].File != "epub.zhex" || example.Modules[1].File != "zip.zhex" {
				t.Fatalf("epub-book epub.test example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
		if example.ID == "modules/epub-book/zip.test" {
			if example.File != "zip.test.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "zip.zhex" {
				t.Fatalf("epub-book zip.test example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
		if example.ID == "modules/pdf-doc/main" {
			if example.File != "main.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "pdf.zhex" {
				t.Fatalf("pdf-doc example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
		if example.ID == "modules/pdf-doc/pdf.test" {
			if example.File != "pdf.test.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "pdf.zhex" {
				t.Fatalf("pdf-doc pdf.test example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
		if example.ID == "modules/writer/main" {
			if example.File != "main.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "md.zhex" {
				t.Fatalf("writer example labels: file %q, modules %+v", example.File, example.Modules)
			}
			module, err := os.ReadFile(filepath.Join(root, "examples", "modules", "writer", "md.zhex"))
			if err != nil || example.Modules[0].Source != string(module) {
				t.Fatalf("writer module source drifted for %s: %v", example.ID, err)
			}
		}
		if example.ID == "modules/writer/writer.test" {
			if example.File != "writer.test.zhex" || len(example.Modules) != 1 || example.Modules[0].File != "md.zhex" {
				t.Fatalf("writer writer.test example labels: file %q, modules %+v", example.File, example.Modules)
			}
		}
	}
}

// TestModulesExampleCardRendersStackedSources pins the multi-file card: the
// entry file and its module render as labeled stacked sources, the command
// names the entry path, and both files publish for download.

func TestLoadExamplesRejectsBrokenProgram(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, spec := range exampleSpecs {
		filename := filepath.Join(root, "examples", spec.id+".zhex")
		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			t.Fatal(err)
		}
		source := "print(1)\n"
		if spec.id == "fibonacci" {
			source = "print(unknown)\n"
		}
		if err := os.WriteFile(filename, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		for _, file := range spec.files {
			if err := os.WriteFile(filepath.Join(filepath.Dir(filename), file), []byte("word helper() -> Int\n    1\n"), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := loadExamples(root); err == nil || !strings.Contains(err.Error(), "fibonacci.zhex") {
		t.Fatalf("broken example error = %v", err)
	}
}

func TestLoadExamplesRejectsNonzeroDeliberateExit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, spec := range exampleSpecs {
		filename := filepath.Join(root, "examples", spec.id+".zhex")
		if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
			t.Fatal(err)
		}
		source := "print(1)\n"
		if spec.id == "exit-status" {
			source = "console.exit(2)\n"
		}
		if err := os.WriteFile(filename, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		for _, file := range spec.files {
			if err := os.WriteFile(filepath.Join(filepath.Dir(filename), file), []byte("word helper() -> Int\n    1\n"), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := loadExamples(root); err == nil || !strings.Contains(err.Error(), "exit-status.zhex") {
		t.Fatalf("nonzero exit error = %v", err)
	}
}

// TestDemoSpecsAreWellFormedAndOnDisk pins the demos manifest: unique ids,
// every file on disk, each row grouped (a missing group fails the build —
// the page heads every distinct group, so a group-less row would render
// ungrouped), and each generated demo row carries its oracle stdout
// as Life frame output — a drifted row fails go test before the site build.
func TestDemoSpecsAreWellFormedAndOnDisk(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	seen := map[string]bool{}
	for _, spec := range demoSpecs {
		if spec.id == "" {
			t.Fatal("demo spec with empty id")
		}
		if seen[spec.id] {
			t.Fatalf("duplicate demo id %q", spec.id)
		}
		seen[spec.id] = true
		if spec.group == "" {
			t.Fatalf("demo %s: missing group", spec.id)
		}
		if !strings.HasSuffix(spec.file, ".zhex") {
			t.Fatalf("demo %s names non-source file %q", spec.id, spec.file)
		}
		if _, err := os.ReadFile(filepath.Join(root, "examples", spec.file)); err != nil {
			t.Fatalf("demo %s file: %v", spec.id, err)
		}
	}
	demos, err := loadDemos(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(demos) != len(demoSpecs) {
		t.Fatalf("got %d demos, want %d", len(demos), len(demoSpecs))
	}
	for i, demo := range demos {
		if demo.Group != demoSpecs[i].group {
			t.Fatalf("demo %s group %q, want %q", demo.ID, demo.Group, demoSpecs[i].group)
		}
		if !strings.HasPrefix(demo.Output, "Generation 0\n") || !strings.HasSuffix(demo.Output, "\n") {
			t.Fatalf("demo %s output is not Life frame output", demo.ID)
		}
		if demo.Stdin != "" {
			t.Fatalf("demo %s declared stdin %q; demos run without input", demo.ID, demo.Stdin)
		}
	}
}

// TestLoadAocRunsSolutionsBehindTheStatus pins the run-panel rule (#128)
// over the year-keyed manifest (#137): a non-empty status needs the day's
// sample file under aoc/<year>/samples, a part1 or solved day also needs its
// solution — which supplies Stdin's prefill and the Output oracle — and an
// empty or working day carries neither, so its door keeps the honest status
// line. The rows name 2023, and every path the loader derives lands under
// aoc/2023, proving the year generalization.
// emptyYear builds the synthetic manifest rows the loadAoc tests swap in:
// no titles, outlines, samples, or statuses beyond empty.
func emptyYear(year, days int) []aocSpec {
	specs := make([]aocSpec, days)
	for at := range specs {
		specs[at] = aocSpec{year: year, day: at + 1, status: "empty", kind: "text"}
	}
	return specs
}

func TestLoadAocRunsSolutionsBehindTheStatus(t *testing.T) {
	root := t.TempDir()
	write := func(name, contents string) {
		path := filepath.Join(root, "aoc", "2023", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("samples/day01.txt", "5\n")
	write("day01.zhex", "let n = text.to-int(read-line(\"\") try) try\nprint(n * 2)\n")
	write("samples/day02.txt", "7\n")
	write("day02.zhex", "print(1)\n")
	write("samples/day03.txt", "1\n")
	write("day03.zhex", "print(3)\n")

	original := aocSpecs
	defer func() { aocSpecs = original }()

	// All-empty statuses stay byte-empty over a fully stocked tree.
	allEmpty := emptyYear(2023, 25)
	aocSpecs = allEmpty
	days, err := loadAoc(root)
	if err != nil {
		t.Fatalf("empty manifest: %v", err)
	}
	if len(days) != 25 {
		t.Fatalf("got %d days, want 25", len(days))
	}
	for _, day := range days {
		if day.Year != 2023 || day.Stdin != "" || day.Output != "" || day.Wasm != "" || day.WasmNote != "" {
			t.Fatalf("day %d carries run-panel state behind an empty status: %+v", day.Day, day)
		}
		if day.OfficialURL != fmt.Sprintf("https://adventofcode.com/2023/day/%d", day.Day) {
			t.Fatalf("day %d official URL %q", day.Day, day.OfficialURL)
		}
	}

	// part1 and solved run the solution for the oracle; the sample becomes
	// the prefill and the stdin.
	specs := emptyYear(2023, 3)
	specs[0].status = "part1"
	specs[0].answers = []string{"10"}
	specs[1].status = "solved"
	specs[1].answers = []string{"1"}
	aocSpecs = specs
	days, err = loadAoc(root)
	if err != nil {
		t.Fatalf("stocked manifest: %v", err)
	}
	if days[0].Stdin != "5\n" || days[0].Output != "10\n" {
		t.Fatalf("day 1 stdin %q output %q; want sample prefill and oracle stdout", days[0].Stdin, days[0].Output)
	}
	if days[1].Output != "1\n" {
		t.Fatalf("day 2 output %q; want the solution's stdout", days[1].Output)
	}

	// A solved day without its sample fails, naming year and day.
	specs = emptyYear(2023, 3)
	specs[0].status = "part1"
	specs[0].answers = []string{"10"}
	specs[1].status = "solved"
	specs[1].answers = []string{"1"}
	specs[2].status = "solved"
	specs[2].answers = []string{"3"}
	aocSpecs = specs
	deleteDay := filepath.Join(root, "aoc", "2023", "samples", "day03.txt")
	if err := os.Remove(deleteDay); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "2023") || !strings.Contains(err.Error(), "day 3") || !strings.Contains(err.Error(), "sample") {
		t.Fatalf("missing sample error = %v", err)
	}

	// A part1 day without its solution fails, naming year and day.
	if err := os.WriteFile(deleteDay, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	specs[2].status = "part1"
	aocSpecs = specs
	removeDay := filepath.Join(root, "aoc", "2023", "day03.zhex")
	if err := os.Remove(removeDay); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "2023") || !strings.Contains(err.Error(), "day 3") || !strings.Contains(err.Error(), "solution") {
		t.Fatalf("missing solution error = %v", err)
	}

	// A broken solution fails the run, naming year and day.
	if err := os.WriteFile(removeDay, []byte("print(unknown)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "run aoc 2023 day 3") {
		t.Fatalf("broken solution error = %v", err)
	}

	// A working day needs the sample but not the solution.
	specs[2].status = "working"
	aocSpecs = specs
	days, err = loadAoc(root)
	if err != nil {
		t.Fatalf("working day without solution: %v", err)
	}
	if days[2].Stdin != "1\n" || days[2].Output != "" {
		t.Fatalf("working day stdin %q output %q; want sample only", days[2].Stdin, days[2].Output)
	}
}

// The review finding (F1): fenced days never run the wasm verify loop, so a
// wrong recorded answer reached the page unvalidated. Two pins: loadAoc
// compares the oracle stdout against the row's ExpectedAnswers line by line,
// and kind gets the same closed vocabulary validateSpec applies to examples.
// The live-manifest test runs the real corpus so any future answer drift
// fails the build instead of waiting for a human.
func TestLoadAocRejectsAnswersThatDriftFromTheOracle(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "aoc", "2023", "samples", "day01.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(root, "aoc", "2023", "day01.zhex")
	if err := os.WriteFile(path, []byte("print(10)\nprint(24)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	original := aocSpecs
	defer func() { aocSpecs = original }()

	// Matching answers (both parts, positionally) load fine.
	specs := emptyYear(2023, 1)
	specs[0].status = "solved"
	specs[0].answers = []string{"10", "24"}
	aocSpecs = specs
	if _, err := loadAoc(root); err != nil {
		t.Fatalf("matching answers: %v", err)
	}

	// A wrong part-1 answer fails the build loudly, naming year and day.
	specs[0].answers = []string{"11", "24"}
	aocSpecs = specs
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "2023") || !strings.Contains(err.Error(), "day 1") || !strings.Contains(err.Error(), "expected answer") {
		t.Fatalf("drifted part-1 answer error = %v", err)
	}

	// So does a wrong part-2 answer.
	specs[0].answers = []string{"10", "25"}
	aocSpecs = specs
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "part 2") {
		t.Fatalf("drifted part-2 answer error = %v", err)
	}

	// A part1/solved row without answers is unvalidated and rejected.
	specs[0].answers = nil
	aocSpecs = specs
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "expected answer") {
		t.Fatalf("missing answers error = %v", err)
	}
}

// TestLoadAocRejectsUnknownInputKinds mirrors validateSpec's closed kind
// vocabulary on the aoc rows (review finding F1, part 2).
func TestLoadAocRejectsUnknownInputKinds(t *testing.T) {
	original := aocSpecs
	defer func() { aocSpecs = original }()
	specs := emptyYear(2023, 1)
	specs[0].kind = "float"
	aocSpecs = specs
	if _, err := loadAoc(t.TempDir()); err == nil || !strings.Contains(err.Error(), "2023") || !strings.Contains(err.Error(), "day 1") || !strings.Contains(err.Error(), "kind must be none, int, or text") {
		t.Fatalf("unknown kind error = %v", err)
	}
}

// TestLiveAocRowsMatchTheOracle pins every real part1/solved manifest row to
// its ExpectedAnswers through the full loader, closing the fenced-day gap
// (review finding F1): the 2024 day-22 drift class now fails the build.
// A part1 row composes with the convention: its second answer line is the
// literal "pending" and the oracle prints "pending" for part 2, so straight
// positional line equality holds for every live row.
func TestLiveAocRowsMatchTheOracle(t *testing.T) {
	if testing.Short() {
		t.Skip("live oracle corpus")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil { // module resolution is cwd-relative
		t.Fatal(err)
	}
	defer func() { os.Chdir(original) }()
	days, err := loadAoc(".")
	if err != nil {
		t.Fatalf("live aoc manifest: %v", err)
	}
	for _, day := range days {
		if day.Status != "part1" && day.Status != "solved" {
			continue
		}
		if day.Output == "" {
			t.Errorf("aoc %d day %d: %s day has no oracle output", day.Year, day.Day, day.Status)
		}
	}
}

func TestArtifactHashTracksSourcesModulesAndCompiler(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, source string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.zhex", "use helper\nprint 1\n")
	write("helper.zhex", "# helper\n")
	write("other.zhex", "# other\n")
	base, err := artifactHash(filepath.Join(dir, "main.zhex"), "use helper\nprint 1\n", "fp")
	if err != nil {
		t.Fatal(err)
	}
	// The entry and its transitive module feed the hash; an unrelated
	// sibling does not.
	if same, err := artifactHash(filepath.Join(dir, "main.zhex"), "use helper\nprint 2\n", "fp"); err != nil || same == base {
		t.Fatalf("entry change did not change the hash: same=%v err=%v", same == base, err)
	}
	if mod, err := os.ReadFile(filepath.Join(dir, "helper.zhex")); err != nil {
		t.Fatal(err)
	} else {
		write("helper.zhex", "# helper changed\n")
		if changed, err := artifactHash(filepath.Join(dir, "main.zhex"), "use helper\nprint 1\n", "fp"); err != nil || changed == base {
			t.Fatalf("module change did not change the hash")
		}
		write("helper.zhex", string(mod))
	}
	if unrelated, err := artifactHash(filepath.Join(dir, "main.zhex"), "use helper\nprint 1\n", "fp"); err != nil || unrelated != base {
		t.Fatalf("hash is unstable with unchanged inputs")
	}
	write("other.zhex", "# other changed\n")
	if same, err := artifactHash(filepath.Join(dir, "main.zhex"), "use helper\nprint 1\n", "fp"); err != nil || same != base {
		t.Fatalf("unrelated sibling changed the hash")
	}
}

func TestCompilerFingerprintTracksWasmSourcesAndSkipsNonWasm(t *testing.T) {
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, path := range []string{"internal/lang", "internal/lang/std", "internal/lang/testdata", "internal/wasm", "internal/zhexrt", "tools/site-data"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{
		"internal/lang/wat.go",
		"internal/lang/native.go",
		"internal/lang/catalog.md",
		"internal/lang/wat_test.go",
		"internal/lang/std/math.zhex",
		"internal/lang/testdata/case.go",
		"internal/wasm/compile.go",
		"internal/wasm/compile_test.go",
		"internal/zhexrt/int.go",
		"tools/site-data/wasm_cache.go",
		"tools/site-data/specs.go",
		"tools/site-data/roadmap.go",
		"tools/site-data/highlight.go",
	} {
		write(rel, "v1\n")
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(original)

	base, err := compilerFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"internal/zhexrt/int.go",
		"internal/lang/catalog.md",
		"internal/lang/native.go",
		"internal/lang/wat_test.go",
		"internal/lang/testdata/case.go",
		"internal/wasm/compile_test.go",
		"tools/site-data/specs.go",
		"tools/site-data/roadmap.go",
		"tools/site-data/highlight.go",
	} {
		write(rel, "v2\n")
		got, err := compilerFingerprint()
		if err != nil {
			t.Fatal(err)
		}
		if got != base {
			t.Fatalf("changing non-Wasm file %s invalidated compilerFingerprint", rel)
		}
		write(rel, "v1\n")
	}
	for _, rel := range []string{
		"internal/lang/wat.go",
		"internal/lang/std/math.zhex",
		"internal/wasm/compile.go",
		"tools/site-data/wasm_cache.go",
	} {
		write(rel, "v2\n")
		got, err := compilerFingerprint()
		if err != nil {
			t.Fatal(err)
		}
		if got == base {
			t.Fatalf("changing Wasm-relevant file %s did not invalidate compilerFingerprint", rel)
		}
		write(rel, "v1\n")
	}
}

func TestRunWasmJobsDeterministicAndCachesHits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cachedName := "cached.wasm"
	cachedPath := filepath.Join(dir, cachedName)
	if err := os.WriteFile(cachedPath, []byte("wasm"), 0o644); err != nil {
		t.Fatal(err)
	}
	cachedHash, err := artifactHash("examples/cached.zhex", "print(0)\n", "fp")
	if err != nil {
		t.Fatal(err)
	}
	cache := &wasmCache{
		dir:     dir,
		fp:      "fp",
		entries: map[string]cacheEntry{cachedName: {Hash: cachedHash}},
		current: map[string]bool{},
	}
	var order []string
	var compiled atomic.Int64
	jobs := []wasmJob{
		{name: cachedName, path: "examples/cached.zhex", source: "print(0)\n", label: "cached", apply: func(note string) error {
			order = append(order, "cached:"+note)
			return nil
		}},
		{name: "a.wasm", path: "examples/a.zhex", source: "print(1)\n", label: "a", apply: func(note string) error {
			order = append(order, "a:"+note)
			return nil
		}},
		{name: "b.wasm", path: "examples/b.zhex", source: "print(2)\n", label: "b", apply: func(note string) error {
			order = append(order, "b:"+note)
			return nil
		}},
	}
	err = cache.runWasmJobs(jobs, func(_, name, _, _, _ string) (string, error) {
		compiled.Add(1)
		if name == "a.wasm" {
			return "fence-a", nil
		}
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Load() != 2 || cache.rebuilt != 2 || cache.total != 3 {
		t.Fatalf("compiled=%d rebuilt=%d total=%d, want 2/2/3", compiled.Load(), cache.rebuilt, cache.total)
	}
	if want := []string{"cached:", "a:fence-a", "b:"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("apply order = %v, want %v", order, want)
	}
	if cache.entries["a.wasm"].Note != "fence-a" {
		t.Fatalf("entry a note = %q, want fence-a", cache.entries["a.wasm"].Note)
	}
	failCache := &wasmCache{dir: t.TempDir(), fp: "fp", entries: map[string]cacheEntry{}, current: map[string]bool{}}
	err = failCache.runWasmJobs([]wasmJob{
		{name: "first.wasm", path: "examples/first.zhex", source: "1\n", label: "first", apply: func(string) error { return nil }},
		{name: "second.wasm", path: "examples/second.zhex", source: "2\n", label: "second", apply: func(string) error { return nil }},
	}, func(_, name, _, _, _ string) (string, error) {
		return "", os.ErrPermission
	})
	if err != os.ErrPermission {
		t.Fatalf("got err %v, want os.ErrPermission", err)
	}
}

func TestUseLineReadsOnlyImportStatements(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"use math":                     "math",
		"  use math  ":                 "math",
		"use math # helpers":           "math",
		"use math#helpers":             "math",
		"use ui/screen as scr":         "ui/screen",
		"use ui / screen needs file":   "ui/screen",
		"use pkg as p needs net, file": "pkg",
		"# use math":                   "",
		"print \"use x\"":              "",
		"use":                          "",
		"use foo bar":                  "",
	} {
		if got := useLine(line); got != want {
			t.Fatalf("useLine(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestArtifactHashTracksCommentedTransitiveImports(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := "use helper # public words\nprint(helper.answer())\n"
	for name, text := range map[string]string{
		"main.zhex":   source,
		"helper.zhex": "use nested# implementation\nword answer() -> Int\n    nested.answer()\n",
		"nested.zhex": "word answer() -> Int\n    1\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "main.zhex")
	before, err := artifactHash(path, source, "fp")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested.zhex"), []byte("word answer() -> Int\n    2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := artifactHash(path, source, "fp")
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("changing a module imported beside a comment did not invalidate the artifact")
	}
}

// The oracle check compares the oracle's lines with the recorded answers but
// never looked at the status: a solved row could record "pending" for part 2
// and still render as solved. Only a part1 row may carry it.
func TestLoadAocRejectsPendingAnswerOnASolvedDay(t *testing.T) {
	root := t.TempDir()
	write := func(name, contents string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("aoc/2023/samples/day01.txt", "5\n")
	write("aoc/2023/day01.zhex", "print(10)\nprint(\"pending\")\n")

	original := aocSpecs
	defer func() { aocSpecs = original }()
	specs := emptyYear(2023, 1)
	specs[0].answers = []string{"10", "pending"}
	aocSpecs = specs

	specs[0].status = "solved"
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "2023") || !strings.Contains(err.Error(), "day 1") || !strings.Contains(err.Error(), "pending") {
		t.Fatalf("solved day recording a pending answer was accepted: %v", err)
	}
	specs[0].status = "part1"
	if _, err := loadAoc(root); err != nil {
		t.Fatalf("part1 day recording a pending answer is the honest convention: %v", err)
	}
}

// A missing imported module is the compiler's to report: hashing must not
// fail first with a bare read error, or the checker's own diagnostic never
// appears. The absent file stays out of the hash, so one that appears later
// still invalidates the artifact.
func TestWasmCacheLetsTheCompilerReportAMissingModule(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.zhex")
	source := "use missing\nprint(missing.answer())\n"
	before, err := artifactHash(path, source, "fp")
	if err != nil {
		t.Fatalf("hashing a source whose module is absent: %v", err)
	}
	cache := &wasmCache{dir: dir, fresh: true, entries: map[string]cacheEntry{}, current: map[string]bool{}, fp: "fp"}
	_, err = cache.compile("main.wasm", path, source, "example main.zhex")
	if err == nil || !strings.Contains(err.Error(), `module "missing" not found`) || strings.Contains(err.Error(), "no such file") {
		t.Fatalf("missing module error = %v; want the compiler's own diagnostic", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "missing.zhex"), []byte("word answer() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := artifactHash(path, source, "fp")
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("a module appearing later did not change the hash")
	}
}

// An example deleted or newly fenced keeps its old .wasm in the artifact dir
// forever without this, and the verify step then fails the build on the stale
// artifact until someone deletes it by hand. Only artifacts go: anything else
// in the dir is not this tool's to remove.
func TestWasmCachePrunesArtifactsOutsideTheCurrentSet(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"kept.wasm", "deleted-example.wasm", "newly-fenced.wasm", ".manifest.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cache := &wasmCache{dir: dir, current: map[string]bool{"kept.wasm": true}}
	if err := cache.prune(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	// os.ReadDir sorts: the survivors are the kept artifact and the one file
	// this tool never wrote.
	if strings.Join(names, " ") != "kept.wasm notes.txt" {
		t.Fatalf("artifact dir holds %v after pruning; want kept.wasm and notes.txt only", names)
	}
}

// The manifest is the cache's bookkeeping, not a site asset: it used to sit
// inside the artifact dir under site/public/, where Astro copied it into the
// published site. It is written outside that dir, and the production path
// stays under site/, outside site/public/, and gitignored.
func TestWasmManifestStaysOutOfThePublishedTree(t *testing.T) {
	// newWasmCache fingerprints the compiler packages, which sit at the repo
	// root, not under this package's directory.
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(original)

	dir := t.TempDir()
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	cache, err := newWasmCache(dir, manifest)
	if err != nil {
		t.Fatal(err)
	}
	cache.entries["hello.wasm"] = cacheEntry{Hash: "h"}
	if err := cache.save(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("artifact dir holds %v (%v); the manifest belongs outside it", entries, err)
	}
	if _, err := os.Stat(manifest); err != nil {
		t.Fatalf("manifest was not written where it was told: %v", err)
	}
	reloaded, err := newWasmCache(dir, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if entry, ok := reloaded.entries["hello.wasm"]; !ok || entry.Hash != "h" {
		t.Fatalf("saved manifest did not reload: %+v", reloaded.entries)
	}
	if !strings.HasPrefix(wasmManifestPath, "site/") || strings.HasPrefix(wasmManifestPath, "site/public/") {
		t.Fatalf("wasm manifest path %q must sit under site/ but outside site/public/", wasmManifestPath)
	}
	ignore, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ignore), "/"+wasmManifestPath+"\n") {
		t.Fatalf(".gitignore has no /%s entry", wasmManifestPath)
	}
}

func TestLoadAocRunsAndHighlightsCompanionTestFile(t *testing.T) {
	root := t.TempDir()
	write := func(name, contents string) {
		path := filepath.Join(root, "aoc", "2026", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("samples/day01.txt", "5\n")
	write("helper.zhex", "word double(n: Int) -> Int\n    n * 2\n")
	write("day01.zhex", "use helper\n\nword double(n: Int) -> Int\n    helper.double(n)\n\nword main()\n    let line = read-line(\"\") catch \"0\"\n    let n = text.to-int(line) catch 0\n    print(double(n))\n")
	write("day01.test.zhex", "use day01\n\nword test-double()\n    check.equal(day01.double(5), 10)\n")
	write("samples/day02.txt", "1\n")
	write("day02.zhex", "print(1)\n")

	original := aocSpecs
	defer func() { aocSpecs = original }()

	specs := emptyYear(2026, 2)
	specs[0].status = "solved"
	specs[0].answers = []string{"10"}
	specs[1].status = "solved"
	specs[1].answers = []string{"1"}
	aocSpecs = specs

	days, err := loadAoc(root)
	if err != nil {
		t.Fatalf("loadAoc with companion test: %v", err)
	}
	if days[0].TestFile != "day01.test.zhex" {
		t.Fatalf("day 1 TestFile = %q, want day01.test.zhex", days[0].TestFile)
	}
	if !strings.Contains(days[0].TestCode, "test-double") || !strings.Contains(days[0].TestCode, `class="tok-keyword"`) {
		t.Fatalf("day 1 TestCode not highlighted: %q", days[0].TestCode)
	}
	wantOut := "PASS aoc/2026/day01.test.zhex :: test-double\n1 tests: 1 passed, 0 failed\n"
	if days[0].TestOutput != wantOut {
		t.Fatalf("day 1 TestOutput = %q, want %q", days[0].TestOutput, wantOut)
	}
	// Day 2 has no companion test file and loads cleanly with empty test fields.
	if days[1].TestFile != "" || days[1].TestCode != "" || days[1].TestOutput != "" {
		t.Fatalf("day 2 without test file populated test fields: %+v", days[1])
	}

	// A failing companion test fails loadAoc loudly, naming year, day, and test.
	write("day01.test.zhex", "use day01\n\nword test-double()\n    check.equal(day01.double(5), 99)\n")
	if _, err := loadAoc(root); err == nil || !strings.Contains(err.Error(), "2026") || !strings.Contains(err.Error(), "day 1") || !strings.Contains(err.Error(), "test-double") {
		t.Fatalf("failing companion test error = %v", err)
	}
}

// One program's environment changes stay with that program, and a program
// past the limit stops the build instead of hanging it.
func TestRunBoundedRestoresTheEnvironmentAndBoundsTheRun(t *testing.T) {
	t.Setenv("ZHEX_SITE_PROBE", "before")
	if err := runBounded("zhex run examples/probe.zhex", func() error {
		_ = os.Setenv("ZHEX_SITE_PROBE", "changed")
		return os.Setenv("ZHEX_SITE_ADDED", "1")
	}); err != nil || os.Getenv("ZHEX_SITE_PROBE") != "before" || os.Getenv("ZHEX_SITE_ADDED") != "" {
		t.Fatalf("environment after the run: probe %q, added %q, err %v", os.Getenv("ZHEX_SITE_PROBE"), os.Getenv("ZHEX_SITE_ADDED"), err)
	}
	// A failing run still puts the environment back and keeps its error.
	err := runBounded("zhex run examples/probe.zhex", func() error {
		_ = os.Setenv("ZHEX_SITE_PROBE", "changed")
		return errors.New("boom")
	})
	if err == nil || err.Error() != "boom" || os.Getenv("ZHEX_SITE_PROBE") != "before" {
		t.Fatalf("failing run: err %v, probe %q; want boom and the earlier value", err, os.Getenv("ZHEX_SITE_PROBE"))
	}

	savedTimeout, savedStop := exampleTimeout, stopBuild
	t.Cleanup(func() { exampleTimeout, stopBuild = savedTimeout, savedStop })
	exampleTimeout = 20 * time.Millisecond
	stopped := make(chan int, 1)
	release := make(chan struct{})
	stopBuild = func(code int) {
		stopped <- code
		close(release)
	}
	if err := runBounded("zhex run examples/spin.zhex", func() error {
		<-release
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-stopped:
		if code != 1 {
			t.Fatalf("a program past the limit stopped the build with %d, want 1", code)
		}
	default:
		t.Fatal("a program past the limit must stop the build")
	}
}

// A string may end at the end of the source, even right after an escape:
// highlighting reads it as one token and never indexes past the source.
func TestHighlightKeepsEscapedStringsWhole(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ source, want string }{
		{`"a\"b"`, `<span class="tok-string">&#34;a\&#34;b&#34;</span>`},
		{`"a\\`, `<span class="tok-string">&#34;a\\</span>`},
		{`"plain`, `<span class="tok-string">&#34;plain</span>`},
	} {
		if got := string(highlight(tc.source)); got != tc.want {
			t.Errorf("highlight(%q) = %s; want %s", tc.source, got, tc.want)
		}
	}
}

func TestRunPoolDeterministicAndSerializesEnvLoad(t *testing.T) {
	t.Parallel()
	var parallelActive atomic.Int64
	var serialSawParallel atomic.Bool
	got := make([]int, 8)
	err := runPool(len(got), func(i int) bool {
		return i == 2 || i == 6
	}, func(i int) error {
		if i == 2 || i == 6 {
			if parallelActive.Load() != 0 {
				serialSawParallel.Store(true)
			}
		} else {
			parallelActive.Add(1)
			defer parallelActive.Add(-1)
		}
		got[i] = i * 10
		if i == 3 || i == 5 {
			return fmt.Errorf("err-%d", i)
		}
		return nil
	})
	if err == nil || err.Error() != "err-3" {
		t.Fatalf("runPool error = %v, want lowest-index err-3", err)
	}
	if serialSawParallel.Load() {
		t.Fatal("serial item ran concurrently with parallel pool")
	}
	if want := []int{0, 10, 20, 30, 40, 50, 60, 70}; !reflect.DeepEqual(got, want) {
		t.Fatalf("runPool outputs = %v, want %v", got, want)
	}

	dir := t.TempDir()
	entry := filepath.Join(dir, "main.zhex")
	helper := filepath.Join(dir, "helper.zhex")
	if err := os.WriteFile(helper, []byte("env.load(\".env\") try\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !usesEnvLoad(entry, "use helper\nprint(1)\n") {
		t.Fatal("usesEnvLoad missed transitive env.load in sibling module")
	}
	if usesEnvLoad(entry, "print(1)\n") {
		t.Fatal("usesEnvLoad falsely flagged pure program")
	}
}
