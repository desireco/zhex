const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const textmate = require('vscode-textmate');
const oniguruma = require('vscode-oniguruma');

const root = path.resolve(__dirname, '..');
const grammarPath = path.join(root, 'syntaxes/zhex.tmLanguage.json');
const ready = (async () => {
  const wasm = fs.readFileSync(require.resolve('vscode-oniguruma/release/onig.wasm'));
  await oniguruma.loadWASM(wasm.buffer.slice(wasm.byteOffset, wasm.byteOffset + wasm.byteLength));
  const registry = new textmate.Registry({
    onigLib: Promise.resolve({ createOnigScanner: patterns => new oniguruma.OnigScanner(patterns), createOnigString: value => new oniguruma.OnigString(value) }),
    loadGrammar: async scope => scope === 'source.zhex' ? textmate.parseRawGrammar(fs.readFileSync(grammarPath, 'utf8'), grammarPath) : null,
  });
  return registry.loadGrammar('source.zhex');
})();

test('Zhex TextMate scopes match real syntax', async () => {
  const grammar = await ready;
  const lines = fs.readFileSync(path.join(root, '../testdata/highlighting.zhex'), 'utf8').split('\n');
  let stack = textmate.INITIAL;
  const tokenized = lines.map(line => { const result = grammar.tokenizeLine(line, stack); stack = result.ruleStack; return result.tokens; });
  function expectScope(needle, offset, scope) {
    const row = lines.findIndex(line => line.includes(needle));
    assert.notEqual(row, -1, needle);
    const column = lines[row].indexOf(needle) + offset;
    const token = tokenized[row].find(token => token.startIndex <= column && token.endIndex > column);
    assert.ok(token?.scopes.includes(scope), `${needle}: expected ${scope}, got ${token?.scopes}`);
  }
  expectScope('# word', 2, 'comment.line.number-sign.zhex');
  expectScope('zoned.add-days(', 0, 'support.function.builtin.zhex');
  expectScope('ZonedDateTime', 0, 'support.type.builtin.zhex');
  expectScope('json.decode(', 0, 'support.function.builtin.zhex');
  expectScope('Map<String', 0, 'support.type.builtin.zhex');
  expectScope('map.put(', 0, 'support.function.builtin.zhex');
  expectScope('= choice', 2, 'keyword.control.zhex');
  expectScope('match Status.Ready', 0, 'keyword.control.zhex');
  expectScope('case Status.Ready', 0, 'keyword.control.zhex');
  expectScope('while steps < 2', 0, 'keyword.control.zhex');
  expectScope('with text', 0, 'keyword.control.zhex');
  expectScope('type Customer', 0, 'keyword.control.zhex');
  expectScope('List<Int>', 0, 'support.type.builtin.zhex');
  expectScope('Array<Int>', 0, 'support.type.builtin.zhex');
  expectScope('array.new(', 0, 'support.function.builtin.zhex');
  expectScope('use math', 0, 'keyword.control.zhex');
  expectScope('catch problem', 0, 'keyword.control.zhex');
  expectScope('return err', 0, 'keyword.control.zhex');
  expectScope('defer print', 0, 'keyword.control.zhex');
  expectScope('        return', 8, 'keyword.control.zhex');
  expectScope('        pass', 8, 'keyword.control.zhex');
  expectScope('Result<Int', 0, 'support.type.builtin.zhex');
  expectScope('ParseError>', 0, 'support.type.builtin.zhex');
  expectScope('error.wrap(', 0, 'support.function.builtin.zhex');
  expectScope('console.exit(', 0, 'support.function.builtin.zhex');
  expectScope('console.fail(', 0, 'support.function.builtin.zhex');
  expectScope('fail(', 0, 'support.function.builtin.zhex');
  expectScope('word is-palindrome', 0, 'storage.type.function.zhex');
  expectScope('word is-palindrome', 5, 'entity.name.function.zhex');
  expectScope('value: String', 0, 'variable.parameter.zhex');
  // Keyword field names (#397) are not keywords before a colon or after a dot.
  expectScope('    type: String', 4, 'variable.other.property.zhex');
  expectScope('    match: Int', 4, 'variable.other.property.zhex');
  expectScope('(type: "a"', 1, 'variable.other.property.zhex');
  expectScope(', match: 1', 2, 'variable.other.property.zhex');
  expectScope('reply.type', 6, 'variable.other.zhex');
  expectScope('at.with(', 0, 'entity.name.function.call.zhex');
  expectScope('made().with(', 7, 'entity.name.function.call.zhex');
  expectScope('(phase: "push"', 1, 'variable.parameter.zhex');
  expectScope('value: String', 7, 'support.type.builtin.zhex');
  expectScope('let if-ready', 4, 'variable.other.zhex');
  expectScope('= true', 2, 'constant.language.boolean.zhex');
  expectScope('= -12', 3, 'constant.numeric.integer.zhex');
  expectScope('= 0xFF', 2, 'constant.numeric.integer.zhex');
  expectScope('= 0o600', 2, 'constant.numeric.integer.zhex');
  expectScope('= 0b1010_0101', 2, 'constant.numeric.integer.zhex');
  expectScope('= 1_000_000', 2, 'constant.numeric.integer.zhex');
  expectScope('text.reverse(value)', 0, 'support.function.builtin.zhex');
  // A named word argument is a parameter name (#528).
  expectScope('width: 3', 0, 'variable.parameter.zhex');
  expectScope('count - 1', 6, 'keyword.operator.zhex');
  expectScope('\"zhex\" |> text.upper', 7, 'keyword.operator.zhex');
  expectScope('|> text.length', 0, 'keyword.operator.zhex');
  expectScope('    text.upper |> print', 15, 'keyword.operator.zhex');
  expectScope('    |> text.length', 4, 'keyword.operator.zhex');
  expectScope('"if #', 1, 'string.quoted.double.zhex');
  expectScope('\\n"', 0, 'constant.character.escape.zhex');
  // A text block (#507) is one string region: nothing inside is program.
  expectScope('let block = """', 12, 'string.quoted.double.zhex');
  expectScope('# not a comment in a block', 2, 'string.quoted.double.zhex');
  expectScope('word not-a-keyword', 0, 'string.quoted.double.zhex');
  expectScope('print(block)', 0, 'support.function.builtin.zhex');
  // A text with values (#518): program stands between the braces.
  expectScope('$"Hello {next.phase', 2, 'string.quoted.double.zhex');
  expectScope('$"Hello {next.phase', 9, 'variable.other.zhex');
  expectScope('$"Hello {next.phase', 9, 'source.zhex');
  expectScope('text.upper("a}"', 0, 'support.function.builtin.zhex');
  expectScope('{{braces}}', 0, 'constant.character.escape.zhex');
  expectScope(' to you"', 1, 'string.quoted.double.zhex');
  expectScope('word is {1 + 2} here', 0, 'string.quoted.double.zhex');
  expectScope('word is {1 + 2} here', 9, 'constant.numeric.integer.zhex');
  expectScope('print(shown)', 0, 'support.function.builtin.zhex');
  // A joined block (#527) is one string too.
  expectScope('word joined lines', 0, 'string.quoted.double.zhex');
  assert.ok(!tokenized[lines.indexOf('print(shown)')][0].scopes.includes('string.quoted.double.zhex'));
});

test('unterminated strings stop at the end of their line', async () => {
  const grammar = await ready;
  const first = grammar.tokenizeLine('let value = "unfinished', textmate.INITIAL);
  const second = grammar.tokenizeLine('print(1)', first.ruleStack);
  assert.ok(second.tokens[0].scopes.includes('support.function.builtin.zhex'));
  assert.ok(!second.tokens[0].scopes.includes('string.quoted.double.zhex'));
});

test('all shipped examples tokenize and language configuration uses current syntax', async () => {
  const grammar = await ready;
  const directory = path.join(root, '../../examples');
  for (const filename of fs.readdirSync(directory, { recursive: true }).filter(name => name.endsWith('.zhex'))) {
    let stack = textmate.INITIAL;
    for (const line of fs.readFileSync(path.join(directory, filename), 'utf8').split('\n')) {
      const result = grammar.tokenizeLine(line, stack); stack = result.ruleStack;
      assert.ok(!result.tokens.some(token => token.scopes.includes('invalid.illegal.escape.zhex')), filename);
    }
  }
  const configuration = JSON.parse(fs.readFileSync(path.join(root, 'language-configuration.json'), 'utf8'));
  assert.equal(configuration.comments.lineComment, '#');
  // Indentation rules mirror the Zed rules in ../zed/languages/zhex/config.toml:
  // a block header at line start or as the whole right-hand side of a binding
  // indents the body, a line ending in an open delimiter continues inside it,
  // and dedented keyword and closer lines outdent to their header's level.
  const indent = new RegExp(configuration.indentationRules.increaseIndentPattern);
  const outdent = new RegExp(configuration.indentationRules.decreaseIndentPattern);
  assert.ok(indent.test('word square(n: Int) -> Int'));
  assert.ok(indent.test('flow 4'));
  assert.ok(indent.test('let n = text.to-int(s) catch problem'));
  assert.ok(indent.test('text.to-int(s) catch'));
  assert.ok(indent.test('    let n = text.to-int(s) catch problem'));
  assert.ok(indent.test('    text.to-int(s) catch'));
  assert.ok(!indent.test('text.to-int("x") catch 0'));
  assert.ok(indent.test('print(text.length(s)) catch'));
  assert.ok(!indent.test('print(value) # catch'));
  assert.ok(!indent.test('# catch'));
  assert.ok(indent.test('match status'));
  assert.ok(indent.test('case Status.Ready'));
  assert.ok(indent.test('while steps < 2'));
  assert.ok(indent.test('with text'));
  assert.ok(indent.test('    if ready'));
  assert.ok(indent.test('    match status'));
  assert.ok(indent.test('    for item in list'));
  assert.ok(!indent.test('    print(value)'));
  assert.ok(indent.test('type Customer = record'));
  assert.ok(indent.test('type Status = choice'));
  assert.ok(!indent.test('type Names = alias List<String>'));
  assert.ok(indent.test('let result = if score > 90'));
  assert.ok(indent.test('let result = match status'));
  assert.ok(!indent.test('let value = text.reverse(s)'));
  assert.ok(indent.test('let settings = json.decode('));
  assert.ok(indent.test('let grid = ['));
  assert.ok(indent.test('let scores: Map<String, Int> = {'));
  assert.ok(indent.test('let grid = [ # comment'));
  assert.ok(!indent.test('print(value)'));
  assert.ok(!indent.test('scores["Grace"] = 11'));
  assert.ok(!indent.test('if-ready()'));
  assert.ok(!indent.test('match-x()'));
  assert.ok(!indent.test('4 |> square'));
  assert.ok(!indent.test('let n = [4] |> list.append 4 |> list.length'));
  assert.ok(outdent.test('    else'));
  assert.ok(outdent.test('elif score > 50'));
  assert.ok(outdent.test('    case Status.Ready'));
  assert.ok(outdent.test(']'));
  assert.ok(outdent.test('    )'));
  assert.ok(outdent.test('} # end of map'));
  assert.ok(!outdent.test('print(value)'));
  assert.ok(!outdent.test('case-x()'));
  assert.deepEqual(configuration.brackets, [['(', ')'], ['[', ']'], ['{', '}']]);
  assert.deepEqual(configuration.autoClosingPairs, [
    { open: '(', close: ')', notIn: ['string', 'comment'] },
    { open: '[', close: ']', notIn: ['string', 'comment'] },
    { open: '{', close: '}', notIn: ['string', 'comment'] },
    { open: '"', close: '"', notIn: ['string', 'comment'] },
  ]);
  assert.deepEqual(configuration.surroundingPairs, [['(', ')'], ['[', ']'], ['{', '}'], ['"', '"']]);
  // Enter on a line that holds only the block's indentation outdents the new
  // line one level, so a single-level body line lands the cursor at column 1.
  // The rule needs the cursor at the end of the spaces: lines with text after
  // the cursor, truly empty lines, and tab indentation keep the default path.
  // Zed has no on-enter rules in its language configuration, so this behavior
  // is VS Code-only; docs/editors.md records the limitation.
  const onEnter = configuration.onEnterRules;
  assert.equal(onEnter.length, 1);
  assert.deepEqual(onEnter[0].action, { indent: 'outdent' });
  const beforeCursor = new RegExp(onEnter[0].beforeText);
  const afterCursor = new RegExp(onEnter[0].afterText);
  assert.ok(beforeCursor.test('    ') && afterCursor.test(''));
  assert.ok(beforeCursor.test('        ') && afterCursor.test(''));
  assert.ok(!beforeCursor.test(''));
  assert.ok(!beforeCursor.test('    let x = 1'));
  assert.ok(!afterCursor.test('let x = 1'));
  assert.ok(!beforeCursor.test('\t'));
});
