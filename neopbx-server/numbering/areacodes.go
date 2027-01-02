package numbering

import (
	"embed"
	"strings"
	"sync"
)

//go:embed areas/*.txt
var areaFiles embed.FS

// areaCodes are the area codes of each country that has a file in areas/,
// without the national prefix.
var areaCodes = sync.OnceValue(func() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	entries, _ := areaFiles.ReadDir("areas")
	for _, e := range entries {
		raw, err := areaFiles.ReadFile("areas/" + e.Name())
		if err != nil {
			continue
		}
		codes := map[string]bool{}
		for line := range strings.Lines(string(raw)) {
			if strings.HasPrefix(line, "#") {
				continue
			}
			for _, code := range strings.Fields(line) {
				codes[code] = true
			}
		}
		out[strings.ToUpper(strings.TrimSuffix(e.Name(), ".txt"))] = codes
	}
	return out
})

// HasAreaCodes reports whether the plan knows its country's area codes.
func (p *Plan) HasAreaCodes() bool { return len(areaCodes()[p.Country]) > 0 }

// Subscriber is an E.164 number of the plan's country without its area code,
// as people dial it in the same town: 23125000 for +493023125000. It is false
// for a number of another country, a mobile, toll-free or other number that
// has no area code, and in a country whose codes the plan does not know. Where
// one code starts with another (0212 and 02129) the longer one is the number's.
func (p *Plan) Subscriber(e164 string) (string, bool) {
	if !p.Domestic(e164) {
		return "", false
	}
	codes := areaCodes()[p.Country]
	nsn := e164[1+len(p.CountryCode):]
	for i := len(nsn) - 1; i > 0; i-- {
		if codes[nsn[:i]] {
			return nsn[i:], true
		}
	}
	return "", false
}
