package expr

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Type is the type of a value.
type Type int

// The types. Any is a value whose type is known only when the flow runs,
// such as a value taken out of an HTTP answer.
const (
	Any Type = iota
	String
	Number
	Bool
)

// TypeNames are the types' names in documents and the API.
var TypeNames = map[Type]string{Any: "any", String: "string", Number: "number", Bool: "boolean"}

func (t Type) String() string { return TypeNames[t] }

// ParseType reads a type's name.
func ParseType(s string) (Type, bool) {
	for t, n := range TypeNames {
		if n == s {
			return t, true
		}
	}
	return Any, false
}

// Value is a string, a number or a boolean.
type Value struct {
	t Type
	s string
	n float64
	b bool
}

// Str, Num and Boolean make values.
func Str(s string) Value   { return Value{t: String, s: s} }
func Num(n float64) Value  { return Value{t: Number, n: n} }
func Boolean(b bool) Value { return Value{t: Bool, b: b} }
func (v Value) Type() Type { return v.t }
func (v Value) Number() float64 {
	return v.n
}
func (v Value) Bool() bool { return v.b }

// Text is the value as text: a number without trailing zeros, true or
// false, a string as it is.
func (v Value) Text() string {
	switch v.t {
	case String:
		return v.s
	case Number:
		return FormatNumber(v.n)
	case Bool:
		if v.b {
			return "true"
		}
		return "false"
	}
	return ""
}

// Truthy is the value as a condition: a boolean as it is, a number other
// than zero, a string that is not empty.
func (v Value) Truthy() bool {
	switch v.t {
	case Bool:
		return v.b
	case Number:
		return v.n != 0
	case String:
		return v.s != ""
	}
	return false
}

// FormatNumber writes a number the way the language reads it: whole
// numbers without a point, others with as few digits as hold the value.
func FormatNumber(n float64) string {
	if math.IsInf(n, 0) || math.IsNaN(n) {
		return "0"
	}
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// Convert turns v into a value of type t, as a variable of that type
// takes it: text to a number when it reads as one, anything to text, and
// "true", "false", numbers and empty or not empty strings to booleans.
func Convert(v Value, t Type) (Value, error) {
	if t == Any || v.t == t {
		return v, nil
	}
	switch t {
	case String:
		return Str(v.Text()), nil
	case Number:
		switch v.t {
		case String:
			n, err := strconv.ParseFloat(strings.TrimSpace(v.s), 64)
			if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
				return Value{}, &Error{Code: CodeNotANumber, Pos: -1, Arg: clip(v.s)}
			}
			return Num(n), nil
		case Bool:
			if v.b {
				return Num(1), nil
			}
			return Num(0), nil
		}
	case Bool:
		if v.t == String {
			switch strings.ToLower(strings.TrimSpace(v.s)) {
			case "true":
				return Boolean(true), nil
			case "false", "":
				return Boolean(false), nil
			}
		}
		return Boolean(v.Truthy()), nil
	}
	return Value{}, &Error{Code: CodeType, Pos: -1, Want: t.String(), Got: v.t.String()}
}

// Zero is the empty value of a type.
func Zero(t Type) Value {
	switch t {
	case Number:
		return Num(0)
	case Bool:
		return Boolean(false)
	}
	return Str("")
}

// MarshalJSON writes the value as JSON's string, number or boolean.
func (v Value) MarshalJSON() ([]byte, error) {
	switch v.t {
	case Number:
		return []byte(FormatNumber(v.n)), nil
	case Bool:
		return []byte(strconv.FormatBool(v.b)), nil
	}
	return json.Marshal(v.s)
}

// FromJSON makes a value from what encoding/json decoded into an any:
// strings, numbers and booleans as they are; anything else as its JSON
// text, so a flow can still keep it in a string.
func FromJSON(x any) Value {
	switch x := x.(type) {
	case string:
		return Str(x)
	case float64:
		return Num(x)
	case bool:
		return Boolean(x)
	case nil:
		return Str("")
	}
	b, err := json.Marshal(x)
	if err != nil {
		return Str("")
	}
	if len(b) > MaxString {
		return Str(Cut(string(b), MaxString))
	}
	return Str(string(b))
}

func clip(s string) string {
	if len(s) > 40 {
		return Cut(s, 40) + "…"
	}
	return s
}

// Cut shortens s to at most n bytes, never inside a character.
func Cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
