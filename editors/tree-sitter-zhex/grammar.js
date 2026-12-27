// The interpreter validates block indentation. A line break follows the Zhex
// lexer: inside (), [] and {} it is whitespace anywhere, so no rule below says
// where one may go; outside them it ends the statement. src/scanner.c decides
// which of the two a newline is by counting the open brackets.
const separated = (item) => seq(item, repeat(seq(',', item)));
// Zhex allows one trailing comma before the closer of a comma-separated list
// (#311), so every list goes through `commas`. `strictGroup` is for the two
// places the parser allows none: indexes and match-arm bindings.
const commas = (item) => seq(separated(item), optional(','));
const delimited = (left, right, items) => seq(left, optional(items), right);
const group = (left, right, item) => delimited(left, right, commas(item));
const strictGroup = (left, right, item) => delimited(left, right, separated(item));
// Every reserved word. A record field may be named by any of them (#397), and
// is then an identifier, so it is not highlighted as a keyword.
const keywords = [
  'and', 'break', 'case', 'catch', 'choice', 'collect', 'const', 'continue', 'defer', 'elif', 'else', 'false',
  'flow', 'for', 'if', 'in', 'let', 'match', 'not', 'or', 'pass',
  'record', 'return', 'then', 'true', 'try', 'type', 'use', 'var', 'while', 'with', 'word',
];
// The needs line of a file (#554) is one token, so that `needs` stays a name
// everywhere else.
const service = '(file|net|proc|env|console|terminal|clock|random|nothing)';
module.exports = grammar({
  name: 'zhex',
  extras: $ => [/[ \t\r]/, $.comment, $._line_break],
  // Brackets are scanned externally so the scanner can count them.
  // `_string_close` is a string's closing quote: it tells the scanner it is
  // inside a string, where a newline is never whitespace. `text_block` is a
  // whole """ block, from its opening marks through its closing line (#507).
  // A $ text (#518) is read in pieces, as program stands in its values:
  // `_value_open` is the { of a value, `_block_open` is $""" with the rest of
  // its line, `_block_text` is text between values, and `_block_close` is the
  // closing line.
  // `_error_sentinel` is used by no rule, so it is valid only during error
  // recovery.
  externals: $ => [$._newline, $._line_break, '(', ')', '[', ']', '{', '}', $._string_close, $.text_block, $._value_open, $._block_open, $._block_text, $._block_close, $._error_sentinel],
  inline: $ => [$._field_name],
  word: $ => $.identifier,
  conflicts: $ => [[$.type, $._expression], [$.bare_call, $._expression], [$._arg_flow_step, $._expression], [$._arg_flow_step, $.bare_call], [$._arg_flow_step, $.bare_call, $._expression], [$._arg_flow_step, $._statement_value], [$.inline_flow], [$.inline_flow, $.expression_statement], [$.assignment, $.inline_flow], [$.binding, $.inline_flow], [$.indexed_assignment, $.inline_flow], [$.source_file, $.inline_flow], [$.type, $.function_type], [$.inline_record_literal_field, $.named_argument]],
  rules: {
    source_file: $ => seq(repeat(seq(optional($._statement), $._newline)), optional($._statement)),
    _field_name: $ => choice($.identifier, alias(choice(...keywords), $.identifier)),
    _statement: $ => choice(
      $.word_definition, $.record_definition, $.choice_definition, $.alias_definition, $.variant_definition, $.field_definition, $.use_statement, $.needs_line, $.binding, $.indexed_assignment, $.assignment, $.if_header, $.elif_header,
      $.else_header, $.for_header, $.while_header, $.flow_header, $.with_header, $.case_header, $.return_statement, $.break_statement, $.continue_statement, $.pass_statement, $.defer_statement, $.expression_statement, $.inline_flow,
    ),
    // The unparenthesized form takes a trailing comma only before the newline,
    // never before `->`.
    word_definition: $ => seq('word', field('name', $.identifier), choice(
      seq(group('(', ')', alias($.word_parameter, $.parameter)), optional($._word_result)),
      optional(choice(
        $._word_result,
        seq(alias($.word_parameter, $.parameter), repeat(seq(',', alias($.word_parameter, $.parameter))), optional(choice(',', $._word_result))),
      )),
    )),
    _word_result: $ => seq('->', field('result', choice($.type, $.result_type))),
    record_definition: $ => seq('type', field('name', $.identifier), '=', 'record'),
    alias_definition: $ => seq('type', field('name', $.identifier), '=', field('target', $.type)),
    choice_definition: $ => seq('type', field('name', $.identifier), optional(seq('<', $.identifier, '>')), '=', 'choice'),
    variant_definition: $ => seq(field('name', $.identifier), group('(', ')', $.parameter)),
    field_definition: $ => seq(field('name', $._field_name), ':', field('type', $.type), optional(seq('=', field('default', $._expression)))),
    use_statement: $ => seq('use', field('name', $.identifier), optional(seq('/', field('module', $.identifier)))),
    needs_line: _ => new RegExp(`needs[ \\t]+${service}([ \\t]*,[ \\t]*${service})*`),
    parameter: $ => seq(field('name', $.identifier), ':', field('type', $.type)),
    word_parameter: $ => seq(field('name', $.identifier), optional(seq(':', field('type', $.type))), optional(seq('=', field('default', $._expression)))),
    type: $ => choice('Int', 'Bool', 'String', 'Unit', 'Buffer', 'File', 'Error', $.identifier, $.inline_record_type, $.function_type, seq(choice('List', 'Array', 'Map', 'Option', $.identifier), '<', $.type, repeat(seq(',', $.type)), optional(','), '>')),
    inline_record_type: $ => seq('(', commas($.inline_record_type_field), ')'),
    inline_record_type_field: $ => seq(field('name', $._field_name), ':', field('type', $.type)),
    function_type: $ => choice(
      seq(group('(', ')', $.type), '->', $._function_result),
      seq($.inline_record_type, '->', $._function_result),
    ),
    _function_result: $ => choice($.type, alias($._function_result_type, $.result_type)),
    // A callable's Result is a generic type to the parser, so it takes the
    // trailing comma that a word's own `-> Result<T, Error>` does not.
    _function_result_type: $ => seq('Result', '<', $.type, ',', $.error_type, optional(','), '>'),
    error_type: _ => choice('InputError', 'ParseError', 'FileError', 'BufferError', 'Error'),
    result_type: $ => seq('Result', '<', $.type, ',', $.error_type, '>'),
    binding: $ => seq(choice('let', 'var', 'const'), choice(field('name', $.identifier), field('pattern', $.destructure_pattern)), optional(seq(':', $.type)), '=', field('value', choice($._statement_value, $.if_header, $.flow_header, $.inline_flow))),
    destructure_pattern: $ => seq('(', commas($.destructure_field), ')'),
    destructure_field: $ => choice(field('name', $.identifier), seq(field('name', $._field_name), ':', field('binding', $.identifier))),
    // `count += 1` and `count -= 1` (#544) take one value; the checker says so.
    indexed_assignment: $ => seq($.index_expression, field('operator', choice('=', '+=', '-=')), field('value', choice($._statement_value, $.if_header, $.flow_header, $.inline_flow))),
    assignment: $ => seq(field('name', $.identifier), field('operator', choice('=', '+=', '-=')), field('value', choice($._statement_value, $.if_header, $.flow_header, $.inline_flow))),
    if_header: $ => seq('if', $._expression),
    if_expression: $ => prec.right(1, seq('if', $._expression, 'then', $._expression, 'else', $._expression)),
    elif_header: $ => seq('elif', $._expression),
    else_header: _ => 'else',
    for_header: $ => seq('for', field('name', $.identifier), optional(seq(',', field('value', $.identifier))), 'in', choice(
      seq('range', '(', $._expression, ',', $._expression, optional(seq(',', $._expression)), ')'),
      seq('file.stream', '(', $._expression, ')'),
      $._expression,
    )),
    while_header: $ => seq('while', $._expression),
    case_header: $ => seq('case', separated($._case_item)),
    _case_item: $ => choice($.identifier, $.string, $.text_block, $.integer, $.boolean, alias($._negative_case, $.unary_expression), alias($._case_pattern, $.call_expression)),
    _negative_case: $ => seq('-', $.integer),
    _case_pattern: $ => seq(field('function', $.identifier), strictGroup('(', ')', $._expression)),
    match_expression: $ => prec.right(-1, seq('match', $._expression)),
    flow_header: $ => seq('flow', $._statement_value),
    inline_flow: $ => seq(optional($._statement_value), repeat1(seq(optional($._newline), '|>', $._statement_value))),
    _expression_flow: $ => seq($._expression, repeat1(seq('|>', $._statement_value))),
    _arg_flow_step: $ => choice($._expression, alias(prec.dynamic(-1, seq(field('function', $.identifier), $._expression)), $.bare_call)),
    _arg_flow: $ => seq($._expression, repeat1(seq('|>', $._arg_flow_step))),
    with_header: $ => seq('with', field('namespace', $.identifier)),
    return_statement: $ => seq('return', optional(choice($._expression, alias($._expression_flow, $.inline_flow)))),
    pass_statement: $ => 'pass',
    break_statement: $ => 'break',
    continue_statement: $ => 'continue',
    defer_statement: $ => seq('defer', field('value', choice($._expression, $.bare_call))),
    expression_statement: $ => $._statement_value,
    _statement_value: $ => choice($._expression, $.bare_call),
    bare_call: $ => prec.dynamic(-1, seq(field('function', $.identifier), $._expression, repeat(seq(',', $._expression)))),
    _expression: $ => choice($.match_expression, $.if_expression, $.collect_expression, $.splice_expression, $.identifier, $.map_literal, $.list_literal, $.index_expression, $.slice_expression, $.field_expression, $.index_assignment, $.integer, $.boolean, $.string, $.text_block, $.text_with_values, $.inline_record_literal, $.parenthesized_expression, $.call_expression, $.binary_expression, $.unary_expression, $.is_expression, $.try_expression, $.catch_expression, $.with_expression),
    collect_expression: _ => 'collect',
    splice_expression: $ => prec(10, seq('...', $._expression)),
    map_literal: $ => group('{', '}', seq($._expression, ':', $._expression)),
    list_literal: $ => seq(
      '[',
      optional(choice(
        seq($._expression, repeat1(seq($.comprehension_for, repeat(seq($.comprehension_if))))),
        seq(commas($._expression)),
      )),
      ']',
    ),
    comprehension_for: $ => seq('for', field('name', $.identifier), optional(seq(',', field('value', $.identifier))), 'in', choice(
      seq('range', '(', $._expression, ',', $._expression, optional(seq(',', $._expression)), ')'),
      $._expression,
    )),
    comprehension_if: $ => seq('if', $._expression),
    index_expression: $ => prec.left(9, seq($._expression, strictGroup('[', ']', $._expression))),
    slice_expression: $ => prec.left(9, seq($._expression, '[', optional(field('start', $._expression)), ':', optional(field('end', $._expression)), ']')),
    field_expression: $ => prec.left(9, seq($._expression, '.', field('field', $.identifier))),
    // The record update `receiver.with(field: value, ...)` after any
    // postfix receiver; `x.with` without the parentheses stays a field
    // read, and `at.with(...)` lexes as one identifier call.
    with_expression: $ => prec.left(9, seq($._expression, '.', 'with', group('(', ')', $.named_argument))),
    index_assignment: $ => seq('(', $.index_expression, '=', $._expression, ')'),
    inline_record_literal: $ => seq('(', commas($.inline_record_literal_field), ')'),
    inline_record_literal_field: $ => seq(field('name', $._field_name), ':', field('value', $._expression)),
    parenthesized_expression: $ => seq('(', choice($._expression, alias($._expression_flow, $.inline_flow)), ')'),
    // A word is called by its name, or straight out of a value: fs[0](2),
    // make().run(2), pick()(2). `op.run(2)` lexes as one identifier (#540).
    call_expression: $ => prec.left(9, seq(field('function', choice($.identifier, $.index_expression, $.field_expression, $.call_expression)), group('(', ')', choice($.named_argument, $._expression, alias($._arg_flow, $.inline_flow))))),
    named_argument: $ => seq(field('name', $._field_name), ':', field('value', choice($._expression, alias($._arg_flow, $.inline_flow)))),
    catch_expression: $ => prec.right(0, seq($._expression, 'catch', optional($._expression))),
    try_expression: $ => prec.left(8, seq($._expression, 'try')),
    unary_expression: $ => prec(7, seq(choice('-', 'not'), $._expression)),
    binary_expression: $ => choice(...[
      [1, ['or']], [2, ['and']], [3, ['==', '!=']], [4, ['<', '<=', '>', '>=']],
      [5, ['+', '-']], [6, ['*', '/', '%']],
    ].map(([precedence, operators]) => prec.left(precedence, seq($._expression, field('operator', operators.length === 1 ? operators[0] : choice(...operators)), $._expression)))),
    // `value is pattern` (#547); `is` is no reserved word.
    is_expression: $ => prec.left(3, seq(field('value', $._expression), 'is', field('pattern', $._case_item))),
    identifier: _ => /[A-Za-z_][A-Za-z0-9_]*([-\.][A-Za-z_][A-Za-z0-9_]*)*/,
    integer: _ => /0[xX][0-9a-fA-F](?:_?[0-9a-fA-F])*|0[oO][0-7](?:_?[0-7])*|0[bB][01](?:_?[01])*|[0-9](?:_?[0-9])*/,
    // #346: base prefixes (0x/0o/0b) and _ digit separators; the
    // leading digit is required so _ident stays an identifier.
    boolean: _ => choice('true', 'false'),
    text_with_values: $ => choice(
      seq('$"', repeat(choice($.escape_sequence, alias(token.immediate(/\{\{|\}\}/), $.escape_sequence), token.immediate(prec(1, /[^"\\{}\n\r]+/)), $.text_value)), alias($._string_close, '"')),
      seq($._block_open, repeat(choice($._block_text, $.text_value)), $._block_close),
    ),
    text_value: $ => seq(alias($._value_open, '{'), choice($._expression, alias($._expression_flow, $.inline_flow)), '}'),
    string: $ => seq('"', repeat(choice($.escape_sequence, token.immediate(prec(1, /[^"\\\n\r]+/)))), alias($._string_close, '"')),
    escape_sequence: _ => token.immediate(/\\([abfnrtv\\"]|[0-7]{3}|x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|U[0-9A-Fa-f]{8})/),
    comment: _ => /#[^\n]*/,
  },
});
