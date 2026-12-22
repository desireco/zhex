# Inline named records — implementation plan (#349)

Status: implementation plan derived from the accepted design
([design](2026-12-21-inline-named-records-design.md)). Landing order is
tests first, one concern per commit.

## Tasks

0. **Docs** — add this plan and the design doc.
1. **Parser/AST** — `inline_records.go` canonical helpers; `syntax.go`
   `pattern []patternField` and `let-pattern`, `inline-record` expression;
   `parser.go` inline type/literal/pattern parsing, arity and duplicate
   diagnostics; `inline-record-arity` code/catalog/regenerated agent docs;
   `inline_record_parse_test.go`.
2. **Checker** — type normalization/identity and recursive type walks;
   literal construction and expected-type matching; field reads with
   did-you-mean hints; destructuring checking; equality, ordering, print,
   JSON/XML rejection, Result-field and privacy walks;
   `inline_record_check_test.go`.
3. **Inference/destructuring** — `@record:` constraint terms, literal
   inference, `recordField`, `let-pattern` statement inference, effects and
   function-type walks; `inline_record_infer_test.go`.
4. **Const folding** — inline const types, literal evaluation, const field
   reads; `inline_record_const_test.go`.
5. **Interpreter** — `recordValue.inline`, construction, destructuring,
   equality, `formatValue`/print, `check.equal` deep diff/rendering,
   session/export/trace, `zhexrt.Quote`; `inline_record_eval_test.go`.
6. **Tooling** — formatter type-angle `:` support, LSP hover/definitions/
   completions/bindings, REPL echo/words/export/incomplete, doc rendering;
   `inline_record_format_test.go`, `inline_record_inspect_test.go`,
   `inline_record_session_test.go`, doc command test.
7. **Native** — deduplicated inline structs and helpers, constructors,
   fields, destructuring, equality, print, consts; native parity tests.
8. **Wasm** — deduplicated WasmGC struct types and equality helpers,
   constructors, fields, destructuring, equality, print, consts; browser/WASI
   parity tests and testdata programs.
9. **Laws fence** — positioned `laws:` rejection naming the inline record
   type; test pinned in `laws_test.go`.
10. **Editors** — tree-sitter grammar/queries/corpus/fixture/generated parser,
    Vim/VS Code verification, Zed highlight copy, separate Zed pin commit.
11. **Example** — extend `examples/records.zhex` and all output/description
    mirrors; existing corpus gates cover native/Wasm.
12. **Truth surfaces** — `docs/initial-language.md`, site docs values/records/
    collections/json/xml/syntax/words-and-flows/calls/compiling/laws/editors,
    `site/llms.txt` hand prose + generated fence, `AGENTS.md`, `ROADMAP.md`,
    `docs/tests.md`, `README.md`, `docs/editors.md`, generated
    `skills/diagnostics/SKILL.md`.
13. **Final gates** — gofmt, `go vet ./...`, focused tests, editor tests,
    `just test`, drift check.

## Commit breakdown

```text
docs(plans): add inline named records design and plan (#349)
feat(lang): parse inline named record types, literals, and destructuring
feat(lang): check inline named records, field access, and diagnostics
feat(lang): infer inline record types and destructure them
feat(lang): fold inline named record constants
feat(lang): evaluate, print, and compare inline named records
feat(lang): format and expose inline named records to tooling
feat(native): compile inline named records
feat(wasm): compile inline named records
feat(laws): fence inline named records in Lean export
feat(editors): parse and highlight inline named records
chore(editors): move Zed grammar pin onto inline named records
docs(examples): demonstrate inline named records in records
docs: document inline named records across truth surfaces
docs(roadmap): inline named records shipped (#349)
```
