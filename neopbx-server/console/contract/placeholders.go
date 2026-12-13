package contract

import (
	"regexp"
	"sort"
	"strings"
)

// Ids, times and tokens differ between two servers, and between SQLite and
// PostgreSQL, so a golden holds a placeholder in their place. The rules go
// by the API's conventions (docs/server.md, "Answers"), so they need no
// list per route:
//
//   - An id is the string value of a member named id or ending in _id, and
//     each string of a member ending in _ids. It becomes "{name}" when it
//     is the value of the variable name a case captured in the same turn
//     (so a golden shows that the user read is the user created), else
//     "<id>". An id that is not a string stays as it is, and the schema
//     check finds it.
//   - A time is a string that is an API time, RFC 3339 in UTC with
//     milliseconds and Z, like 2026-12-05T14:03:05.123Z. It becomes
//     "<time>". A time in any other form stays, and the next run differs.
//   - A token is the string value of a member named token, secret or
//     challenge, or ending in _token or _secret, when it has the form of a
//     token (16 or more letters, digits and _-+/=. without spaces), and
//     each string of recovery_codes. It becomes "<token>", after its
//     prefix when it has
//     one of a few lower-case letters and an underscore ("npt_<token>").
//     A value already masked as a known secret ({secret:name}) stays. The
//     same value elsewhere in the answer, as in an otpauth:// address,
//     becomes "<token>" too, and so does the part after "#" of an address
//     when it is a token of 16 characters or more (a password link,
//     <base>/set-password#<token>).
//
// Answers are compared after the same rules, so a placeholder only says
// that the value is there and has its form.

// The placeholders.
const (
	idPlaceholder    = "<id>"
	timePlaceholder  = "<time>"
	tokenPlaceholder = "<token>"
)

// apiTime is the one form of a time in the API.
var apiTime = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}Z$`)

// tokenPrefix is the part of a token that names its kind: npt_.
var tokenPrefix = regexp.MustCompile(`^[a-z]{2,5}_`)

var localReleaseFeed = regexp.MustCompile(`^http://<client-ip>:[23][0-9]{4}$`)

func isIDKey(key string) bool { return key == "id" || strings.HasSuffix(key, "_id") }

// tokenShape is the form of a token: no spaces, no words.
var tokenShape = regexp.MustCompile(`^[A-Za-z0-9_+/=.-]{16,}$`)

func isTokenKey(key string) bool {
	switch key {
	case "token", "secret", "challenge":
		return true
	}
	return strings.HasSuffix(key, "_token") || strings.HasSuffix(key, "_secret")
}

// variableNames maps the text value of each variable to "{name}", for
// ids. When two variables hold the same value, the first name in order
// wins.
func variableNames(vars variables) map[string]string {
	names := make([]string, 0, len(vars))
	for name := range vars {
		names = append(names, name)
	}
	sort.Strings(names)
	out := map[string]string{}
	for _, name := range names {
		if text, ok := vars[name].(string); ok && text != "" {
			if _, taken := out[text]; !taken {
				out[text] = "{" + name + "}"
			}
		}
	}
	return out
}

// withPlaceholders returns a decoded JSON value with the placeholders in
// place. It changes value.
func withPlaceholders(value any, names map[string]string) any {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			switch text, isText := child.(string); {
			case isText && key == "value" && v["name"] == "NEOPBX_UPDATE_SOURCE" && localReleaseFeed.MatchString(text):
				v[key] = "http://<client-ip>:<port>"
			case isText && isIDKey(key):
				v[key] = idText(text, names)
			case isText && isTokenKey(key) && tokenShape.MatchString(text):
				v[key] = tokenText(text)
			case strings.HasSuffix(key, "_ids"):
				v[key] = eachString(child, func(s string) string { return idText(s, names) })
			case key == "recovery_codes":
				v[key] = eachString(child, tokenText)
			default:
				v[key] = withPlaceholders(child, names)
			}
		}
	case []any:
		for i, child := range v {
			v[i] = withPlaceholders(child, names)
		}
	case string:
		if apiTime.MatchString(v) {
			return timePlaceholder
		}
		return tokenFragment.ReplaceAllString(v, "${1}#"+tokenPlaceholder)
	}
	return value
}

// tokenFragment is an address whose part after "#" is a token.
var tokenFragment = regexp.MustCompile(`^(\S*)#[A-Za-z0-9_-]{16,}$`)

func eachString(value any, replace func(string) string) any {
	list, ok := value.([]any)
	if !ok {
		return value
	}
	for i, element := range list {
		if s, ok := element.(string); ok {
			list[i] = replace(s)
		}
	}
	return list
}

func idText(s string, names map[string]string) string {
	if s == "" || isPlaceholder(s) {
		return s
	}
	if name, ok := names[s]; ok {
		return name
	}
	return idPlaceholder
}

func tokenText(s string) string {
	if s == "" || isPlaceholder(s) {
		return s
	}
	return tokenPrefix.FindString(s) + tokenPlaceholder
}

// isPlaceholder reports a string that is a placeholder of the suite as a
// whole: <time>, {secret:totp}, {user}.
func isPlaceholder(s string) bool {
	return len(s) > 2 && ((s[0] == '<' && s[len(s)-1] == '>') || (s[0] == '{' && s[len(s)-1] == '}'))
}

// placeheld is an answer with the placeholders in its JSON body.
func placeheld(a Answer, vars variables) Answer {
	if a.Body.Kind != BodyJSON {
		return a
	}
	value, err := decodeJSON(a.Body.JSON)
	if err != nil {
		return a
	}
	tokens := map[string]bool{}
	collectTokens(value, tokens)
	value = withPlaceholders(value, variableNames(vars))
	if len(tokens) > 0 {
		pairs := make([]string, 0, 2*len(tokens))
		for _, t := range sortedTokens(tokens) {
			pairs = append(pairs, t, tokenPlaceholder)
		}
		value = replaceInStrings(value, strings.NewReplacer(pairs...))
	}
	a.Body.JSON = encodeJSON(value)
	return a
}

// minTokenLength is the shortest token whose value is looked for in the
// rest of an answer; a shorter one could stand there by chance.
const minTokenLength = 8

// collectTokens finds the values of the token members of a JSON value.
func collectTokens(value any, into map[string]bool) {
	add := func(v any) {
		if s, ok := v.(string); ok && len(s) >= minTokenLength && !isPlaceholder(s) {
			into[s] = true
			into[strings.TrimPrefix(s, tokenPrefix.FindString(s))] = true
		}
	}
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			switch {
			case isTokenKey(key):
				if text, ok := child.(string); ok && tokenShape.MatchString(text) {
					add(child)
				}
			case key == "recovery_codes":
				if list, ok := child.([]any); ok {
					for _, code := range list {
						add(code)
					}
				}
			default:
				collectTokens(child, into)
			}
		}
	case []any:
		for _, child := range v {
			collectTokens(child, into)
		}
	}
}

// sortedTokens lists the tokens longest first, so a token that holds
// another is replaced as a whole.
func sortedTokens(tokens map[string]bool) []string {
	out := make([]string, 0, len(tokens))
	for t := range tokens {
		if len(t) >= minTokenLength {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}

// replaceInStrings runs a replacer over every string of a JSON value.
func replaceInStrings(value any, r *strings.Replacer) any {
	switch v := value.(type) {
	case string:
		return r.Replace(v)
	case map[string]any:
		for key, child := range v {
			v[key] = replaceInStrings(child, r)
		}
	case []any:
		for i, child := range v {
			v[i] = replaceInStrings(child, r)
		}
	}
	return value
}
