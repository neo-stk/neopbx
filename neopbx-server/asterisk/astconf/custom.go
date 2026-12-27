package astconf

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// EndpointLister is what a Reloader may also do: list the PJSIP endpoints
// the running Asterisk has loaded (over ARI: GET /endpoints/PJSIP). When the
// Reloader does, Apply checks after reloading res_pjsip.so that the device
// and trunk endpoints Asterisk runs are exactly the ones NeoPBX wrote.
// Asterisk refuses a pjsip.conf that holds an object twice, keeps the old
// objects and still reports the reload as a success.
type EndpointLister interface {
	PJSIPEndpoints(ctx context.Context) ([]string, error)
}

// customNames says which section names a file in custom/ may not use,
// because NeoPBX writes a section of that name into the same configuration:
// a second definition would stop every reload (PJSIP), or merge into
// NeoPBX's own section (dialplan contexts).
var customNames = []struct {
	pattern string
	taken   func(name string) bool
}{
	{"pjsip*.conf", func(n string) bool {
		return n == "global" || strings.HasPrefix(n, "dev-") || strings.HasPrefix(n, "trk-") || strings.HasPrefix(n, ForeignPrefix) ||
			strings.HasPrefix(n, "transport-")
	}},
	{"extensions*.conf", func(n string) bool {
		return n == "general" || strings.HasPrefix(n, "neopbx-")
	}},
}

// maxIncludeDepth is how deep checkCustom follows #include lines.
const maxIncludeDepth = 8

// checkCustom refuses a custom/ folder whose files define a section with a
// name NeoPBX writes into the same configuration, and says which file. It
// follows #include and #tryinclude lines the way Asterisk does, relative to
// the configuration folder.
func checkCustom(fsys fileSystem, dir string) error {
	var problems []string
	for _, c := range customNames {
		matches, err := fsys.Glob(filepath.Join(dir, CustomDir, c.pattern))
		if err != nil {
			return fmt.Errorf("astconf: %s: %w", CustomDir, err)
		}
		sort.Strings(matches)
		seen := map[string]bool{}
		for _, m := range matches {
			p, err := customSections(fsys, dir, m, c.taken, seen, 0)
			if err != nil {
				return err
			}
			problems = append(problems, p...)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("astconf: %s holds sections with names NeoPBX writes, so Asterisk would not load NeoPBX's: %s",
			CustomDir, strings.Join(problems, "; "))
	}
	return nil
}

func customSections(fsys fileSystem, dir, file string, taken func(string) bool, seen map[string]bool, depth int) ([]string, error) {
	if seen[file] || depth > maxIncludeDepth {
		return nil, nil
	}
	seen[file] = true
	b, err := fsys.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("astconf: read %s: %w", file, err)
	}
	rel, err := filepath.Rel(dir, file)
	if err != nil {
		rel = file
	}
	var problems []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	comment := false
	for line := 1; sc.Scan(); line++ {
		l := sc.Text()
		// Block comments ";--" to "--;" span lines.
		if comment {
			end := strings.Index(l, "--;")
			if end < 0 {
				continue
			}
			l, comment = l[end+3:], false
		}
		for {
			i := strings.Index(l, ";--")
			if i < 0 {
				break
			}
			j := strings.Index(l[i+3:], "--;")
			if j < 0 {
				l, comment = l[:i], true
				break
			}
			l = l[:i] + l[i+3+j+3:]
		}
		l = strings.TrimSpace(stripLineComment(l))
		switch {
		case strings.HasPrefix(l, "["):
			end := strings.IndexByte(l, ']')
			if end < 0 {
				continue
			}
			name := strings.TrimSpace(l[1:end])
			if taken(name) {
				problems = append(problems, fmt.Sprintf("[%s] in %s line %d", name, rel, line))
			}
		case strings.HasPrefix(l, "#include"), strings.HasPrefix(l, "#tryinclude"):
			target := strings.TrimSpace(l[strings.IndexAny(l, " \t\"<")+1:])
			target = strings.Trim(target, "\"<> \t")
			if target == "" {
				continue
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			matches, err := fsys.Glob(target)
			if err != nil {
				continue
			}
			sort.Strings(matches)
			for _, m := range matches {
				p, err := customSections(fsys, dir, m, taken, seen, depth+1)
				if err != nil {
					return nil, err
				}
				problems = append(problems, p...)
			}
		}
	}
	return problems, nil
}

// stripLineComment cuts a line at the first ";" that no backslash escapes.
func stripLineComment(l string) string {
	for i := 0; i < len(l); i++ {
		if l[i] == ';' && (i == 0 || l[i-1] != '\\') {
			return l[:i]
		}
	}
	return l
}

// RenderedEndpoints lists the endpoint sections of the device and trunk
// files.
func RenderedEndpoints(files Files) []string {
	var out []string
	for _, name := range []string{FilePJSIPDevices, FilePJSIPTrunks} {
		section := ""
		for _, l := range strings.Split(string(files[name]), "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
				section = l[1 : len(l)-1]
				continue
			}
			if l == "type = endpoint" {
				out = append(out, section)
			}
		}
	}
	sort.Strings(out)
	return out
}

// checkEndpoints compares the device and trunk endpoints Asterisk runs with
// the ones in files. Endpoints with other names, from custom/, are left
// out.
func checkEndpoints(ctx context.Context, l EndpointLister, files Files) error {
	running, err := l.PJSIPEndpoints(ctx)
	if err != nil {
		return endpointCheckError{fmt.Errorf("list the endpoints after the reload: %w", err)}
	}
	want := map[string]bool{}
	for _, e := range RenderedEndpoints(files) {
		want[e] = true
	}
	have := map[string]bool{}
	for _, e := range running {
		if strings.HasPrefix(e, "dev-") || strings.HasPrefix(e, "trk-") || strings.HasPrefix(e, ForeignPrefix) || strings.HasPrefix(e, GuestPrefix) {
			have[e] = true
		}
	}
	var missing, extra []string
	for e := range want {
		if !have[e] {
			missing = append(missing, e)
		}
	}
	for e := range have {
		if !want[e] {
			extra = append(extra, e)
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		return nil
	}
	sort.Strings(missing)
	sort.Strings(extra)
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "missing "+strings.Join(missing, ", "))
	}
	if len(extra) > 0 {
		parts = append(parts, "still running "+strings.Join(extra, ", "))
	}
	return endpointCheckError{fmt.Errorf("the reload did not take effect (%s); Asterisk's log names the cause", strings.Join(parts, "; "))}
}

// ErrEndpointCheck matches the error of a reload of res_pjsip.so whose
// check failed: Asterisk does not run the endpoints of the files, or did
// not list them. The reload stays owed.
var ErrEndpointCheck = errors.New("astconf: endpoint check after the reload")

type endpointCheckError struct{ error }

func (e endpointCheckError) Is(target error) bool { return target == ErrEndpointCheck }
func (e endpointCheckError) Unwrap() error        { return e.error }
