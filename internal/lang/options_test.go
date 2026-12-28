package lang

import (
	"strings"
	"testing"
)

// Command-line options from a record (#548).
func TestOptions(t *testing.T) {
	sharedProgram(t, "../../native/testdata/options", `Chat(agent: "opencode", steps: 12, continue-last: false, color: true, folder: Option.None, port: Option.Some(80), label: []) []|Chat(agent: "codex", steps: 3, continue-last: true, color: true, folder: Option.None, port: Option.Some(80), label: []) ["fix", "the bug", "-"]|Chat(agent: "", steps: -4, continue-last: false, color: true, folder: Option.None, port: Option.Some(80), label: []) ["-5", ""]|Chat(agent: "opencode", steps: 12, continue-last: false, color: false, folder: Option.Some("/tmp/a=b"), port: Option.Some(8080), label: []) []|Chat(agent: "opencode", steps: 12, continue-last: false, color: true, folder: Option.Some("a=b"), port: Option.Some(80), label: ["x", "y"]) ["--agent", "--", "-q"]|option-invalid --agnet unknown: unknown option --agnet; did you mean --agent?|option-invalid --no-color unknown: unknown option --no-color; write --color=false|option-invalid --no-agent unknown: unknown option --no-agent|option-invalid --zzz unknown: unknown option --zzz|option-invalid -agent unknown: unknown option -agent; did you mean --agent?|option-invalid -q unknown: unknown option -q|option-invalid -- unknown: unknown option --|option-invalid --agent missing-value: --agent needs a value|option-invalid --agent missing-value: --agent needs a value; write --agent=--steps when the value is --steps|option-invalid --agent missing-value: --agent needs a value; write --agent=-- when the value is --|option-invalid --steps wrong-value: --steps needs a whole number, found "many"|option-invalid --port wrong-value: --port needs a whole number, found "1.5"|option-invalid --continue-last wrong-value: --continue-last takes true or false, found "yes"|option-invalid --steps repeated: --steps is given twice|option-invalid --color repeated: --color is given twice|(options: Chat(agent: "opencode", steps: 1, continue-last: false, color: true, folder: Option.None, port: Option.Some(80), label: ["a", "b"]), rest: ["c"]) ["a"] 12|Ada 2 0|usage: chat [options]||  --agent <text>    Agent to talk to. (default: opencode)|  --steps <number>  Steps of one run,|                    at most. (default: 12)|  --continue-last   Take up the last conversation.|  --color           (default: true)|  --folder <text>   Folder to work in.|  --port <number>   (default: 80)|  --label <text>    A label to give. (may be repeated)|usage: run [project] [options]||  --agent <text>    Agent to talk to.|  --steps <number>  Steps of one run,|                    at most. (default: 12)|  --continue-last   Take up the last conversation.|  --color|  --folder <text>   Folder to work in. (default: /tmp)|  --port <number>   (default: 80)|  --label <text>    A label to give. (may be repeated) (default: a, b)|usage: must [options]||  --name <text>|  --count <number>  (default: 0)|0|`)
}

const optionsHead = "type Opts = record\n    steps: Int = 1\ntype Odd = record\n    seen: Map<String, Int> = {\"a\": 1}\n"

func TestOptionsRefused(t *testing.T) {
	checkRefused(t, optionsHead, []refused{
		{"let x = console.options([], Odd()) try", "5:29", `field "seen" of Odd has type Map<String, Int>, which cannot be a command-line option`, "use String, Int, Bool, Option<String>, Option<Int> or List<String>"},
		{"let x = console.options([], (a: 1, b: 2)) try", "5:29", "console.options requires a record as its second argument, found (a: Int, b: Int)", "type Options = record"},
		{"let x = console.options([], Option.Some(1)) try", "5:29", "requires a record as its second argument, found Option<Int>", "type Options = record"},
		{"print(console.usage(3, Opts()))", "5:21", "console.usage requires type String as its first argument, found Int", ""},
		{"let x = console.options([\"a\"], Opts())", "5:1", "Result", "try"},
		{"let x = console.options(Opts()) try", "5:9", "console.options requires 2 arguments, found 1", ""},
		{"let f = console.options", "5:9", "nothing tells which types console.options takes here", ""},
		{"let x = console.options([\"--steps\"], Opts()) try", "5:9", "--steps needs a value", ""},
	})
}

func TestOptionsForms(t *testing.T) {
	checkPrints(t, optionsHead, [][2]string{
		{"let got = [\"--steps\", \"7\"] |> console.options(Opts()) try\nprint(got.options.steps)", "7\n"},
		{"let read: (List<String>) -> Result<(options: Opts, rest: List<String>), Error> = console.options(_, Opts())\nlet got = read([\"--steps=7\"]) try\nprint(got.options.steps)", "7\n"},
		{"const start = Opts(4)\nprint((console.options([], start) try).options.steps)", "4\n"},
		{"word steps(args: List<String>)\n    let (options, rest) = console.options(args, Opts()) try\n    options.steps + list.length(rest)\nprint(steps([\"a\", \"b\"]) try)", "3\n"},
	})
	modulePrints(t, "type Opts = record\n    ## How many.\n    steps: Int = 1\n", "use m\nlet got = console.options([\"--steps\", \"7\"], m.Opts()) try\nprint(got.options.steps)\nprint(console.usage(\"go\", m.Opts()))\n", "7\nusage: go [options]\n\n  --steps <number>  How many. (default: 1)\n")
}

func TestConsoleArgsList(t *testing.T) {
	var out strings.Builder
	source := "let args = console.args()\nlist.append(args, \"x\")\nprint(text.join(args, \",\"))\nprint(text.join(console.args(), \",\"))\n"
	if err := RunWithArgs("args.zhex", source, strings.NewReader(""), &out, nil, []string{"a", "--b"}); err != nil || out.String() != "a,--b,x\na,--b\n" {
		t.Fatalf("error %v, output %q", err, out.String())
	}
}
