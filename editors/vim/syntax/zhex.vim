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
syntax keyword zhexKeyword type record choice collect match case use let var const if elif else for while in flow with try catch return break continue defer
syntax keyword zhexType Int Bool String Bytes Unit Buffer File Lock NetListener NetRequest NetResponseWriter NetResponse NetStream Error Result List Array Map Option Date Time Duration Instant TimeZone ZonedDateTime InputError ParseError FileError BufferError
syntax keyword zhexBoolean true false
syntax keyword zhexOperator and or not
syntax keyword zhexBuiltin array.length array.new array.rank array.resize array.select array.shape buffer.add-line buffer.append buffer.append-bytes buffer.byte-length buffer.clear buffer.line buffer.line-count buffer.new buffer.set-line buffer.to-bytes buffer.to-text buffer.to-text-lossy bytes.at bytes.concat bytes.empty bytes.from-list bytes.from-utf8 bytes.length bytes.slice bytes.to-list bytes.to-utf8 bytes.to-utf8-lossy encoding.base64-decode encoding.base64-encode encoding.base64url-decode encoding.base64url-encode encoding.form-decode encoding.form-encode encoding.hex-decode encoding.hex-encode encoding.url-decode encoding.url-encode hash.hmac-sha256 hash.sha256 random.secure-bytes random.secure-int random.uuid check.equal check.fail check.false check.not-equal check.true console.arg console.args-count console.err console.err-write console.exit console.fail console.write date.add-days date.new date.parse date.to-string duration.between duration.from-milliseconds duration.new duration.parse duration.sleep duration.to-milliseconds duration.to-string env.all env.get env.load err error.cause error.code error.column error.detail error.file error.has-cause error.line error.message error.new error.operation error.wrap file.base file.close file.delete file.delete-folder file.directory-of file.exists file.extension file.free-space file.join file.list file.lock file.make-folder file.make-folder-private file.move file.open file.open-bytes file.read file.read-bytes file.read-chunk file.read-line file.read-lossy file.set-mode file.size file.stream file.sync file.unlock file.write file.write-private file.write-bytes instant.add-duration instant.now instant.parse instant.to-string int.and int.count-trailing-zeros int.mod-floor int.or int.popcount int.shift-left int.shift-right int.to-string int.xor json.decode json.encode json.parse list.all list.any list.append list.append-all list.concat list.contains list.filter list.find list.first list.fold list.insert list.last list.length list.map list.map-indexed list.new list.remove-at list.reverse list.slice list.sort list.sort-by list.sort-with list.try-map list.unique list.zip-with map.contains map.into map.keys map.length map.put map.remove map.values net.accept net.close-listener net.close-request net.close-response net.fetch net.finish-response net.headers net.listen net.method net.port net.request-headers net.request-stream net.request-url net.respond net.respond-stream net.status net.status-text net.url net.write-chunk net.response-stream ok print proc.close-stdin proc.kill proc.open-url proc.read-line proc.run proc.spawn proc.wait proc.write-bytes proc.write-line range read-line set.add set.contains set.length set.new set.remove set.values terminal.enter-raw terminal.leave-raw terminal.read-key terminal.size terminal.stderr-is-tty terminal.stdin-is-tty terminal.stdout-is-tty text.code-at text.contains text.ends-with text.from-code-points text.index-of text.insert text.join text.length text.line-count text.lower text.pad-left text.pad-right text.remove text.repeat text.replace text.reverse text.sentences text.slice text.split text.starts-with text.to-code-points text.to-int text.trim text.upper text.word-count text.wrap time.new time.parse time.to-string timezone.load timezone.name xml.decode zoned.add-days zoned.add-duration zoned.in-zone zoned.instant zoned.new zoned.to-string
syntax match zhexNumber /\%([A-Za-z0-9_.]\)\@<!\(0[xX][0-9a-fA-F]\%(_\?[0-9a-fA-F]\)*\|0[oO][0-7]\%(_\?[0-7]\)*\|0[bB][01]\%(_\?[01]\)*\|[0-9]\%(_\?[0-9]\)*\)\%([A-Za-z0-9_.]\)\@!/
syntax match zhexOperator /\.\.\.\||>\|->\|==\|!=\|<=\|>=\|[-+*\/%<>=]/
syntax match zhexDelimiter /[()\[\]{},:]/
syntax region zhexString start=/"/ skip=/\\./ end=/"/ oneline contains=zhexEscape
syntax match zhexEscape /\\\%([abfnrtv\\"]\|[0-7]\{3}\|x[0-9A-Fa-f]\{2}\|u[0-9A-Fa-f]\{4}\|U[0-9A-Fa-f]\{8}\)/ contained
syntax match zhexComment /#.*/ contains=@Spell

highlight default link zhexIdentifier Identifier
highlight default link zhexFunction Function
highlight default link zhexDefinition Function
highlight default link zhexParameter Identifier
highlight default link zhexKeyword Keyword
highlight default link zhexType Type
highlight default link zhexBoolean Boolean
highlight default link zhexBuiltin Function
highlight default link zhexNumber Number
highlight default link zhexOperator Operator
highlight default link zhexDelimiter Delimiter
highlight default link zhexString String
highlight default link zhexEscape SpecialChar
highlight default link zhexComment Comment

let b:current_syntax = 'zhex'
