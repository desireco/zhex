set nomore
let s:plugin = fnamemodify(expand('<sfile>:p'), ':h:h')
execute 'set runtimepath^=' . fnameescape(s:plugin)
filetype plugin on
syntax enable
execute 'edit ' . fnameescape(s:plugin . '/../testdata/highlighting.zhex')

call assert_equal('zhex', &filetype)
call assert_equal('zhex', b:current_syntax)
call assert_equal(4, &shiftwidth)
call assert_true(&expandtab)
call assert_equal('# %s', &commentstring)

function! s:Check(needle, offset, expected) abort
  for lnum in range(1, line('$'))
    let start = stridx(getline(lnum), a:needle)
    if start >= 0
      call assert_equal(a:expected, synIDattr(synID(lnum, start + a:offset + 1, 1), 'name'), a:needle)
      return
    endif
  endfor
  call assert_report('Missing fixture text: ' . a:needle)
endfunction

call s:Check('# word', 2, 'zhexComment')
call s:Check('zoned.add-days(', 0, 'zhexBuiltin')
call s:Check('ZonedDateTime', 0, 'zhexType')
call s:Check('json.decode(', 0, 'zhexBuiltin')
call s:Check('Map<String', 0, 'zhexType')
call s:Check('map.put(', 0, 'zhexBuiltin')
call s:Check('= choice', 2, 'zhexKeyword')
call s:Check('match Status.Ready', 0, 'zhexKeyword')
call s:Check('case Status.Ready', 0, 'zhexKeyword')
call s:Check('type Customer', 0, 'zhexKeyword')
call s:Check('List<Int>', 0, 'zhexType')
call s:Check('Array<Int>', 0, 'zhexType')
call s:Check('array.new(', 0, 'zhexBuiltin')
call s:Check('use math', 0, 'zhexKeyword')
call s:Check('catch problem', 0, 'zhexKeyword')
call s:Check('return err', 0, 'zhexKeyword')
call s:Check('defer print', 0, 'zhexKeyword')
call s:Check('        return', 8, 'zhexKeyword')
call s:Check('        pass', 8, 'zhexKeyword')
call s:Check('Result<Int', 0, 'zhexType')
call s:Check('ParseError>', 0, 'zhexType')
call s:Check('error.wrap(', 0, 'zhexBuiltin')
call s:Check('console.exit(', 0, 'zhexBuiltin')
call s:Check('console.fail(', 0, 'zhexBuiltin')
call s:Check('fail(', 0, 'zhexBuiltin')
call s:Check('word is-palindrome', 0, 'zhexKeyword')
call s:Check('word is-palindrome', 5, 'zhexDefinition')
call s:Check('value: String', 0, 'zhexParameter')
call s:Check('value: String', 7, 'zhexType')
call s:Check('let if-ready', 4, 'zhexIdentifier')
call s:Check('= true', 2, 'zhexBoolean')
call s:Check('= -12', 3, 'zhexNumber')
call s:Check('= 0xFF', 2, 'zhexNumber')
call s:Check('= 0o600', 2, 'zhexNumber')
call s:Check('= 0b1010_0101', 2, 'zhexNumber')
call s:Check('= 1_000_000', 2, 'zhexNumber')
call s:Check('text.reverse(value)', 0, 'zhexBuiltin')
" A named word argument is a parameter name (#528).
call s:Check('width: 3', 0, 'zhexParameter')
call s:Check('count - 1', 6, 'zhexOperator')
call s:Check('"zhex" |> text.upper', 7, 'zhexOperator')
call s:Check('|> text.length', 0, 'zhexOperator')
call s:Check('    text.upper |> print', 15, 'zhexOperator')
call s:Check('    |> text.length', 4, 'zhexOperator')
call s:Check('"if #', 1, 'zhexString')
" Keyword field names (#397) are not keywords before a colon or after a dot.
call s:Check('    type: String', 4, 'zhexFieldName')
call s:Check('    match: Int', 4, 'zhexFieldName')
call s:Check('(type: "a"', 1, 'zhexFieldName')
call s:Check(', match: 1', 2, 'zhexFieldName')
call s:Check('reply.type', 6, 'zhexIdentifier')
call s:Check('at.with(', 0, 'zhexFunction')
call s:Check('made().with(', 7, 'zhexFunction')
call s:Check('\n"', 0, 'zhexEscape')
" A text block (#507) is one string region: nothing inside is program.
call s:Check('let block = """', 12, 'zhexTextBlock')
call s:Check('# not a comment in a block', 2, 'zhexTextBlock')
call s:Check('word not-a-keyword', 0, 'zhexTextBlock')
call s:Check('print(block)', 0, 'zhexBuiltin')
" A text with values (#518): program stands between the braces.
call s:Check('$"Hello {next.phase', 2, 'zhexText')
call s:Check('$"Hello {next.phase', 9, 'zhexIdentifier')
call s:Check('text.upper("a}"', 0, 'zhexBuiltin')
call s:Check('text.upper("a}"', 12, 'zhexString')
call s:Check('{{braces}}', 0, 'zhexBraceEscape')
call s:Check('{{braces}}', 3, 'zhexText')
call s:Check(' to you"', 1, 'zhexText')
call s:Check('word is {1 + 2} here', 0, 'zhexTextLines')
call s:Check('word is {1 + 2} here', 9, 'zhexNumber')
call s:Check('word is {1 + 2} here', 16, 'zhexTextLines')
call s:Check('print(shown)', 0, 'zhexBuiltin')
" A joined block (#527) is one string region too.
call s:Check('word joined lines', 0, 'zhexTextBlock')

call append('$', ['let broken = "unfinished', 'print(1)'])
call assert_equal('zhexBuiltin', synIDattr(synID(line('$'), 1, 1), 'name'))

if len(v:errors)
  for message in v:errors
    echom message
  endfor
  cquit
endif
quitall!
