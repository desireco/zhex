(identifier) @variable
(word_definition name: (identifier) @function)
(call_expression function: (identifier) @function)
(call_expression function: (field_expression field: (identifier) @function))
(bare_call function: (identifier) @function)
(parameter name: (identifier) @variable.parameter)
(named_argument name: (identifier) @property)
(inline_record_type_field name: (identifier) @property)
(inline_record_literal_field name: (identifier) @property)
(destructure_field name: (identifier) @property)
(destructure_field binding: (identifier) @variable)
(type) @type
(error_type) @type
"Result" @type
(integer) @number
(boolean) @boolean
(string) @string
(text_block) @string
(text_with_values) @string
(escape_sequence) @string.escape
(comment) @comment

(needs_line) @keyword
["word" "type" "record" "choice" "match" "case" "use" "let" "var" "const" "if" "then" "elif" "else" "for" "while" "in" "flow" "with" "try" "catch" "return" "defer"] @keyword
(break_statement) @keyword
(continue_statement) @keyword
(pass_statement) @keyword
(else_header) @keyword
(collect_expression) @keyword
["and" "or" "not" "is" "+" "-" "*" "/" "%" "==" "!=" "<" "<=" ">" ">=" "=" "+=" "-=" "->" "|>" "..."] @operator
["(" ")" "[" "]" "{" "}"] @punctuation.bracket
["," ":"] @punctuation.delimiter
"range" "file.stream" @function
(text_value ["{" "}"] @punctuation.special)
