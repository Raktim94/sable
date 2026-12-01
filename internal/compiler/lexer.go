package compiler

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type TokKind int

const (
	EOF TokKind = iota
	IDENT
	INT
	FLOAT
	STRING
	INTERP
	SEMI // explicit ';' or inserted at newline
	// punctuation
	LPAREN
	RPAREN
	LBRACE
	RBRACE
	COMMA
	COLON
	DOT
	ARROW
	QUESTION
	ASSIGN
	PLUS
	MINUS
	STAR
	SLASH
	PERCENT
	EQ
	NE
	LT
	LE
	GT
	GE
	ANDAND
	OROR
	COALESCE // ??
	BANG
	// keywords
	KW_FN
	KW_LET
	KW_VAR
	KW_IF
	KW_ELSE
	KW_WHILE
	KW_RETURN
	KW_STRUCT
	KW_TRUE
	KW_FALSE
	KW_NONE
	KW_BREAK
	KW_CONTINUE
	KW_ENUM
	KW_CONST
	AMP
	PIPE
	CARET
	SHL
	SHR
	KW_IMPORT
	KW_FOR
	KW_IN
	DOTDOT
	PLUSEQ
	MINUSEQ
	STAREQ
	SLASHEQ
	PERCENTEQ
	LBRACKET
	RBRACKET
	KW_MATCH
	KW_DEFER
	KW_TRAIT
	KW_IMPL
	FATARROW
)

var keywords = map[string]TokKind{
	"fn": KW_FN, "let": KW_LET, "var": KW_VAR, "if": KW_IF, "else": KW_ELSE,
	"while": KW_WHILE, "return": KW_RETURN, "struct": KW_STRUCT,
	"true": KW_TRUE, "false": KW_FALSE, "none": KW_NONE,
	"break": KW_BREAK, "continue": KW_CONTINUE, "enum": KW_ENUM, "const": KW_CONST, "import": KW_IMPORT, "for": KW_FOR, "in": KW_IN, "match": KW_MATCH, "defer": KW_DEFER, "trait": KW_TRAIT, "impl": KW_IMPL,
}

// InterpPart is a piece of an interpolated string "text ${expr} text".
type InterpPart struct {
	Lit  string // literal text (when Src == "")
	Src  string // expression source
	Off  Pos    // position of Src in the file
	IsEx bool
}

type Token struct {
	Parts      []InterpPart
	F          float64
	Kind       TokKind
	Text       string // identifier name, or decoded string contents
	Int        int64
	Start, End Pos
}

type lexer struct {
	src  string
	i    int
	line int
	col  int
	ds   *Diagnostics
	toks []Token
}

func (l *lexer) pos() Pos { return Pos{l.i, l.line, l.col} }

func (l *lexer) adv() byte {
	c := l.src[l.i]
	l.i++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func isLetter(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

// needsSemi reports whether a newline after this token ends a statement
// (same rule as Go's automatic semicolon insertion).
func needsSemi(k TokKind) bool {
	switch k {
	case IDENT, INT, FLOAT, STRING, INTERP, RPAREN, RBRACKET, RBRACE, QUESTION, BANG, KW_TRUE, KW_FALSE, KW_NONE,
		KW_RETURN, KW_BREAK, KW_CONTINUE:
		return true
	}
	return false
}

// Lex converts source to tokens. Invalid characters produce E0001 diagnostics.
func Lex(src string, ds *Diagnostics) []Token {
	l := &lexer{src: src, line: 1, col: 1, ds: ds}
	for l.i < len(l.src) {
		c := l.src[l.i]
		switch {
		case c == '\n':
			if n := len(l.toks); n > 0 && needsSemi(l.toks[n-1].Kind) {
				p := l.pos()
				l.toks = append(l.toks, Token{Kind: SEMI, Start: p, End: p})
			}
			l.adv()
		case c == ' ' || c == '\t' || c == '\r':
			l.adv()
		case c == '/' && l.i+1 < len(l.src) && l.src[l.i+1] == '/':
			for l.i < len(l.src) && l.src[l.i] != '\n' {
				l.adv()
			}
		case isLetter(c):
			s := l.pos()
			for l.i < len(l.src) && (isLetter(l.src[l.i]) || isDigit(l.src[l.i])) {
				l.adv()
			}
			text := l.src[s.Off:l.i]
			k := IDENT
			if kw, ok := keywords[text]; ok {
				k = kw
			}
			l.toks = append(l.toks, Token{Kind: k, Text: text, Start: s, End: l.pos()})
		case isDigit(c):
			s := l.pos()
			if c == '0' && l.i+1 < len(l.src) && (l.src[l.i+1] == 'x' || l.src[l.i+1] == 'X') {
				l.adv()
				l.adv()
				for l.i < len(l.src) && (isDigit(l.src[l.i]) || l.src[l.i] == '_' || (l.src[l.i]|32 >= 'a' && l.src[l.i]|32 <= 'f')) {
					l.adv()
				}
			} else {
				for l.i < len(l.src) && (isDigit(l.src[l.i]) || l.src[l.i] == '_') {
					l.adv()
				}
			}
			if !strings.HasPrefix(l.src[s.Off:l.i], "0x") && !strings.HasPrefix(l.src[s.Off:l.i], "0X") {
				isFloat := false
				if l.i+1 < len(l.src) && l.src[l.i] == '.' && isDigit(l.src[l.i+1]) { // 1.5 (but not 1..5)
					isFloat = true
					l.adv()
					for l.i < len(l.src) && (isDigit(l.src[l.i]) || l.src[l.i] == '_') {
						l.adv()
					}
				}
				if l.i < len(l.src) && (l.src[l.i] == 'e' || l.src[l.i] == 'E') {
					j := l.i + 1
					if j < len(l.src) && (l.src[j] == '+' || l.src[j] == '-') {
						j++
					}
					if j < len(l.src) && isDigit(l.src[j]) {
						isFloat = true
						for l.i < j {
							l.adv()
						}
						for l.i < len(l.src) && isDigit(l.src[l.i]) {
							l.adv()
						}
					}
				}
				if isFloat {
					ftext := strings.ReplaceAll(l.src[s.Off:l.i], "_", "")
					fv, err := strconv.ParseFloat(ftext, 64)
					if err != nil {
						ds.add("E0002", "syntax", s, l.pos(), "float literal out of range")
					}
					l.toks = append(l.toks, Token{Kind: FLOAT, F: fv, Text: ftext, Start: s, End: l.pos()})
					continue
				}
			}
			text := strings.ReplaceAll(l.src[s.Off:l.i], "_", "")
			v, err := strconv.ParseInt(text, 0, 64)
			if err != nil {
				ds.add("E0002", "syntax", s, l.pos(), "integer literal out of range for Int (64-bit signed)")
			}
			l.toks = append(l.toks, Token{Kind: INT, Int: v, Text: text, Start: s, End: l.pos()})
		case c == '"':
			l.lexString()
		case c == '\'':
			l.lexChar()
		case c == '`':
			l.lexRaw()
		default:
			l.lexPunct()
		}
	}
	p := l.pos()
	if n := len(l.toks); n > 0 && needsSemi(l.toks[n-1].Kind) {
		l.toks = append(l.toks, Token{Kind: SEMI, Start: p, End: p})
	}
	l.toks = append(l.toks, Token{Kind: EOF, Start: p, End: p})
	return l.toks
}

// lexChar lexes a character literal such as 'a', '\n' or 'é' into an Int token holding the code point.
func (l *lexer) lexChar() {
	s := l.pos()
	l.adv()
	if l.i >= len(l.src) || l.src[l.i] == '\n' {
		l.ds.add("E0003", "syntax", s, l.pos(), "unterminated character literal")
		return
	}
	var v int64
	if l.src[l.i] == '\\' {
		l.adv()
		if l.i >= len(l.src) {
			l.ds.add("E0003", "syntax", s, l.pos(), "unterminated character literal")
			return
		}
		e := l.adv()
		switch e {
		case 'n':
			v = 10
		case 't':
			v = 9
		case 'r':
			v = 13
		case '0':
			v = 0
		case '\\', '\'', '"':
			v = int64(e)
		default:
			l.ds.add("E0004", "syntax", s, l.pos(), fmt.Sprintf("unknown escape `\\%c` in character literal", e))
		}
	} else {
		r, size := utf8.DecodeRuneInString(l.src[l.i:])
		v = int64(r)
		for k := 0; k < size; k++ {
			l.adv()
		}
	}
	if l.i >= len(l.src) || l.src[l.i] != '\'' {
		l.ds.add("E0003", "syntax", s, l.pos(), "character literal must contain exactly one character and end with `'`")
		return
	}
	l.adv()
	l.toks = append(l.toks, Token{Kind: INT, Int: v, Text: l.src[s.Off:l.i], Start: s, End: l.pos()})
}

// lexRaw lexes a `raw string`: any characters (including newlines), no escapes, no interpolation.
func (l *lexer) lexRaw() {
	s := l.pos()
	l.adv()
	start := l.i
	for l.i < len(l.src) && l.src[l.i] != '`' {
		l.adv()
	}
	if l.i >= len(l.src) {
		l.ds.add("E0003", "syntax", s, l.pos(), "unterminated raw string literal")
		return
	}
	text := l.src[start:l.i]
	l.adv()
	l.toks = append(l.toks, Token{Kind: STRING, Text: text, Start: s, End: l.pos()})
}

func (l *lexer) lexString() {
	s := l.pos()
	l.adv()
	var sb strings.Builder
	var parts []InterpPart
	for {
		if l.i >= len(l.src) || l.src[l.i] == '\n' {
			l.ds.add("E0003", "syntax", s, l.pos(), "unterminated string literal")
			break
		}
		cp := l.pos()
		c := l.adv()
		if c == '"' {
			break
		}
		if c == '$' && l.i < len(l.src) && l.src[l.i] == '{' {
			l.adv()
			start := l.pos()
			depth := 1
			for l.i < len(l.src) && l.src[l.i] != '\n' {
				if l.src[l.i] == '{' {
					depth++
				} else if l.src[l.i] == '}' {
					depth--
					if depth == 0 {
						break
					}
				}
				l.adv()
			}
			if depth != 0 {
				l.ds.add("E0003", "syntax", cp, l.pos(), "unterminated `${` in string")
				break
			}
			if sb.Len() > 0 {
				parts = append(parts, InterpPart{Lit: sb.String()})
				sb.Reset()
			}
			parts = append(parts, InterpPart{Src: l.src[start.Off:l.i], Off: start, IsEx: true})
			l.adv() // closing }
			continue
		}
		if c == '\\' && l.i < len(l.src) {
			e := l.adv()
			switch e {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case '\\':
				sb.WriteByte('\\')
			case '"':
				sb.WriteByte('"')
			case '$':
				sb.WriteByte('$')
			case '0':
				sb.WriteByte(0)
			default:
				l.ds.add("E0004", "syntax", cp, l.pos(), "unknown escape sequence \\"+string(e))
			}
			continue
		}
		sb.WriteByte(c)
	}
	if len(parts) > 0 {
		if sb.Len() > 0 {
			parts = append(parts, InterpPart{Lit: sb.String()})
		}
		l.toks = append(l.toks, Token{Kind: INTERP, Parts: parts, Start: s, End: l.pos()})
		return
	}
	l.toks = append(l.toks, Token{Kind: STRING, Text: sb.String(), Start: s, End: l.pos()})
}

func (l *lexer) lexPunct() {
	s := l.pos()
	two := ""
	if l.i+1 < len(l.src) {
		two = l.src[l.i : l.i+2]
	}
	twoMap := map[string]TokKind{"->": ARROW, "<<": SHL, ">>": SHR, "..": DOTDOT, "+=": PLUSEQ, "-=": MINUSEQ, "*=": STAREQ, "/=": SLASHEQ, "%=": PERCENTEQ, "=>": FATARROW, "==": EQ, "!=": NE, "<=": LE, ">=": GE, "&&": ANDAND, "||": OROR, "??": COALESCE}
	if k, ok := twoMap[two]; ok {
		l.adv()
		l.adv()
		l.toks = append(l.toks, Token{Kind: k, Text: two, Start: s, End: l.pos()})
		return
	}
	oneMap := map[byte]TokKind{'&': AMP, '|': PIPE, '^': CARET, '[': LBRACKET, ']': RBRACKET, '(': LPAREN, ')': RPAREN, '{': LBRACE, '}': RBRACE, ',': COMMA, ':': COLON,
		'.': DOT, '?': QUESTION, '=': ASSIGN, '+': PLUS, '-': MINUS, '*': STAR, '/': SLASH, '%': PERCENT,
		'<': LT, '>': GT, '!': BANG, ';': SEMI}
	c := l.src[l.i]
	if k, ok := oneMap[c]; ok {
		l.adv()
		l.toks = append(l.toks, Token{Kind: k, Text: string(c), Start: s, End: l.pos()})
		return
	}
	l.adv()
	l.ds.add("E0001", "syntax", s, l.pos(), "unexpected character "+strconv.QuoteRune(rune(c)))
}

func init() { _ = strconv.Itoa }
