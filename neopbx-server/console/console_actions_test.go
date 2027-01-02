package console

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/openapi"
	"github.com/neo-stk/neopbx/neopbx-server/pbxcli"
)

// consoleCall is a request the web app makes, found in its source.
type consoleCall struct {
	method, path, where string
}

var (
	// methodOption is the method of a request's options, also as a
	// choice between two ("on ? 'POST' : 'DELETE'").
	methodOption = regexp.MustCompile(`method:\s*([^,}\n]*)`)
	methodWord   = regexp.MustCompile(`['"](GET|POST|PUT|PATCH|DELETE)['"]`)
	pathWord     = regexp.MustCompile(`^[a-z0-9-]+$`)
	quotedWord   = regexp.MustCompile(`'([^']*)'`)
)

// apiLiterals finds the string and template literals of code that start
// an API path, each as the paths it can be: a placeholder becomes {}, and
// a placeholder that chooses between words ("${reboot ? 'reboot' :
// 'resync'}") becomes each of them. end is where the literal ends.
func apiLiterals(code string) (out []struct {
	paths []string
	end   int
}) {
	for i := 0; i+6 < len(code); i++ {
		q := code[i]
		if (q != '\'' && q != '"' && q != '`') || !strings.HasPrefix(code[i+1:], "/api/") {
			continue
		}
		variants := []string{""}
		j := i + 1
		for ; j < len(code) && code[j] != q; j++ {
			if q == '`' && strings.HasPrefix(code[j:], "${") {
				depth, k := 0, j+1
				for ; k < len(code); k++ {
					if code[k] == '{' {
						depth++
					} else if code[k] == '}' {
						depth--
						if depth == 0 {
							break
						}
					}
				}
				inner := code[j+2 : min(k, len(code))]
				var words []string
				// the choices of a condition follow its "?"
				choices := inner
				if q := strings.Index(inner, "?"); q >= 0 {
					choices = inner[q:]
				}
				for _, m := range quotedWord.FindAllStringSubmatch(choices, -1) {
					if pathWord.MatchString(m[1]) {
						words = append(words, m[1])
					}
				}
				if len(words) < 2 {
					words = []string{"{}"}
				}
				if strings.Contains(inner, "?") && (strings.Contains(inner, "`") || strings.Contains(inner, "'?")) {
					// a query string built in place ends the path
					words = []string{"\x00"}
				}
				var next []string
				for _, v := range variants {
					for _, w := range words {
						next = append(next, v+w)
					}
				}
				variants = next
				j = k
				continue
			}
			for n := range variants {
				variants[n] += string(code[j])
			}
		}
		var paths []string
		for _, v := range variants {
			v, _, _ = strings.Cut(v, "\x00")
			v, _, _ = strings.Cut(v, "?")
			paths = append(paths, strings.TrimSuffix(v, "/"))
		}
		out = append(out, struct {
			paths []string
			end   int
		}{paths, j})
		i = j
	}
	return out
}

// consoleCalls scans the web app's source (src/lib and src/routes) for
// the API requests it makes: each literal path with the methods of the
// call's options, GET when it names none.
func consoleCalls(t *testing.T) []consoleCall {
	t.Helper()
	root := filepath.Join("..", "..", "web-ui", "src")
	var out []consoleCall
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !(strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".svelte")) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		code := string(b)
		rel, _ := filepath.Rel(root, path)
		for _, lit := range apiLiterals(code) {
			// the call's options follow the path up to the end of the
			// statement
			rest := code[min(lit.end+1, len(code)):]
			if semi := strings.Index(rest, ";"); semi >= 0 && semi < 400 {
				rest = rest[:semi]
			} else if len(rest) > 400 {
				rest = rest[:400]
			}
			methods := []string{"GET"}
			if mm := methodOption.FindStringSubmatch(rest); mm != nil {
				methods = nil
				for _, w := range methodWord.FindAllStringSubmatch(mm[1], -1) {
					methods = append(methods, w[1])
				}
				if len(methods) == 0 {
					methods = []string{"GET"}
				}
			}
			for _, p := range lit.paths {
				for _, m := range methods {
					out = append(out, consoleCall{method: m, path: p, where: rel})
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The plan's audit (phase 9): every action a console page can take is a
// route of openapi.json, and the command line has a command for it or a
// reason in pbxcli/commands.json why not. A console call to a route the
// file does not describe fails here, and the coverage of the command
// table follows from TestEveryRouteHasACommandOrAReason.
func TestEveryConsoleActionHasARouteAndACommand(t *testing.T) {
	ops, err := openapi.Operations()
	if err != nil {
		t.Fatal(err)
	}
	inSpec := map[string]bool{}
	for _, op := range ops {
		inSpec[pbxcli.RouteKey(op.Method+" "+op.Path)] = true
	}
	table, err := pbxcli.Load()
	if err != nil {
		t.Fatal(err)
	}
	calls := consoleCalls(t)
	if len(calls) < 150 {
		t.Fatalf("the scan found only %d calls; it no longer reads the web app", len(calls))
	}
	var missing, uncovered []string
	seen := map[string]bool{}
	for _, c := range calls {
		route := c.method + " " + c.path
		key := pbxcli.RouteKey(route)
		if seen[key] {
			continue
		}
		seen[key] = true
		if !inSpec[key] {
			missing = append(missing, route+" ("+c.where+")")
			continue
		}
		if cov := table.Cover([]string{route}); len(cov.Uncovered) > 0 {
			uncovered = append(uncovered, route+" ("+c.where+")")
		}
	}
	sort.Strings(missing)
	sort.Strings(uncovered)
	for _, m := range missing {
		t.Errorf("the console calls %s, which openapi.json does not describe", m)
	}
	for _, u := range uncovered {
		t.Errorf("the console calls %s, which has no command and no reason in pbxcli/commands.json", u)
	}
}

// The scan reads the forms the web app writes its calls in.
func TestTheConsoleScanReadsTheCallForms(t *testing.T) {
	calls := consoleCalls(t)
	want := map[string]bool{
		"POST /api/phones/{}/reboot":             false,
		"POST /api/phones/{}/resync":             false,
		"DELETE /api/phones/{}/redirect":         false,
		"GET /api/auth/oidc/{}/start":            false,
		"GET /api/audit-log":                     false,
		"PATCH /api/settings/appearance":         false,
		"DELETE /api/settings/oidc/providers/{}": false,
	}
	for _, c := range calls {
		if _, ok := want[c.method+" "+c.path]; ok {
			want[c.method+" "+c.path] = true
		}
	}
	for k, found := range want {
		if !found {
			t.Errorf("the scan did not find %s", k)
		}
	}
}
