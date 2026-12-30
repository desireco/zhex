if exists('b:current_syntax')
  finish
endif

syntax case match
syntax iskeyword @,48-57,_,45,46

syntax match zhexIdentifier /[A-Za-z_][A-Za-z0-9_]*\%([-\.][A-Za-z_][A-Za-z0-9_]*\)*/
syntax match zhexFunction /[A-Za-z_][A-Za-z0-9_]*\%([-\.][A-Za-z_][A-Za-z0-9_]*\)*\ze\s*(/
syntax match zhexDefinition /[A-Za-z_][A-Za-z0-9_]*\%([-\.][A-Za-z_][A-Za-z0-9_]*\)*/ contained
syntax match zhexParameter /[A-Za-z_][A-Za-z0-9_]*\%([-\.][A-Za-z_][A-Za-z0-9_]*\)*\ze\s*:/
syntax keyword zhexKeyword word nextgroup=zhexDefinition skipwhite
syntax keyword zhexKeyword type record choice collect match case use let var const if then elif else for while in flow with try catch return break continue pass defer
syntax match zhexKeyword /^needs\ze\s\+\%(file\|net\|proc\|env\|console\|terminal\|clock\|random\|nothing\)\>/
syntax keyword zhexType Int Bool String Bytes Unit Buffer File Lock Proc NetListener NetRequest NetResponseWriter NetResponse NetStream Error Json Result List Array Map Set Option Date Time Duration Instant TimeZone ZonedDateTime InputError ParseError FileError BufferError
syntax keyword zhexBoolean true false
syntax keyword zhexOperator and or not is
syntax keyword zhexBuiltin array.length array.new array.rank array.resize array.select array.shape buffer.add-line buffer.append buffer.append-bytes buffer.byte-length buffer.clear buffer.line buffer.line-count buffer.new buffer.set-line buffer.to-bytes buffer.to-text buffer.to-text-lossy bytes.at bytes.concat bytes.empty bytes.from-list bytes.from-utf8 bytes.length bytes.slice bytes.to-list bytes.to-utf8 bytes.to-utf8-lossy check.clock check.equal check.fail check.fail-next-write check.false check.files check.not-equal check.true console.arg console.args console.args-count console.err console.err-write console.exit console.fail console.lines console.options console.read-all console.usage console.write date.add-days date.new date.parse date.to-string date.today duration.between duration.from-milliseconds duration.new duration.parse duration.sleep duration.to-milliseconds duration.to-string encoding.base64-decode encoding.base64-encode encoding.base64url-decode encoding.base64url-encode encoding.form-decode encoding.form-encode encoding.hex-decode encoding.hex-encode encoding.url-decode encoding.url-encode env.all env.get env.load err error.cause error.code error.column error.detail error.file error.line error.message error.new error.operation error.wrap fail file.base file.close file.delete file.delete-tree file.directory-of file.exists file.extension file.free-space file.join file.list file.lock file.make-folder file.make-folder-private file.make-temp-folder file.modified file.move file.open file.open-bytes file.read file.read-bytes file.read-chunk file.read-line file.read-lossy file.set-mode file.size file.stream file.sync file.unlock file.write file.write-bytes file.write-private hash.hmac-sha256 hash.sha256 instant.add-duration instant.now instant.parse instant.to-string int.and int.count-trailing-zeros int.mod-floor int.or int.popcount int.shift-left int.shift-right int.to-string int.xor json.at json.bool json.decode json.encode json.field json.int json.list json.object json.parse json.text list.all list.any list.append list.append-all list.concat list.contains list.filter list.find list.first list.fold list.insert list.is-empty list.last list.length list.map list.map-indexed list.new list.remove-at list.reverse list.slice list.sort list.sort-by list.sort-with list.try-map list.unique list.zip-with map.contains map.get map.merge map.keys map.length map.put map.remove map.values net.accept net.close net.close-listener net.close-request net.close-response net.fetch net.finish-response net.headers net.listen net.method net.port net.read-chunk net.read-line net.request-headers net.request-stream net.request-url net.respond net.respond-stream net.response-stream net.status net.status-text net.url net.used net.write-chunk ok print proc.close-stdin proc.ended proc.kill proc.open-url proc.read-line proc.run proc.spawn proc.wait proc.write-bytes proc.write-line random.secure-bytes random.secure-int random.uuid range read-line set.add set.contains set.length set.new set.remove set.values terminal.enter-raw terminal.leave-raw terminal.read-key terminal.size terminal.stderr-is-tty terminal.stdin-is-tty terminal.stdout-is-tty text.between text.code-at text.contains text.ends-with text.from-code-points text.index-of text.insert text.join text.length text.line-count text.lines text.lower text.pad-left text.pad-right text.remove text.repeat text.replace text.replace-once text.reverse text.sentences text.slice text.split text.starts-with text.to-code-points text.to-int text.trim text.upper text.word-count text.wrap time.new time.parse time.to-string timezone.load timezone.name timezone.system value.show xml.decode zoned.add-days zoned.add-duration zoned.in-zone zoned.instant zoned.new zoned.to-string
syntax match zhexNumber /\%([A-Za-z0-9_.]\)\@<!\(0[xX][0-9a-fA-F]\%(_\?[0-9a-fA-F]\)*\|0[oO][0-7]\%(_\?[0-7]\)*\|0[bB][01]\%(_\?[01]\)*\|[0-9]\%(_\?[0-9]\)*\)\%([A-Za-z0-9_.]\)\@!/
syntax keyword zhexBuiltin array.length array.new array.rank array.resize array.select array.shape buffer.add-line buffer.append buffer.append-bytes buffer.byte-length buffer.clear buffer.line buffer.line-count buffer.new buffer.set-line buffer.to-bytes buffer.to-text buffer.to-text-lossy bytes.at bytes.concat bytes.empty bytes.from-list bytes.from-utf8 bytes.length bytes.slice bytes.to-list bytes.to-utf8 bytes.to-utf8-lossy check.clock check.equal check.fail check.fail-next-write check.false check.files check.not-equal check.true console.arg console.args console.args-count console.err console.err-write console.exit console.fail console.lines console.options console.read-all console.usage console.write date.add-days date.new date.parse date.to-string date.today duration.between duration.from-milliseconds duration.new duration.parse duration.sleep duration.to-milliseconds duration.to-string encoding.base64-decode encoding.base64-encode encoding.base64url-decode encoding.base64url-encode encoding.form-decode encoding.form-encode encoding.hex-decode encoding.hex-encode encoding.url-decode encoding.url-encode env.all env.get env.load err error.cause error.code error.column error.detail error.file error.line error.message error.new error.operation error.wrap fail file.base file.close file.delete file.delete-tree file.directory-of file.exists file.extension file.free-space file.join file.list file.lock file.make-folder file.make-folder-private file.make-temp-folder file.modified file.move file.open file.open-bytes file.read file.read-bytes file.read-chunk file.read-line file.read-lossy file.set-mode file.size file.stream file.sync file.unlock file.write file.write-bytes file.write-private hash.hmac-sha256 hash.sha256 instant.add-duration instant.now instant.parse instant.to-string int.and int.count-trailing-zeros int.mod-floor int.or int.popcount int.shift-left int.shift-right int.to-string int.xor json.at json.bool json.decode json.encode json.field json.int json.list json.object json.parse json.text list.all list.any list.append list.append-all list.concat list.contains list.filter list.find list.first list.fold list.insert list.is-empty list.last list.length list.map list.map-indexed list.new list.remove-at list.reverse list.slice list.sort list.sort-by list.sort-with list.try-map list.unique list.zip-with map.contains map.get map.merge map.keys map.length map.put map.remove map.values net.accept net.close net.close-listener net.close-request net.close-response net.fetch net.finish-response net.headers net.listen net.method net.port net.read-chunk net.read-line net.request-headers net.request-stream net.request-url net.respond net.respond-stream net.response-stream net.status net.status-text net.url net.used net.write-chunk ok print proc.ended proc.open-url proc.run random.secure-bytes random.secure-int random.uuid range read-line set.add set.contains set.length set.new set.remove set.values terminal.enter-raw terminal.leave-raw terminal.read-key terminal.size terminal.stderr-is-tty terminal.stdin-is-tty terminal.stdout-is-tty text.between text.code-at text.contains text.ends-with text.from-code-points text.index-of text.insert text.join text.length text.line-count text.lines text.lower text.pad-left text.pad-right text.remove text.repeat text.replace text.replace-once text.reverse text.sentences text.slice text.split text.starts-with text.to-code-points text.to-int text.trim text.upper text.word-count text.wrap time.new time.parse time.to-string timezone.load timezone.name timezone.system value.show xml.decode zoned.add-days zoned.add-duration zoned.in-zone zoned.instant zoned.new zoned.to-string
syntax match zhexOperator /\.\.\.\||>\|->\|==\|!=\|<=\|>=\|+=\|-=\|[-+*\/%<>=]/
syntax match zhexDelimiter /[()\[\]{},:]/
" A record field may be named by a keyword (#397). The match starts before the
" name, so it wins over the keyword.
syntax match zhexFieldName /\%(^\s*\|[(,]\s*\)\%(and\|break\|case\|catch\|choice\|collect\|const\|continue\|defer\|elif\|else\|false\|flow\|for\|if\|in\|let\|match\|not\|or\|pass\|record\|return\|then\|true\|try\|type\|use\|var\|while\|with\|word\)\ze\s*:/ contains=zhexDelimiter
syntax region zhexString start=/"/ skip=/\\./ end=/"/ oneline contains=zhexEscape
" A text block (#507) runs from """ alone at a line's end — a comment may
" follow — through the first line holding nothing but whitespace before
" """: nothing inside is escaped or highlighted. It is declared after the
" string region, which starts at the same quote, so the block wins there.
syntax region zhexTextBlock start=/""">\?\%(\s\|#.*\)*$/ end=/^\s*"""/
" A text with values (#518): the braces of a value hold program, {{ and }} are
" the braces themselves. The regions begin at the $, before the quote, so they
" win over the two above. A value's region holds itself for a map's braces.
syntax region zhexTextValue matchgroup=zhexEscape start=/{/ end=/}/ contained oneline contains=TOP,zhexComment
syntax match zhexBraceEscape /{{\|}}/ contained
syntax region zhexText start=/\$"/ skip=/\\./ end=/"/ oneline contains=zhexEscape,zhexTextValue,zhexBraceEscape
syntax region zhexTextLines start=/\$""">\?\%(\s\|#.*\)*$/ end=/^\s*"""/ contains=zhexTextValue,zhexBraceEscape
syntax match zhexEscape /\\\%([abfnrtv\\"]\|[0-7]\{3}\|x[0-9A-Fa-f]\{2}\|u[0-9A-Fa-f]\{4}\|U[0-9A-Fa-f]\{8}\)/ contained
syntax match zhexComment /#.*/ contains=@Spell
" A line in the middle of a text block shows only from its first line on that
" it is text.
syntax sync fromstart

highlight default link zhexIdentifier Identifier
highlight default link zhexFunction Function
highlight default link zhexDefinition Function
highlight default link zhexParameter Identifier
highlight default link zhexFieldName Identifier
highlight default link zhexKeyword Keyword
highlight default link zhexType Type
highlight default link zhexBoolean Boolean
highlight default link zhexBuiltin Function
highlight default link zhexNumber Number
highlight default link zhexOperator Operator
highlight default link zhexDelimiter Delimiter
highlight default link zhexString String
highlight default link zhexTextBlock String
highlight default link zhexText String
highlight default link zhexTextLines String
highlight default link zhexBraceEscape SpecialChar
highlight default link zhexEscape SpecialChar
highlight default link zhexComment Comment

let b:current_syntax = 'zhex'
