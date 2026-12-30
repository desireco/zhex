package lang

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExamples(t *testing.T) {
	cases := []struct {
		name, input, want string
		args              []string
		wantErr           string
		exited            bool
		exitCode          int
		wantStderr        string // console.fail output, checked when non-empty
		tempFixture       string // written to a temp file appended to args
	}{
		{name: "partials", want: "12\n12\n12\n1\n1\n12\naDa\n7\n1\n8\ntext-to-int\n3\n"},
		{name: "calls", want: "Hello, Ada\nHello, Grace\n3\n3\n7\n2\n1\n3\n"},
		{name: "word-defaults", want: "Hello Grace\ndefault ran\nHello Ada\n1\n1\n"},
		{name: "line-filter", want: "shipped: inv-1042, inv-1044\n"},
		{name: "score-report", want: "Ada: 36 / Grace: 9 / Lin: 41 / Nancy: 23\npassing: 3 of 4\ntotal: 100\nfirst above 40: 41\nsomeone is above 40, but not everyone\n"},
		{name: "sorting", want: "Grace: 23\nNancy: 23\nAda: 41\nLin: 41\nsource unchanged: Ada: 41\nsorted: apple, fig, pear\n"},
		{name: "file-write", want: "Save failed: file-write\nNothing was written; the report stays in memory.\nIn-memory report:\ninvoices: 2\ncredits: 7\n\n"},
		{name: "paths", want: "/tmp/zhex-out/june/invoices.csv\n/tmp/zhex-out/june\ninvoices.csv\n.csv\n/var/run/state.json\n/tmp/archive/old.csv\n"},
		{name: "collatz", want: "1: 0\n2: 1\n3: 7\n4: 2\n5: 5\n6: 8\n7: 16\n8: 3\n9: 19\n"},
		// file-work takes a base folder as its first argument and removes the
		// zhex-work tree it creates, so the output is deterministic.
		{name: "file-work", args: []string{filepath.Join(t.TempDir(), "base")}, want: "work folder: credits.txt, invoices.txt\ninvoices.txt: 12 bytes\nvolume still has space\nwork folder removed\n"},
		{name: "file-work", wantErr: "argument-missing"},
		// env-config writes its own .env fixture into the base folder and
		// removes it, so the output is deterministic.
		{name: "env-config", args: []string{filepath.Join(t.TempDir(), "base")}, want: "title: Weekly status\nmode: set but empty\nlimit: not in the file\nreport configured\n"},
		{name: "bytes", want: "length: 24\nfirst byte: 137\nsignature: 89504e470d0a1a0a\ntrue\nsize: 640 by 480\nsha256: e506e2cfd9f9c82f4698bf0a6cdf610c2d951c8db20f372bbd1c77b528948a64\nbase64: iVBORw0KGgoAAAANSUhEUgAAAoAAAAHg\ntrue\nrejected: base64 input contains an invalid character at offset 3\nusing 0 bytes instead\n"},
		{name: "event-stream", want: ": keep-alive\n\ndata: Hello\n\nevent: usage\nid: 2\ndata: {\"tokens\":7}\n\ndata: two\ndata: lines\n\ndata: [DONE]\n\n--- read back ---\nmessage: Hello\nusage: {\"tokens\":7}\nmessage: two / lines\n"},
		{name: "cleanup", args: []string{filepath.Join(t.TempDir(), "base")}, want: "running backup\nrunning report\njob file closed\nlock released\njobs done: 2\n"},
		{name: "cleanup", wantErr: "argument-missing"},
		{name: "run-command", want: "sort: exit code 0\n  apple\n  fig\n  pear\ngo frobnicate: exit code 2\n  go frobnicate: unknown command\nslow command: timed out\nzhex-no-such-program: did not run (process-run)\n"},
		{name: "mini-agent", want: "user: Put these in order: pear, apple, fig\nI will sort them.\n[running sort]\nIn order: apple, fig, pear.\n"},
		{name: "temporal", want: "2024-03-10T12:00:00-04:00[America/New_York]\n2024-03-10T13:00:00-04:00[America/New_York]\n"},
		{name: "json-config", want: "3\ntrue\n{\"retries\":3,\"verbose\":true}\n"},
		{name: "json-tree", want: "nodes: 12\nservice = ingest\nretries = 1.5e1\nendpoints = list of 4\nflags = object of 1\n{\"service\":\"ingest\",\"retries\":1.5e1,\"endpoints\":[\"primary\",443,null,{\"host\":\"db\",\"port\":5432}],\"flags\":{\"dry-run\":true}}\n"},
		{name: "xml-config", want: "ingest\n3\ntrue\n2\ndb:5432\nowner unset\n"},
		{name: "maps", want: "1\n3\nAda: 11\nMorgan has no score\nAda: 11\nGrace: 9\nNancy: 23\n4\n4\n"},
		{name: "life", want: "Generation 0\n.......\n.......\n...#...\n....#..\n..###..\n.......\n.......\nGeneration 1\n.......\n.......\n.......\n..#.#..\n...##..\n...#...\n.......\nGeneration 2\n.......\n.......\n.......\n....#..\n..#.#..\n...##..\n.......\nGeneration 3\n.......\n.......\n.......\n...#...\n....##.\n...##..\n.......\nGeneration 4\n.......\n.......\n.......\n....#..\n.....#.\n...###.\n.......\n"},
		{name: "edit-distance", want: "kitten → sitting: 3\nempty → abc: 3\ncafé → cafe: 1\n"},
		{name: "choices", want: "running\nCould not start: network unavailable\n7\n0\n"},
		{
			name:  "adventure",
			input: "east\ntake matches\nwest\nnorth\ntake oil\ninventory\nup\nlight\n",
			want:  "The Quiet Lighthouse\nLight the brass lamp at the top of the tower.\nCourtyard\nSalt wind sweeps the stone yard. The lighthouse door stands north; a weathered shed lies east.\nExits: east, north.\n> Weathered Shed\nOars, coiled rope, and a salt-dusted bench crowd the walls. The courtyard is back to the west.\nYou see: matches.\nExits: west.\n> Taken: matches.\n> Courtyard\nSalt wind sweeps the stone yard. The lighthouse door stands north; a weathered shed lies east.\nExits: east, north.\n> Stone Hall\nA narrow hall smelling of sea air and lamp oil. Stairs climb up to the lantern room; the courtyard is south.\nYou see: oil.\nExits: south, up.\n> Taken: oil.\n> Carrying: matches, oil.\n> Lantern Room\nTall panes of glass look out over dark water. The great brass lamp waits at the center; stairs lead down.\nExits: down.\n> Oil fills the basin. The match catches, and a steady beam sweeps across the dark water.\nYou win.\n",
		},
		{
			name:  "adventure",
			input: "help\nwest\nnorth\nup\nlight\ndown\ntake oil\ndrop oil\ntake oil\nxyzzy\nquit\n",
			want:  "The Quiet Lighthouse\nLight the brass lamp at the top of the tower.\nCourtyard\nSalt wind sweeps the stone yard. The lighthouse door stands north; a weathered shed lies east.\nExits: east, north.\n> Commands: go <dir>, look, take <item>, drop <item>, inventory, light, help, quit.\n> You cannot go west from here.\n> Stone Hall\nA narrow hall smelling of sea air and lamp oil. Stairs climb up to the lantern room; the courtyard is south.\nYou see: oil.\nExits: south, up.\n> Lantern Room\nTall panes of glass look out over dark water. The great brass lamp waits at the center; stairs lead down.\nExits: down.\n> The brass lamp is dry. You need oil.\n> Stone Hall\nA narrow hall smelling of sea air and lamp oil. Stairs climb up to the lantern room; the courtyard is south.\nYou see: oil.\nExits: south, up.\n> Taken: oil.\n> Dropped: oil.\n> Taken: oil.\n> Unknown command: xyzzy. Type help for commands.\n> You leave the lighthouse dark.\n",
		},
		{name: "records", want: "Ada, age 36\n(cols: 80, rows: 24)\n80\ntrue\n"},
		{name: "collections", want: "3\nGrace\n3\n0: Ada\ncollection-iterating\n1: Grace\ncollection-iterating\n2: Lin\ncollection-iterating\n2\nLin\n4\n4\n3\n2\n2\n1\n1:b\nx=1\n2\ntext-to-int\n0\n3\n20\n60\n5\n20\n100\nyes\n0\n2:b\n1:a\n3\n20\n60\n2:b\n3\n3\n1\n5\n0,0: 1\n0,1: 2\n0,2: 3\n1,0: 4\n1,1: 5\n1,2: 6\n6\n7\n12\n2\nGrace\n2\n"},
		{name: "composition", want: "32\n32\n32\n32\n33\n"},
		{name: "with-blocks", want: "he\n3\n"},
		{name: "slug", input: "Small words. Big ideas!\n", want: "small-words-big-ideas\n"},
		{name: "slug", input: "It's  Déjà vu\n\nTwo\n", want: "its-déjà-vu\n\ntwo\n"},
		{name: "slug", input: "", want: ""},
		{name: "exit-status", input: "0\n", want: "Exit status (0..255): Exiting with status 0\n", exited: true, exitCode: 0},
		{name: "exit-status", input: "oops\n", want: "Exit status (0..255): Invalid status: text-to-int\n", exited: true, exitCode: 2},
		{name: "exit-status", input: "256\n", want: "Exit status (0..255): Status must be from 0 to 255.\n", exited: true, exitCode: 2},
		{name: "recovery", want: "That is not a whole number. I'll use 3 retries.\nRetries: 3\n"},
		{name: "hello", input: "Ada\n", want: "Your name: Hello, Ada!\n"},
		{name: "hello", input: "\n", want: "Your name: Hello, !\n"},
		{name: "hello", input: " Ada \r\n", want: "Your name: Hello,  Ada !\n"},
		{name: "hello", input: "Ada", want: "Your name: Hello, Ada!\n"},
		{name: "fizzbuzz", input: "15\n", want: "FizzBuzz up to (1..10000): 1\n2\nFizz\n4\nBuzz\nFizz\n7\n8\nFizz\nBuzz\n11\nFizz\n13\n14\nFizzBuzz\n"},
		{name: "fizzbuzz", input: "1\n", want: "FizzBuzz up to (1..10000): 1\n"},
		{name: "fizzbuzz", input: "0\n", want: "FizzBuzz up to (1..10000): Enter a number from 1 to 10000.\n"},
		{name: "fibonacci", input: "0\n", want: "Fibonacci index (0..92): 0\n"},
		{name: "fibonacci", input: "1\n", want: "Fibonacci index (0..92): 1\n"},
		{name: "fibonacci", input: "2\n", want: "Fibonacci index (0..92): 1\n"},
		{name: "fibonacci", input: "10\n", want: "Fibonacci index (0..92): 55\n"},
		{name: "fibonacci", input: "92\n", want: "Fibonacci index (0..92): 7540113804746346429\n"},
		{name: "fibonacci", input: "93\n", want: "Fibonacci index (0..92): Enter an index from 0 to 92.\n"},
		{name: "gcd", input: "48\n18\n", want: "First number: Second number: 6\n"},
		{name: "gcd", input: "0\n0\n", want: "First number: Second number: 0\n"},
		{name: "gcd", input: "-4\n18\n", want: "First number: Second number: Enter two nonnegative integers.\n"},
		{name: "times-table", input: "7\n", want: "Table for: 7 x 1 = 7\n7 x 2 = 14\n7 x 3 = 21\n7 x 4 = 28\n7 x 5 = 35\n7 x 6 = 42\n7 x 7 = 49\n7 x 8 = 56\n7 x 9 = 63\n7 x 10 = 70\n"},
		{name: "times-table", input: "12\n", want: "Table for: 12 x 1 = 12\n12 x 2 = 24\n12 x 3 = 36\n12 x 4 = 48\n12 x 5 = 60\n12 x 6 = 72\n12 x 7 = 84\n12 x 8 = 96\n12 x 9 = 108\n12 x 10 = 120\n"},
		{name: "times-table", input: "0\n", want: "Table for: Enter a number from 1 to 12.\n"},
		{name: "times-table", input: "13\n", want: "Table for: Enter a number from 1 to 12.\n"},
		{name: "factorial", input: "0\n", want: "Factorial of (0..20): 1\n"},
		{name: "factorial", input: "1\n", want: "Factorial of (0..20): 1\n"},
		{name: "factorial", input: "5\n", want: "Factorial of (0..20): 120\n"},
		{name: "factorial", input: "20\n", want: "Factorial of (0..20): 2432902008176640000\n"},
		{name: "factorial", input: "-1\n", want: "Factorial of (0..20): Enter a number from 0 to 20.\n"},
		{name: "factorial", input: "21\n", want: "Factorial of (0..20): Enter a number from 0 to 20.\n"},
		{name: "palindrome", input: "racecar\n", want: "Text to check: Palindrome\n"},
		{name: "palindrome", input: "abba\n", want: "Text to check: Palindrome\n"},
		{name: "palindrome", input: "été\n", want: "Text to check: Palindrome\n"},
		{name: "palindrome", input: "\n", want: "Text to check: Palindrome\n"},
		{name: "palindrome", input: "hello\n", want: "Text to check: Not a palindrome\n"},
		{name: "palindrome", input: "Racecar\n", want: "Text to check: Not a palindrome\n"},
		// text-stats fixture: 3 lines, 11 words, 64 runes (61 letters, spaces,
		// and punctuation plus 3 newlines; "café" shows rune-safe counting).
		{name: "text-stats", args: []string{"../../examples/text-stats-sample.txt"}, want: "3 lines  11 words  64 chars\n"},
		{name: "text-stats", args: []string{"../../examples/text-stats-sample.txt", "upper"}, want: "ZHEX COUNTS WORDS, LINES, AND CHARACTERS.\nTHE CAFÉ IS OPEN!\nBYE\n"},
		{name: "text-stats", wantErr: "argument-missing"},
		{name: "text-stats", args: []string{"../../examples/no-such-file.txt"}, wantErr: "file-open"},
		// filter is the line-filter tool: literal case-sensitive substring
		// match, matching lines verbatim, usage on wrong arg count, and the
		// natural Error for a missing file.
		{name: "filter", tempFixture: "alpha one\nBeta two\ngamma alpha\nplain\nALPHA three\n", args: []string{"alpha"}, want: "alpha one\ngamma alpha\n"},
		{name: "filter", tempFixture: "alpha one\nBeta two\ngamma alpha\nplain\nALPHA three\n", args: []string{"ALPHA"}, want: "ALPHA three\n"},
		{name: "filter", tempFixture: "alpha one\n", args: []string{"zzz"}, want: ""},
		{name: "filter", args: []string{"alpha"}, exited: true, exitCode: 1, wantStderr: "usage: zhex run filter.zhex <pattern> <file>\n"},
		{name: "filter", args: []string{"alpha", "../../examples/no-such-file.txt"}, wantErr: "file-open"},
		{name: "modules/main", input: "48\n18\n", want: "First number: Second number: 30\n6\n144\n"},
		{name: "modules/main", input: "0\n5\n", want: "First number: Second number: Enter two positive integers.\n"},
		// math.test uses discovered word test-*() + built-in check.* assertions.
		{name: "modules/math.test", want: "PASS test-gcd\nPASS test-abs\nPASS test-to-int-fallback\nPASS test-min-input\n"},
		{name: "modules/md-report/main", want: "## Weekly status \\& latency\n\nThree services reported\\; nothing is down\\.\n\n| service            | region   | latency |\n| ------------------ | -------- | ------- |\n| edge\\-cache        | eu\\-west | 12 ms   |\n| search\\-api \\(v2\\) | eu\\-west | 41 ms   |\n| auth               | us\\-east | 87 ms   |\n\n- no renderer\n- no template engine\\, just words\n\n[CommonMark](https://commonmark.org/help)\n\n```zhex\nlet title = md.heading(2, \"Weekly\")\nflow `inline code`\n    text.upper\n```\n"},
		// html-page composes the html sibling module: escaped text by
		// default, markup through element and one deliberate html.raw,
		// and a rejected javascript: link target.
		{name: "modules/html-page/main", want: "<!DOCTYPE html>\n<html>\n<head>\n<title>Zhex services — café &amp; &lt;status&gt;</title>\n</head>\n<body>\n<p>Everything below is escaped unless it arrives through html.raw.</p>\n<ul class=\"status &#34;live&#34; &amp; &lt;fresh&gt;\">\n<li>api: 2 ms</li>\n<li>web: 9 ms</li>\n<li>db: 41 ms &amp; &lt;degraded&gt;</li>\n</ul>\n<hr>\n<a href=\"https://example.io/zhex\">project home</a> / (link rejected: javascript: is not an allowed scheme)\n</body>\n</html>\n"},
		// epub-book assembles a two-chapter EPUB through the epub and zip
		// sibling modules; epub.test pins the XML parts and archive bytes,
		// zip.test pins CRC32 vectors and archive bytes.
		{name: "modules/epub-book/main", want: "chapters: 2\nbook bytes: 2644\nmimetype first: 97\n"},
		{name: "modules/epub-book/epub.test", want: "PASS test-utf8-vectors\nPASS test-container-xml\nPASS test-content-opf\nPASS test-nav-xhtml\nPASS test-chapter-xhtml\nPASS test-book-archive\n"},
		{name: "modules/epub-book/zip.test", want: "PASS test-crc32-vectors\nPASS test-single-entry-archive\nPASS test-multi-entry-archive\nPASS test-empty-edges\n"},
		// site-gen composes json.parse frontmatter, md.zhex, html.zhex, and Buffer
		// to build a folder of Markdown posts into static HTML pages and an index.
		{name: "modules/site-gen/main", want: "built 3 files: index.html, escaping.html, small-words.html\n--- index.html ---\n<!DOCTYPE html>\n<html>\n<head>\n<title>Field Notes</title>\n</head>\n<body>\n<header>\n<h1>Field Notes</h1>\n<p>Small words, static HTML.</p>\n</header>\n<ul class=\"posts\">\n<li><a href=\"escaping.html\">Static HTML &amp; &lt;escaping&gt;</a> <span class=\"date\">2026-12-28</span> <p>One rule: escaped unless raw.</p></li>\n<li><a href=\"small-words.html\">Why small words scale</a> <span class=\"date\">2026-12-20</span> <p>Checked composition keeps programs readable.</p></li>\n</ul>\n</body>\n</html>\n"},
		{name: "modules/site-gen/site.test", want: "PASS test-parse-page\nPASS test-parse-errors\nPASS test-render-escaping-and-order\nPASS test-build-folder-in-memory\nPASS test-build-folder-write-failure\n"},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprintf("%s/%d", tc.name, i), func(t *testing.T) {
			path := "../../examples/" + tc.name + ".zhex"
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// Modules resolve as sibling files next to the program, the
			// same rule the CLI applies; single-file examples never call it.
			dir := filepath.Dir(path)
			resolve := func(name string) (ModuleSource, bool) {
				source, err := os.ReadFile(filepath.Join(dir, name+".zhex"))
				if err != nil {
					return ModuleSource{}, false
				}
				return ModuleSource{Path: filepath.Join(dir, name+".zhex"), Source: string(source)}, true
			}
			var out bytes.Buffer
			args := tc.args
			if tc.tempFixture != "" {
				fixture := filepath.Join(t.TempDir(), "fixture.txt")
				if err := os.WriteFile(fixture, []byte(tc.tempFixture), 0o644); err != nil {
					t.Fatal(err)
				}
				args = append(args, fixture)
			}
			var stderr bytes.Buffer
			if strings.HasSuffix(path, ".test.zhex") {
				suite, cerr := CompileTestFile(path, string(src), resolve)
				if cerr != nil {
					t.Fatalf("CompileTestFile: %v", cerr)
				}
				if suite.Discovered {
					for _, name := range suite.Names() {
						res := suite.RunTest(name, strings.NewReader(tc.input), nil)
						if res.Err != nil {
							t.Fatalf("test %s failed: %v", name, res.Err)
						}
						fmt.Fprintf(&out, "PASS %s\n", name)
					}
					if out.String() != tc.want {
						t.Fatalf("got:\n%s\nwant:\n%s", out.String(), tc.want)
					}
					return
				}
			}
			err = RunWithModulesOptions(path, string(src), strings.NewReader(tc.input), &out, RunOptions{Args: args, Diagnostics: &stderr}, resolve)
			if tc.exited {
				exit, ok := err.(*ExitError)
				if !ok || exit.Status != tc.exitCode || out.String() != tc.want {
					t.Fatalf("exit %v, output %q", err, out.String())
				}
				if tc.wantStderr != "" && stderr.String() != tc.wantStderr {
					t.Fatalf("stderr %q, want %q", stderr.String(), tc.wantStderr)
				}
				return
			}
			if tc.wantStderr != "" && stderr.String() != tc.wantStderr {
				t.Fatalf("stderr %q, want %q", stderr.String(), tc.wantStderr)
			}
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("wanted %s diagnostic, program succeeded", tc.wantErr)
				}
				if code, message := codeOf(t, err); code != tc.wantErr {
					t.Fatalf("wanted %s, got %s: %q", tc.wantErr, code, message)
				}
				if out.String() != "" {
					t.Fatalf("partial output before diagnostic: %q", out.String())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Fatalf("got %q\nwant %q", out.String(), tc.want)
			}
		})
	}
}

// Module folders under examples copy files because use resolves siblings
// only (writer carries its own md.zhex). The copies must stay byte-equal
// to their original.
func TestDuplicatedModuleFiles(t *testing.T) {
	root := "../../examples/modules"
	copies := map[string][]string{
		// original path: copy paths — add one line per new copy.
		"md-report/md.zhex":   {"writer/md.zhex", "site-gen/md.zhex"},
		"html-page/html.zhex": {"site-gen/html.zhex"},
	}
	for original, duplicates := range copies {
		want, err := os.ReadFile(filepath.Join(root, original))
		if err != nil {
			t.Fatal(err)
		}
		for _, duplicate := range duplicates {
			got, err := os.ReadFile(filepath.Join(root, duplicate))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(want, got) {
				t.Errorf("%s differs from %s — modules must be copied verbatim", duplicate, original)
			}
		}
	}
}

func TestInputFailures(t *testing.T) {
	for _, input := range []string{"", "\n", "  \n", "abc\n", "1.5\n", "170141183460469231731687303715884105728\n", "-170141183460469231731687303715884105729\n", "\xff\n"} {
		t.Run(fmt.Sprintf("%q", input), func(t *testing.T) {
			var out bytes.Buffer
			err := Run("input.zhex", "let n = text.to-int(read-line(\"Number: \") try) try\nprint(n)\n", strings.NewReader(input), &out)
			if err == nil || !strings.Contains(err.Error(), "input.zhex:1:") {
				t.Fatalf("expected input diagnostic, got %v", err)
			}
			if out.String() != "Number: " {
				t.Fatalf("unexpected output %q", out.String())
			}
		})
	}
}
