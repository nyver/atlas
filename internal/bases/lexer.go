package bases

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tokenKind uint8

const (
	tokEOF tokenKind = iota
	tokIdent
	tokString
	tokKey
	tokNumber
	tokLParen
	tokRParen
	tokComma
	tokStar
	tokPlus
	tokMinus
	tokSlash
	tokOp // = != < <= > >=
)

type token struct {
	kind      tokenKind
	text      string // decoded value for strings/keys, raw for others
	start     int
	end       int
	line, col int
}

func isIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isIdentPart(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isSimpleKey(value string) bool {
	if value == "" {
		return false
	}
	for index, r := range value {
		if index == 0 {
			if !isIdentStart(r) {
				return false
			}
		} else if !isIdentPart(r) {
			return false
		}
	}
	return !reservedWords[strings.ToUpper(value)]
}

func quoteJSON(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(encoded)
}

var reservedWords = map[string]bool{
	"FROM": true, "WHERE": true, "SELECT": true, "AS": true, "AND": true,
	"GROUP": true, "BY": true, "ORDER": true, "ASC": true, "DESC": true,
	"TOTALS": true, "SUM": true, "COUNT": true, "AVG": true, "VIEW": true,
	"TABLE": true, "KANBAN": true, "CALENDAR": true, "GALLERY": true,
	"DATE": true, "TRUE": true, "FALSE": true,
}

func isReserved(value string) bool {
	return reservedWords[strings.ToUpper(value)]
}

type lexer struct {
	text string
	pos  int
	line int
	col  int
}

func lex(text string) ([]token, error) {
	l := lexer{text: text, line: 1, col: 1}
	var tokens []token
	for {
		l.skipSpace()
		if l.pos >= len(l.text) {
			tokens = append(tokens, token{kind: tokEOF, start: l.pos, end: l.pos, line: l.line, col: l.col})
			return tokens, nil
		}
		start, line, col := l.pos, l.line, l.col
		r, size := utf8.DecodeRuneInString(l.text[l.pos:])
		if r == utf8.RuneError && size == 1 {
			return nil, syntaxError(line, col, "Недопустимый символ UTF-8 в запросе.")
		}
		switch {
		case isIdentStart(r):
			l.advanceRune(r, size)
			for l.pos < len(l.text) {
				next, nextSize := utf8.DecodeRuneInString(l.text[l.pos:])
				if !isIdentPart(next) {
					break
				}
				l.advanceRune(next, nextSize)
			}
			tokens = append(tokens, token{kind: tokIdent, text: l.text[start:l.pos], start: start, end: l.pos, line: line, col: col})
		case r == '"':
			value, err := l.scanQuoted(start, line, col)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, token{kind: tokString, text: value, start: start, end: l.pos, line: line, col: col})
		case r == '[':
			l.advanceRune(r, size)
			if l.pos >= len(l.text) || l.text[l.pos] != '"' {
				return nil, syntaxError(line, col, "Ключ в квадратных скобках должен содержать строку в двойных кавычках: [\"ключ\"].")
			}
			value, err := l.scanQuoted(l.pos, l.line, l.col)
			if err != nil {
				return nil, err
			}
			if l.pos >= len(l.text) || l.text[l.pos] != ']' {
				return nil, syntaxError(line, col, "Не закрыта квадратная скобка после ключа.")
			}
			l.advanceRune(']', 1)
			tokens = append(tokens, token{kind: tokKey, text: value, start: start, end: l.pos, line: line, col: col})
		case r >= '0' && r <= '9':
			l.scanNumber()
			tokens = append(tokens, token{kind: tokNumber, text: l.text[start:l.pos], start: start, end: l.pos, line: line, col: col})
		case r == '.' && l.pos+1 < len(l.text) && l.text[l.pos+1] >= '0' && l.text[l.pos+1] <= '9':
			l.scanNumber()
			tokens = append(tokens, token{kind: tokNumber, text: l.text[start:l.pos], start: start, end: l.pos, line: line, col: col})
		case r == '(':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokLParen, text: "(", start: start, end: l.pos, line: line, col: col})
		case r == ')':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokRParen, text: ")", start: start, end: l.pos, line: line, col: col})
		case r == ',':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokComma, text: ",", start: start, end: l.pos, line: line, col: col})
		case r == '*':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokStar, text: "*", start: start, end: l.pos, line: line, col: col})
		case r == '+':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokPlus, text: "+", start: start, end: l.pos, line: line, col: col})
		case r == '-':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokMinus, text: "-", start: start, end: l.pos, line: line, col: col})
		case r == '/':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokSlash, text: "/", start: start, end: l.pos, line: line, col: col})
		case r == '=':
			l.advanceRune(r, size)
			tokens = append(tokens, token{kind: tokOp, text: "=", start: start, end: l.pos, line: line, col: col})
		case r == '!' || r == '<' || r == '>':
			l.advanceRune(r, size)
			op := string(r)
			if l.pos < len(l.text) && l.text[l.pos] == '=' {
				l.advanceRune('=', 1)
				op += "="
			}
			if op == "!" {
				return nil, syntaxError(line, col, "Неизвестная операция «!». Используйте !=.")
			}
			tokens = append(tokens, token{kind: tokOp, text: op, start: start, end: l.pos, line: line, col: col})
		default:
			return nil, syntaxError(line, col, "Неожиданный символ %q.", string(r))
		}
	}
}

func (l *lexer) advanceRune(r rune, size int) {
	l.pos += size
	if r == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
}

func (l *lexer) skipSpace() {
	for l.pos < len(l.text) {
		r, size := utf8.DecodeRuneInString(l.text[l.pos:])
		if r != ' ' && r != '\t' && r != '\r' && r != '\n' {
			return
		}
		l.advanceRune(r, size)
	}
}

// scanQuoted scans a JSON string literal, including the opening quote.
func (l *lexer) scanQuoted(start, line, col int) (string, error) {
	if l.pos >= len(l.text) || l.text[l.pos] != '"' {
		return "", syntaxError(line, col, "Ожидалась строка в двойных кавычках.")
	}
	l.advanceRune('"', 1)
	for l.pos < len(l.text) {
		r, size := utf8.DecodeRuneInString(l.text[l.pos:])
		if r == '\\' {
			l.advanceRune(r, size)
			if l.pos >= len(l.text) {
				return "", syntaxError(line, col, "Строка не закрыта.")
			}
			escaped, escapedSize := utf8.DecodeRuneInString(l.text[l.pos:])
			if escaped == '\n' || escaped == '\r' {
				return "", syntaxError(l.line, l.col, "Недопустимый перевод строки в строковом литерале.")
			}
			l.advanceRune(escaped, escapedSize)
			continue
		}
		if r == '"' {
			l.advanceRune(r, size)
			raw := l.text[start:l.pos]
			var decoded string
			if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
				return "", syntaxError(line, col, "Некорректное экранирование строки: используйте JSON-экранирование.")
			}
			return decoded, nil
		}
		if r == '\n' || r == '\r' {
			return "", syntaxError(line, col, "Строка не закрыта до конца строки.")
		}
		l.advanceRune(r, size)
	}
	return "", syntaxError(line, col, "Строка не закрыта.")
}

func (l *lexer) scanNumber() {
	seenDot := false
	for l.pos < len(l.text) {
		r, size := utf8.DecodeRuneInString(l.text[l.pos:])
		switch {
		case r >= '0' && r <= '9':
			l.advanceRune(r, size)
		case r == '.' && !seenDot:
			seenDot = true
			l.advanceRune(r, size)
		case r == 'e' || r == 'E':
			l.advanceRune(r, size)
			if l.pos < len(l.text) && (l.text[l.pos] == '+' || l.text[l.pos] == '-') {
				l.advanceRune(rune(l.text[l.pos]), 1)
			}
		default:
			return
		}
	}
}
