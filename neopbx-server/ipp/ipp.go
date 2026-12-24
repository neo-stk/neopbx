// Package ipp speaks the Internet Printing Protocol: its messages
// (RFC 8010) and, as a client, printing on a printer in the network
// (IPP Everywhere, AirPrint). The desktop app's printer (package
// faxprinter) answers with the same messages.
package ipp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// The tags of IPP (RFC 8010).
const (
	TagOperation   = 0x01
	TagJob         = 0x02
	TagEnd         = 0x03
	TagPrinter     = 0x04
	TagUnsupported = 0x05

	TagUnsupportedValue = 0x10
	TagUnknown          = 0x12
	TagNoValue          = 0x13

	TagInteger          = 0x21
	TagBoolean          = 0x22
	TagEnum             = 0x23
	TagOctetString      = 0x30
	TagDateTime         = 0x31
	TagResolution       = 0x32
	TagRange            = 0x33
	TagBegCollection    = 0x34
	TagTextWithLanguage = 0x35
	TagNameWithLanguage = 0x36
	TagEndCollection    = 0x37
	TagText             = 0x41
	TagName             = 0x42
	TagKeyword          = 0x44
	TagURI              = 0x45
	TagURIScheme        = 0x46
	TagCharset          = 0x47
	TagLanguage         = 0x48
	TagMimeType         = 0x49
	TagMemberName       = 0x4a
)

// Resolution is an IPP resolution; Units 3 is dots per inch.
type Resolution struct{ X, Y, Units int32 }

// Range is an IPP rangeOfInteger.
type Range struct{ Lower, Upper int32 }

// Attr is an attribute: its value tag, its name and its values. A value
// is an int32, a bool, a string, []byte, time.Time, Resolution, Range,
// []Attr (a collection's members) or nil (out of band).
type Attr struct {
	Tag    byte
	Name   string
	Values []any
}

// Group is a group of attributes.
type Group struct {
	Tag   byte
	Attrs []Attr
}

// Message is an IPP request or response with the document data after it.
type Message struct {
	Major, Minor byte
	// Code is the operation of a request, the status of a response.
	Code      uint16
	RequestID int32
	Groups    []Group
	Data      []byte
}

// ErrParse is a message that does not read.
var ErrParse = errors.New("ipp: the message does not read")

// The limits of a message: far over what a print request needs.
const (
	maxAttrs  = 4096
	maxValues = 16384
	maxDepth  = 8
)

type reader struct {
	b             []byte
	pos           int
	attrs, values int
}

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.b) {
		return nil, fmt.Errorf("%w: it ends early", ErrParse)
	}
	v := r.b[r.pos : r.pos+n]
	r.pos += n
	return v, nil
}

func (r *reader) u8() (byte, error) {
	v, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return v[0], nil
}

func (r *reader) u16() (int, error) {
	v, err := r.take(2)
	if err != nil {
		return 0, err
	}
	return int(binary.BigEndian.Uint16(v)), nil
}

func isStringTag(t byte) bool {
	switch t {
	case TagText, TagName, TagKeyword, TagURI, TagURIScheme, TagCharset, TagLanguage, TagMimeType, TagMemberName:
		return true
	}
	return false
}

func decodeValue(tag byte, raw []byte) (any, error) {
	bad := func(what string) error { return fmt.Errorf("%w: %s of the wrong size", ErrParse, what) }
	switch tag {
	case TagInteger, TagEnum:
		if len(raw) != 4 {
			return nil, bad("an integer")
		}
		return int32(binary.BigEndian.Uint32(raw)), nil
	case TagBoolean:
		if len(raw) != 1 {
			return nil, bad("a boolean")
		}
		return raw[0] != 0, nil
	case TagDateTime:
		if len(raw) != 11 {
			return nil, bad("a date")
		}
		off := time.Duration(int(raw[9])*60+int(raw[10])) * time.Minute
		if raw[8] == '-' {
			off = -off
		}
		t := time.Date(int(binary.BigEndian.Uint16(raw)), time.Month(raw[2]), int(raw[3]), int(raw[4]), int(raw[5]), int(raw[6]), int(raw[7])*100_000_000, time.UTC)
		return t.Add(-off), nil
	case TagResolution:
		if len(raw) != 9 {
			return nil, bad("a resolution")
		}
		return Resolution{int32(binary.BigEndian.Uint32(raw)), int32(binary.BigEndian.Uint32(raw[4:])), int32(raw[8])}, nil
	case TagRange:
		if len(raw) != 8 {
			return nil, bad("a range")
		}
		return Range{int32(binary.BigEndian.Uint32(raw)), int32(binary.BigEndian.Uint32(raw[4:]))}, nil
	case TagTextWithLanguage, TagNameWithLanguage:
		if len(raw) < 4 {
			return nil, bad("a value with language")
		}
		ln := int(binary.BigEndian.Uint16(raw))
		if 4+ln > len(raw) {
			return nil, bad("a value with language")
		}
		tl := int(binary.BigEndian.Uint16(raw[2+ln:]))
		if 4+ln+tl != len(raw) {
			return nil, bad("a value with language")
		}
		return string(raw[4+ln:]), nil
	case TagUnsupportedValue, TagUnknown, TagNoValue:
		return nil, nil
	}
	if isStringTag(tag) {
		return string(raw), nil
	}
	return append([]byte(nil), raw...), nil
}

func (r *reader) collection(depth int) ([]Attr, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("%w: collections nested too deep", ErrParse)
	}
	var members []Attr
	cur := -1
	for {
		tag, err := r.u8()
		if err != nil {
			return nil, err
		}
		if tag <= 0x0f {
			return nil, fmt.Errorf("%w: a collection without its end", ErrParse)
		}
		nl, err := r.u16()
		if err != nil {
			return nil, err
		}
		if nl != 0 {
			return nil, fmt.Errorf("%w: a named attribute in a collection", ErrParse)
		}
		vl, err := r.u16()
		if err != nil {
			return nil, err
		}
		raw, err := r.take(vl)
		if err != nil {
			return nil, err
		}
		switch tag {
		case TagEndCollection:
			return members, nil
		case TagMemberName:
			if vl == 0 {
				return nil, fmt.Errorf("%w: a member without a name", ErrParse)
			}
			r.attrs++
			if r.attrs > maxAttrs {
				return nil, fmt.Errorf("%w: too many attributes", ErrParse)
			}
			members = append(members, Attr{Name: string(raw)})
			cur = len(members) - 1
			continue
		}
		if cur < 0 {
			return nil, fmt.Errorf("%w: a member value without a name", ErrParse)
		}
		r.values++
		if r.values > maxValues {
			return nil, fmt.Errorf("%w: too many values", ErrParse)
		}
		if members[cur].Tag == 0 {
			members[cur].Tag = tag
		}
		var v any
		if tag == TagBegCollection {
			v, err = r.collection(depth + 1)
		} else {
			v, err = decodeValue(tag, raw)
		}
		if err != nil {
			return nil, err
		}
		members[cur].Values = append(members[cur].Values, v)
	}
}

// Decode reads a message; everything after the end tag is the document.
func Decode(b []byte) (*Message, error) {
	if len(b) < 9 {
		return nil, fmt.Errorf("%w: too short", ErrParse)
	}
	m := &Message{Major: b[0], Minor: b[1], Code: binary.BigEndian.Uint16(b[2:]), RequestID: int32(binary.BigEndian.Uint32(b[4:]))}
	r := &reader{b: b, pos: 8}
	g := -1
	last := -1
	for {
		tag, err := r.u8()
		if err != nil {
			return nil, err
		}
		if tag == TagEnd {
			break
		}
		if tag <= 0x0f {
			if tag == 0 {
				return nil, fmt.Errorf("%w: a reserved delimiter", ErrParse)
			}
			m.Groups = append(m.Groups, Group{Tag: tag})
			g = len(m.Groups) - 1
			last = -1
			continue
		}
		if g < 0 {
			return nil, fmt.Errorf("%w: an attribute outside a group", ErrParse)
		}
		nl, err := r.u16()
		if err != nil {
			return nil, err
		}
		name, err := r.take(nl)
		if err != nil {
			return nil, err
		}
		vl, err := r.u16()
		if err != nil {
			return nil, err
		}
		raw, err := r.take(vl)
		if err != nil {
			return nil, err
		}
		r.values++
		if r.values > maxValues {
			return nil, fmt.Errorf("%w: too many values", ErrParse)
		}
		var v any
		switch tag {
		case TagBegCollection:
			if vl != 0 {
				return nil, fmt.Errorf("%w: a collection with a value", ErrParse)
			}
			v, err = r.collection(1)
		case TagEndCollection, TagMemberName:
			err = fmt.Errorf("%w: a collection member outside a collection", ErrParse)
		default:
			v, err = decodeValue(tag, raw)
		}
		if err != nil {
			return nil, err
		}
		grp := &m.Groups[g]
		if nl == 0 {
			if last < 0 {
				return nil, fmt.Errorf("%w: an additional value without an attribute", ErrParse)
			}
			grp.Attrs[last].Values = append(grp.Attrs[last].Values, v)
			continue
		}
		r.attrs++
		if r.attrs > maxAttrs {
			return nil, fmt.Errorf("%w: too many attributes", ErrParse)
		}
		grp.Attrs = append(grp.Attrs, Attr{Tag: tag, Name: string(name), Values: []any{v}})
		last = len(grp.Attrs) - 1
	}
	m.Data = b[r.pos:]
	return m, nil
}

func encodeValue(tag byte, v any) []byte {
	switch tag {
	case TagInteger, TagEnum:
		b := make([]byte, 4)
		binary.BigEndian.PutUint32(b, uint32(ToInt32(v)))
		return b
	case TagBoolean:
		if t, _ := v.(bool); t {
			return []byte{1}
		}
		return []byte{0}
	case TagDateTime:
		t, _ := v.(time.Time)
		t = t.UTC()
		b := make([]byte, 11)
		binary.BigEndian.PutUint16(b, uint16(t.Year()))
		b[2], b[3], b[4], b[5], b[6] = byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second())
		b[7] = byte(t.Nanosecond() / 100_000_000)
		b[8] = '+'
		return b
	case TagResolution:
		r, _ := v.(Resolution)
		b := make([]byte, 9)
		binary.BigEndian.PutUint32(b, uint32(r.X))
		binary.BigEndian.PutUint32(b[4:], uint32(r.Y))
		b[8] = byte(r.Units)
		return b
	case TagRange:
		r, _ := v.(Range)
		b := make([]byte, 8)
		binary.BigEndian.PutUint32(b, uint32(r.Lower))
		binary.BigEndian.PutUint32(b[4:], uint32(r.Upper))
		return b
	case TagUnsupportedValue, TagUnknown, TagNoValue:
		return nil
	}
	switch x := v.(type) {
	case string:
		return []byte(x)
	case []byte:
		return x
	}
	return nil
}

// ToInt32 is a value as an integer, 0 when it is none.
func ToInt32(v any) int32 {
	switch x := v.(type) {
	case int32:
		return x
	case int:
		return int32(x)
	case int64:
		return int32(x)
	}
	return 0
}

func putItem(out []byte, tag byte, name string, value []byte) []byte {
	out = append(out, tag)
	out = binary.BigEndian.AppendUint16(out, uint16(len(name)))
	out = append(out, name...)
	out = binary.BigEndian.AppendUint16(out, uint16(len(value)))
	return append(out, value...)
}

func putAttr(out []byte, a Attr) []byte {
	for i, v := range a.Values {
		name := ""
		if i == 0 {
			name = a.Name
		}
		if a.Tag != TagBegCollection {
			out = putItem(out, a.Tag, name, encodeValue(a.Tag, v))
			continue
		}
		out = putItem(out, TagBegCollection, name, nil)
		members, _ := v.([]Attr)
		for _, m := range members {
			out = putItem(out, TagMemberName, "", []byte(m.Name))
			for _, mv := range m.Values {
				if m.Tag == TagBegCollection {
					out = putAttr(out, Attr{Tag: m.Tag, Values: []any{mv}})
				} else {
					out = putItem(out, m.Tag, "", encodeValue(m.Tag, mv))
				}
			}
		}
		out = putItem(out, TagEndCollection, "", nil)
	}
	return out
}

// Encode writes a message.
func Encode(m *Message) []byte {
	out := []byte{m.Major, m.Minor}
	out = binary.BigEndian.AppendUint16(out, m.Code)
	out = binary.BigEndian.AppendUint32(out, uint32(m.RequestID))
	for _, g := range m.Groups {
		out = append(out, g.Tag)
		for _, a := range g.Attrs {
			out = putAttr(out, a)
		}
	}
	out = append(out, TagEnd)
	return append(out, m.Data...)
}

// Find returns the first attribute of a name in the groups of a tag.
func (m *Message) Find(group byte, name string) *Attr {
	for gi := range m.Groups {
		if m.Groups[gi].Tag != group {
			continue
		}
		for ai := range m.Groups[gi].Attrs {
			if m.Groups[gi].Attrs[ai].Name == name {
				return &m.Groups[gi].Attrs[ai]
			}
		}
	}
	return nil
}

// First returns an attribute's first value, nil when it has none.
func (a *Attr) First() any {
	if a == nil || len(a.Values) == 0 {
		return nil
	}
	return a.Values[0]
}

// Str is the first value as text, "" when it is none.
func (a *Attr) Str() string { s, _ := a.First().(string); return s }

// Attribute builders, so answers read like the specification's tables.
func AInt(n string, v ...int32) Attr  { return Attr{TagInteger, n, anys(v)} }
func AEnum(n string, v ...int32) Attr { return Attr{TagEnum, n, anys(v)} }
func ABool(n string, v bool) Attr     { return Attr{TagBoolean, n, []any{v}} }
func AKw(n string, v ...string) Attr  { return Attr{TagKeyword, n, anys(v)} }
func AText(n string, v ...string) Attr {
	return Attr{TagText, n, anys(v)}
}
func AName(n string, v ...string) Attr    { return Attr{TagName, n, anys(v)} }
func AURI(n string, v ...string) Attr     { return Attr{TagURI, n, anys(v)} }
func AScheme(n string, v ...string) Attr  { return Attr{TagURIScheme, n, anys(v)} }
func ACharset(n string, v ...string) Attr { return Attr{TagCharset, n, anys(v)} }
func ALang(n string, v ...string) Attr    { return Attr{TagLanguage, n, anys(v)} }
func AMime(n string, v ...string) Attr    { return Attr{TagMimeType, n, anys(v)} }
func AOctets(n string, v ...[]byte) Attr  { return Attr{TagOctetString, n, anys(v)} }
func ADate(n string, v time.Time) Attr    { return Attr{TagDateTime, n, []any{v}} }
func ARes(n string, v ...Resolution) Attr { return Attr{TagResolution, n, anys(v)} }
func ARange(n string, v ...Range) Attr    { return Attr{TagRange, n, anys(v)} }
func ACol(n string, v ...[]Attr) Attr     { return Attr{TagBegCollection, n, anys(v)} }
func ANoValue(n string) Attr              { return Attr{TagNoValue, n, []any{nil}} }
func AUnknown(n string) Attr              { return Attr{TagUnknown, n, []any{nil}} }

func anys[T any](v []T) []any {
	out := make([]any, len(v))
	for i := range v {
		out[i] = v[i]
	}
	return out
}
