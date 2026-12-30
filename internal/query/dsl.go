package query

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/getSafiq/go-log-aggregator/internal/model"
)

// Expr is a compiled query DSL AST node.
type Expr interface {
	Eval(e model.LogEntry) bool
	RequiredTerms() []string
}

type MatchAllExpr struct{}

func (MatchAllExpr) Eval(model.LogEntry) bool { return true }
func (MatchAllExpr) RequiredTerms() []string  { return nil }

type AndExpr struct{ Left, Right Expr }

func (a AndExpr) Eval(e model.LogEntry) bool { return a.Left.Eval(e) && a.Right.Eval(e) }
func (a AndExpr) RequiredTerms() []string {
	return append(a.Left.RequiredTerms(), a.Right.RequiredTerms()...)
}

type OrExpr struct{ Left, Right Expr }

func (o OrExpr) Eval(e model.LogEntry) bool { return o.Left.Eval(e) || o.Right.Eval(e) }
func (OrExpr) RequiredTerms() []string      { return nil }

type NotExpr struct{ Inner Expr }

func (n NotExpr) Eval(e model.LogEntry) bool { return !n.Inner.Eval(e) }
func (NotExpr) RequiredTerms() []string      { return nil }

type TermExpr struct{ Term string }

func (t TermExpr) Eval(e model.LogEntry) bool {
	needle := strings.ToLower(t.Term)
	if strings.Contains(strings.ToLower(e.Message), needle) {
		return true
	}
	for _, v := range e.Fields {
		if strings.Contains(strings.ToLower(v), needle) {
			return true
		}
	}
	return false
}
func (t TermExpr) RequiredTerms() []string {
	return Tokenize(t.Term)
}

// PrefixExpr matches the start of a token, including when a boolean expression
// cannot be narrowed down using the index (for example, NOT time*).
type PrefixExpr struct{ Prefix string }

func (p PrefixExpr) Eval(e model.LogEntry) bool {
	matches := func(text string) bool {
		for _, token := range Tokenize(text) {
			if strings.HasPrefix(token, p.Prefix) {
				return true
			}
		}
		return false
	}
	if matches(e.Message) {
		return true
	}
	for _, v := range e.Fields {
		if matches(v) {
			return true
		}
	}
	return false
}

func (p PrefixExpr) RequiredTerms() []string { return []string{p.Prefix + "*"} }

type PhraseExpr struct{ Phrase string }

func (p PhraseExpr) Eval(e model.LogEntry) bool {
	return strings.Contains(strings.ToLower(e.Message), strings.ToLower(p.Phrase))
}
func (p PhraseExpr) RequiredTerms() []string {
	return Tokenize(p.Phrase)
}

type FieldExpr struct{ Field, Value string }

func (f FieldExpr) Eval(e model.LogEntry) bool {
	val := strings.ToLower(f.Value)
	switch strings.ToLower(f.Field) {
	case "level":
		return strings.ToLower(e.Level) == val
	case "service":
		return strings.ToLower(e.Service) == val
	case "message":
		return strings.Contains(strings.ToLower(e.Message), val)
	default:
		key := strings.TrimPrefix(f.Field, "field.")
		v, ok := e.Fields[key]
		return ok && strings.EqualFold(v, f.Value)
	}
}
func (FieldExpr) RequiredTerms() []string { return nil }

// Tokenize splits text into lowercase alphanumeric tokens for inverted indexing.
func Tokenize(text string) []string {
	var tokens []string
	var buf strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			buf.WriteRune(r)
		} else if buf.Len() > 0 {
			tokens = append(tokens, buf.String())
			buf.Reset()
		}
	}
	if buf.Len() > 0 {
		tokens = append(tokens, buf.String())
	}
	return tokens
}

type tokKind int

const (
	tokWord tokKind = iota
	tokPhrase
	tokField
	tokAnd
	tokOr
	tokNot
	tokLParen
	tokRParen
)

type token struct {
	kind  tokKind
	val   string
	field string
}

// Parse compiles a query DSL string into an executable Expr AST.
// Supports AND, OR, NOT, parentheses, quoted phrases, prefix terms, and key:value field filters.
func Parse(input string) (Expr, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || trimmed == "*" {
		return MatchAllExpr{}, nil
	}
	toks, err := lex(trimmed)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	expr, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.toks) {
		return nil, fmt.Errorf("unexpected token %q", p.toks[p.pos].val)
	}
	return expr, nil
}

func lex(s string) ([]token, error) {
	var out []token
	i := 0
	for i < len(s) {
		ch := s[i]
		if unicode.IsSpace(rune(ch)) {
			i++
			continue
		}
		if ch == '(' {
			out = append(out, token{kind: tokLParen, val: "("})
			i++
			continue
		}
		if ch == ')' {
			out = append(out, token{kind: tokRParen, val: ")"})
			i++
			continue
		}
		if ch == '"' {
			i++
			start := i
			for i < len(s) && s[i] != '"' {
				i++
			}
			if i >= len(s) {
				return nil, errors.New("unterminated quoted phrase")
			}
			out = append(out, token{kind: tokPhrase, val: s[start:i]})
			i++
			continue
		}
		start := i
		for i < len(s) && !unicode.IsSpace(rune(s[i])) && s[i] != '(' && s[i] != ')' {
			i++
		}
		word := s[start:i]
		switch strings.ToUpper(word) {
		case "AND":
			out = append(out, token{kind: tokAnd, val: word})
		case "OR":
			out = append(out, token{kind: tokOr, val: word})
		case "NOT":
			out = append(out, token{kind: tokNot, val: word})
		default:
			if idx := strings.IndexByte(word, ':'); idx > 0 && idx < len(word)-1 {
				out = append(out, token{
					kind:  tokField,
					field: word[:idx],
					val:   strings.Trim(word[idx+1:], `"`),
				})
			} else {
				out = append(out, token{kind: tokWord, val: word})
			}
		}
	}
	return out, nil
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) parseOr() (Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.pos < len(p.toks) && p.toks[p.pos].kind == tokOr {
		p.pos++
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = OrExpr{Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.pos < len(p.toks) {
		k := p.toks[p.pos].kind
		if k == tokAnd {
			p.pos++
			right, err := p.parseUnary()
			if err != nil {
				return nil, err
			}
			left = AndExpr{Left: left, Right: right}
		} else if k == tokWord || k == tokPhrase || k == tokField || k == tokNot || k == tokLParen {
			// Implicit AND between adjacent terms
			right, err := p.parseUnary()
			if err != nil {
				return nil, err
			}
			left = AndExpr{Left: left, Right: right}
		} else {
			break
		}
	}
	return left, nil
}

func (p *parser) parseUnary() (Expr, error) {
	if p.pos < len(p.toks) && p.toks[p.pos].kind == tokNot {
		p.pos++
		inner, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return NotExpr{Inner: inner}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (Expr, error) {
	if p.pos >= len(p.toks) {
		return nil, errors.New("unexpected end of query")
	}
	t := p.toks[p.pos]
	p.pos++
	switch t.kind {
	case tokLParen:
		expr, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.pos >= len(p.toks) || p.toks[p.pos].kind != tokRParen {
			return nil, errors.New("missing closing parenthesis ')'")
		}
		p.pos++
		return expr, nil
	case tokPhrase:
		return PhraseExpr{Phrase: t.val}, nil
	case tokField:
		return FieldExpr{Field: t.field, Value: t.val}, nil
	case tokWord:
		if prefix, ok := strings.CutSuffix(t.val, "*"); ok {
			tokens := Tokenize(prefix)
			if len(tokens) == 1 && tokens[0] == strings.ToLower(prefix) {
				return PrefixExpr{Prefix: tokens[0]}, nil
			}
		}
		return TermExpr{Term: t.val}, nil
	default:
		return nil, fmt.Errorf("unexpected token %q", t.val)
	}
}
