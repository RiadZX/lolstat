package opgg

import (
	"fmt"
	"strconv"
	"strings"
)

// OP.GG's MCP tools answer in a compact text notation instead of JSON:
//
//	class Data: summary,core_items
//	class CoreItems: ids,play
//	LolGetChampionAnalysis(Data(Summary(...),CoreItems([2510,4645],3657)))
//
// Each "class" line names a constructor's fields in order; the last line is
// one expression of constructor calls, lists, strings, numbers and null.
// Parse turns it into plain values: constructor calls become
// map[string]any keyed by field name, lists []any, numbers float64.

// Parse reads one tool answer.
func Parse(text string) (any, error) {
	classes := map[string][]string{}
	var expr []string
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(l, "class "); ok {
			name, fields, ok := strings.Cut(rest, ":")
			if !ok {
				return nil, fmt.Errorf("opgg: bad class line %q", l)
			}
			var fs []string
			for _, f := range strings.Split(fields, ",") {
				if f = strings.TrimSpace(f); f != "" {
					fs = append(fs, f)
				}
			}
			classes[strings.TrimSpace(name)] = fs
			continue
		}
		if l != "" {
			expr = append(expr, l)
		}
	}
	if len(expr) == 0 {
		return nil, fmt.Errorf("opgg: empty answer")
	}
	p := &parser{s: strings.Join(expr, ""), classes: classes}
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i != len(p.s) {
		return nil, fmt.Errorf("opgg: trailing text at %d", p.i)
	}
	return v, nil
}

type parser struct {
	s       string
	i       int
	classes map[string][]string
}

func (p *parser) space() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *parser) value() (any, error) {
	p.space()
	if p.i >= len(p.s) {
		return nil, fmt.Errorf("opgg: unexpected end")
	}
	switch c := p.s[p.i]; {
	case c == '"':
		return p.str()
	case c == '[':
		p.i++
		var out []any
		for {
			p.space()
			if p.i < len(p.s) && p.s[p.i] == ']' {
				p.i++
				return out, nil
			}
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			p.space()
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
			}
		}
	case c == '-' || c >= '0' && c <= '9':
		j := p.i + 1
		for j < len(p.s) && strings.IndexByte("0123456789.eE+-", p.s[j]) >= 0 {
			j++
		}
		f, err := strconv.ParseFloat(p.s[p.i:j], 64)
		if err != nil {
			return nil, fmt.Errorf("opgg: bad number %q", p.s[p.i:j])
		}
		p.i = j
		return f, nil
	default:
		j := p.i
		for j < len(p.s) && (p.s[j] == '_' || p.s[j] >= 'a' && p.s[j] <= 'z' || p.s[j] >= 'A' && p.s[j] <= 'Z' || p.s[j] >= '0' && p.s[j] <= '9') {
			j++
		}
		word := p.s[p.i:j]
		if word == "" {
			return nil, fmt.Errorf("opgg: unexpected %q at %d", c, p.i)
		}
		p.i = j
		switch word {
		case "null", "None":
			return nil, nil
		case "true", "True":
			return true, nil
		case "false", "False":
			return false, nil
		}
		p.space()
		if p.i >= len(p.s) || p.s[p.i] != '(' {
			return word, nil
		}
		p.i++
		fields := p.classes[word]
		out := map[string]any{}
		for n := 0; ; n++ {
			p.space()
			if p.i < len(p.s) && p.s[p.i] == ')' {
				p.i++
				return out, nil
			}
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			key := "_" + strconv.Itoa(n)
			if n < len(fields) {
				key = fields[n]
			}
			out[key] = v
			p.space()
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
			}
		}
	}
}

func (p *parser) str() (string, error) {
	var b strings.Builder
	p.i++ // opening quote
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch c {
		case '"':
			p.i++
			return b.String(), nil
		case '\\':
			if p.i+1 >= len(p.s) {
				return "", fmt.Errorf("opgg: bad escape")
			}
			p.i++
			switch e := p.s[p.i]; e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'u':
				if p.i+4 < len(p.s) {
					if r, err := strconv.ParseUint(p.s[p.i+1:p.i+5], 16, 32); err == nil {
						b.WriteRune(rune(r))
						p.i += 4
						break
					}
				}
				b.WriteByte(e)
			default:
				b.WriteByte(e)
			}
		default:
			b.WriteByte(c)
		}
		p.i++
	}
	return "", fmt.Errorf("opgg: unterminated string")
}

// small accessors for parsed values

func get(v any, path ...string) any {
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func strs(v any) []string {
	var out []string
	for _, x := range list(v) {
		out = append(out, str(x))
	}
	return out
}

func ints(v any) []int {
	var out []int
	for _, x := range list(v) {
		out = append(out, int(num(x)))
	}
	return out
}
