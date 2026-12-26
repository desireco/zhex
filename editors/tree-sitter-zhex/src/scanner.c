// Decides what a line break is, as internal/lang/lexer.go does: with a (, [ or
// { open it is whitespace; otherwise it is the token that ends a statement. The
// brackets are scanned here so that the open ones can be counted. It also
// reads a whole """ text block as one token (#507), and a $""" block in pieces
// around its values (#518).

#include "tree_sitter/parser.h"

// In the order of `externals` in grammar.js.
enum TokenType {
  NEWLINE,
  LINE_BREAK,
  OPEN_PAREN,
  CLOSE_PAREN,
  OPEN_BRACKET,
  CLOSE_BRACKET,
  OPEN_BRACE,
  CLOSE_BRACE,
  STRING_CLOSE,
  TEXT_BLOCK,
  VALUE_OPEN,
  BLOCK_OPEN,
  BLOCK_TEXT,
  BLOCK_CLOSE,
  ERROR_SENTINEL,
};

typedef struct {
  uint16_t depth;
} Scanner;

void *tree_sitter_zhex_external_scanner_create(void) { return calloc(1, sizeof(Scanner)); }

void tree_sitter_zhex_external_scanner_destroy(void *payload) { free(payload); }

unsigned tree_sitter_zhex_external_scanner_serialize(void *payload, char *buffer) {
  Scanner *scanner = payload;
  buffer[0] = (char)(scanner->depth & 0xff);
  buffer[1] = (char)(scanner->depth >> 8);
  return 2;
}

void tree_sitter_zhex_external_scanner_deserialize(void *payload, const char *buffer, unsigned length) {
  Scanner *scanner = payload;
  scanner->depth = 0;
  if (length == 2) {
    scanner->depth = (uint16_t)((uint8_t)buffer[0] | (uint16_t)((uint8_t)buffer[1] << 8));
  }
}

static bool is_blank(int32_t c) { return c == ' ' || c == '\t' || c == '\r'; }

static bool is_name_start(int32_t c) {
  return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_';
}

static bool is_name_part(int32_t c) {
  return is_name_start(c) || (c >= '0' && c <= '9') || c == '-' || c == '.';
}

// Reports whether the text ahead is a statement keyword followed by a name, as
// in `word total` or `let x`. No valid program has that inside brackets (a
// keyword there is a field name, followed by `:`), so it means a bracket above
// is still unclosed, usually one being typed.
static bool starts_statement(TSLexer *lexer) {
  static const char *const keywords[] = {
    "const", "defer", "let", "return", "type", "use", "var", "while", "word",
  };
  char name[8];
  unsigned length = 0;
  while (is_name_part(lexer->lookahead)) {
    if (length == sizeof(name) - 1) return false;
    name[length++] = (char)lexer->lookahead;
    lexer->advance(lexer, false);
  }
  name[length] = '\0';
  if (!is_blank(lexer->lookahead)) return false;
  while (is_blank(lexer->lookahead)) lexer->advance(lexer, false);
  if (!is_name_start(lexer->lookahead)) return false;
  for (unsigned i = 0; i < sizeof(keywords) / sizeof(keywords[0]); i++) {
    const char *a = keywords[i], *b = name;
    while (*a && *a == *b) a++, b++;
    if (*a == *b) return true;
  }
  return false;
}

// Advances over three quotes.
static bool three_quotes(TSLexer *lexer) {
  for (int i = 0; i < 3; i++) {
    if (lexer->lookahead != '"') return false;
    lexer->advance(lexer, false);
  }
  return true;
}

// Reads the next piece of a $""" block: the text up to a value or the closing
// line, the { of a value, or the closing line with the line break before it.
static bool scan_block_piece(Scanner *scanner, TSLexer *lexer) {
  bool has_text = false;
  lexer->result_symbol = BLOCK_TEXT;
  for (;;) {
    lexer->mark_end(lexer);
    if (lexer->eof(lexer)) return has_text;
    if (lexer->lookahead == '\n') {
      lexer->advance(lexer, false);
      while (is_blank(lexer->lookahead)) lexer->advance(lexer, false);
      if (lexer->lookahead == '"' && three_quotes(lexer)) {
        if (!has_text) {
          lexer->mark_end(lexer);
          lexer->result_symbol = BLOCK_CLOSE;
        }
        return true;
      }
    } else if (lexer->lookahead == '{') {
      lexer->advance(lexer, false);
      if (lexer->lookahead != '{') {
        if (!has_text) {
          lexer->mark_end(lexer);
          lexer->result_symbol = VALUE_OPEN;
          if (scanner->depth < UINT16_MAX) scanner->depth++;
        }
        return true;
      }
      lexer->advance(lexer, false);
    } else {
      lexer->advance(lexer, false);
    }
    has_text = true;
  }
}

bool tree_sitter_zhex_external_scanner_scan(void *payload, TSLexer *lexer, const bool *valid_symbols) {
  Scanner *scanner = payload;
  bool recovering = valid_symbols[ERROR_SENTINEL];

  // Inside a string nothing but the closing quote is ours, and a newline is an
  // unterminated string at any depth. Returning the statement newline, which no
  // string can take, reports it; returning nothing would let tree-sitter lex the
  // position again as error recovery and accept the newline as whitespace.
  if (valid_symbols[STRING_CLOSE] && !recovering) {
    while (lexer->lookahead == '\r') lexer->advance(lexer, true);
    if (lexer->lookahead == '"') {
      lexer->result_symbol = STRING_CLOSE;
    } else if (lexer->lookahead == '\n') {
      scanner->depth = 0;
      lexer->result_symbol = NEWLINE;
    } else if (lexer->lookahead == '{' && valid_symbols[VALUE_OPEN]) {
      lexer->advance(lexer, false);
      if (lexer->lookahead == '{') return false;
      if (scanner->depth < UINT16_MAX) scanner->depth++;
      lexer->result_symbol = VALUE_OPEN;
      return true;
    } else {
      return false;
    }
    lexer->advance(lexer, false);
    return true;
  }

  if (valid_symbols[BLOCK_TEXT] && !recovering) return scan_block_piece(scanner, lexer);

  while (is_blank(lexer->lookahead)) lexer->advance(lexer, true);

  // $""" alone at the end of its line; the token is the rest of the line. Any
  // other $" is a one-line text, which the grammar reads itself.
  if (valid_symbols[BLOCK_OPEN] && !recovering && lexer->lookahead == '$') {
    lexer->advance(lexer, false);
    if (!three_quotes(lexer)) return false;
    if (lexer->lookahead == '>') lexer->advance(lexer, false);
    while (is_blank(lexer->lookahead)) lexer->advance(lexer, false);
    if (lexer->lookahead == '#') {
      while (lexer->lookahead != '\n' && !lexer->eof(lexer)) lexer->advance(lexer, false);
    }
    if (lexer->lookahead != '\n' && !lexer->eof(lexer)) return false;
    lexer->mark_end(lexer);
    lexer->result_symbol = BLOCK_OPEN;
    return true;
  }

  // A text block: """ with nothing but spaces or a comment behind it on its
  // line opens one, and the token runs through the closing line — the first
  // line holding nothing but whitespace before """ (#507). Everything in
  // between is text, so newlines are content and no bracket counting
  // applies. Reaching the end without the closing line keeps what was
  // scanned: tree-sitter's error recovery shows the block as it is typed.
  if (valid_symbols[TEXT_BLOCK] && !recovering && lexer->lookahead == '"') {
    lexer->advance(lexer, false);
    if (lexer->lookahead == '"') {
      lexer->advance(lexer, false);
      if (lexer->lookahead == '"') {
        lexer->advance(lexer, false);
        if (lexer->lookahead == '>') lexer->advance(lexer, false);
        while (is_blank(lexer->lookahead)) lexer->advance(lexer, false);
        if (lexer->lookahead == '#') {
          while (lexer->lookahead != '\n' && lexer->lookahead != '\0') lexer->advance(lexer, false);
        }
        if (lexer->lookahead != '\n' && lexer->lookahead != '\0') return false;
        bool blank_so_far = true;
        for (;;) {
          if (lexer->lookahead == '\n') {
            lexer->advance(lexer, false);
            blank_so_far = true;
          } else if (lexer->lookahead == '\0') {
            break;
          } else if (is_blank(lexer->lookahead)) {
            lexer->advance(lexer, false);
          } else if (lexer->lookahead == '"' && blank_so_far) {
            lexer->advance(lexer, false);
            if (lexer->lookahead == '"') {
              lexer->advance(lexer, false);
              if (lexer->lookahead == '"') {
                lexer->advance(lexer, false);
                break;
              }
            }
            blank_so_far = false;
          } else {
            lexer->advance(lexer, false);
            blank_so_far = false;
          }
        }
        lexer->mark_end(lexer);
        lexer->result_symbol = TEXT_BLOCK;
        return true;
      }
    }
    return false;
  }

  enum TokenType bracket;
  switch (lexer->lookahead) {
    case '(': bracket = OPEN_PAREN; break;
    case ')': bracket = CLOSE_PAREN; break;
    case '[': bracket = OPEN_BRACKET; break;
    case ']': bracket = CLOSE_BRACKET; break;
    case '{': bracket = OPEN_BRACE; break;
    case '}': bracket = CLOSE_BRACE; break;
    case '\n':
      lexer->advance(lexer, false);
      if (scanner->depth == 0) {
        if (!valid_symbols[NEWLINE]) return false;
        lexer->result_symbol = NEWLINE;
        return true;
      }
      // Take the whole run of blank lines as one piece of whitespace.
      while (is_blank(lexer->lookahead) || lexer->lookahead == '\n') lexer->advance(lexer, false);
      lexer->mark_end(lexer);
      lexer->result_symbol = LINE_BREAK;
      if (starts_statement(lexer)) {
        // Give up on the unclosed bracket, so the damage stops here.
        scanner->depth = 0;
        lexer->result_symbol = NEWLINE;
      }
      return true;
    default:
      return false;
  }

  if (!valid_symbols[bracket]) return false;
  lexer->advance(lexer, false);
  if (bracket == OPEN_PAREN || bracket == OPEN_BRACKET || bracket == OPEN_BRACE) {
    if (scanner->depth < UINT16_MAX) scanner->depth++;
  } else if (scanner->depth > 0) {
    scanner->depth--;
  }
  lexer->result_symbol = (TSSymbol)bracket;
  return true;
}
