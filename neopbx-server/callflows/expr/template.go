package expr

import (
	"regexp"
	"strconv"
	"strings"
)

// Template is text with expressions in double braces: "Hello {{caller.name}}".
// A template made for an HTTP request may also name the flow's secrets as
// {{secret.NAME}}; they are filled in only when the request is sent, and
// every other rendering shows them as SecretMask.
type Template struct {
	src   string
	parts []part
}

type part struct {
	text   string
	expr   *Expr
	secret string
	pos    int
}

// SecretMask stands for a secret in what people see: traces, logs, the
// journal.
const SecretMask = "••••"

var reSecret = regexp.MustCompile(`^secret\.([a-z][a-z0-9_]{0,39})$`)

// SecretName reports whether s names a secret ("secret.api_key") and
// returns the secret's name.
func SecretName(s string) (string, bool) {
	m := reSecret.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// ParseTemplate reads a template. With secrets, {{secret.NAME}} is allowed.
func ParseTemplate(src string, secrets bool) (*Template, error) {
	if len(src) > MaxLength {
		return nil, &Error{Code: CodeTooLong, Pos: -1, Want: strconv.Itoa(MaxLength), Got: strconv.Itoa(len(src))}
	}
	t := &Template{src: src}
	rest, off := src, 0
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			if rest != "" {
				t.parts = append(t.parts, part{text: rest, pos: off})
			}
			return t, nil
		}
		if i > 0 {
			t.parts = append(t.parts, part{text: rest[:i], pos: off})
		}
		j := strings.Index(rest[i+2:], "}}")
		if j < 0 {
			return nil, errorAt(off+i, CodeUnterminated, "{{")
		}
		inner := rest[i+2 : i+2+j]
		if name, ok := SecretName(inner); ok {
			if !secrets {
				return nil, errorAt(off+i, CodeSecret, "secret."+name)
			}
			t.parts = append(t.parts, part{secret: name, pos: off + i})
		} else {
			e, err := Parse(inner)
			if err != nil {
				if pe, ok := AsError(err); ok && pe.Pos >= 0 {
					pe.Pos += off + i + 2
				}
				return nil, err
			}
			t.parts = append(t.parts, part{expr: e, pos: off + i})
		}
		next := i + 2 + j + 2
		rest, off = rest[next:], off+next
	}
}

// Source is the template's text.
func (t *Template) Source() string { return t.src }

// Secrets lists the secrets the template names.
func (t *Template) Secrets() []string {
	var out []string
	for _, p := range t.parts {
		if p.secret != "" {
			out = append(out, p.secret)
		}
	}
	return out
}

// Fixed reports whether the template is plain text without an expression.
func (t *Template) Fixed() bool {
	for _, p := range t.parts {
		if p.expr != nil || p.secret != "" {
			return false
		}
	}
	return true
}

// Names lists the variables the template reads.
func (t *Template) Names() []string {
	var out []string
	for _, p := range t.parts {
		if p.expr != nil {
			out = append(out, p.expr.Names()...)
		}
	}
	return out
}

// Check checks every expression of the template.
func (t *Template) Check(types Types) error {
	for _, p := range t.parts {
		if p.expr == nil {
			continue
		}
		if _, err := p.expr.Check(types); err != nil {
			if pe, ok := AsError(err); ok && pe.Pos >= 0 {
				pe.Pos += p.pos + 2
			}
			return err
		}
	}
	return nil
}

// Render fills the template in. secret returns a secret's value; nil
// shows every secret as SecretMask. escape, when set, is applied to every
// value an expression gives (a URL's query escaping), not to the text
// around it.
func (t *Template) Render(env Env, secret func(name string) (string, bool), escape func(string) string) (string, error) {
	var b strings.Builder
	for _, p := range t.parts {
		var s string
		switch {
		case p.expr != nil:
			v, err := p.expr.Eval(env)
			if err != nil {
				return "", err
			}
			s = v.Text()
			if escape != nil {
				s = escape(s)
			}
		case p.secret != "":
			s = SecretMask
			if secret != nil {
				v, ok := secret(p.secret)
				if !ok {
					return "", &Error{Code: CodeUnknownName, Pos: p.pos, Arg: "secret." + p.secret}
				}
				s = v
				if escape != nil {
					s = escape(s)
				}
			}
		default:
			s = p.text
		}
		if b.Len()+len(s) > MaxString {
			return "", &Error{Code: CodeStringTooLong, Pos: p.pos}
		}
		b.WriteString(s)
	}
	return b.String(), nil
}
