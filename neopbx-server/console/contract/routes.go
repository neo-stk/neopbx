package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/openapi"
)

// Route is one operation of openapi.json. The OpenAPI file is the route
// list: a test in package console keeps it equal to the server's route
// table.
type Route struct {
	// ID is method and path as openapi.json writes them:
	// "GET /api/users/{id}".
	ID     string
	Method string
	Path   string
	// Group is the operation's first tag. It names the folder of the
	// route's matrix golden.
	Group string
}

var specMethods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true}

// LoadRoutes reads the routes of an OpenAPI document, sorted by path and
// method. A nil document is the server's own openapi.json.
func LoadRoutes(raw []byte) ([]Route, error) {
	if raw == nil {
		raw = openapi.Raw()
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("read openapi.json: %w", err)
	}
	var routes []Route
	for p, item := range doc.Paths {
		for method, body := range item {
			if !specMethods[method] {
				continue
			}
			var op struct {
				Tags []string `json:"tags"`
			}
			if err := json.Unmarshal(body, &op); err != nil {
				return nil, fmt.Errorf("openapi.json %s %s: %w", method, p, err)
			}
			if len(op.Tags) == 0 {
				return nil, fmt.Errorf("openapi.json %s %s has no tag", method, p)
			}
			m := strings.ToUpper(method)
			routes = append(routes, Route{ID: m + " " + p, Method: m, Path: p, Group: op.Tags[0]})
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].Method < routes[j].Method
	})
	return routes, nil
}

// pathParam is a parameter of an OpenAPI path: {id}.
var pathParam = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// FillPath puts a value in the place of every parameter of an OpenAPI
// path. value gets the parameter's name and returns what to send; it is
// escaped for a path.
func FillPath(pattern string, value func(name string) string) string {
	return pathParam.ReplaceAllStringFunc(pattern, func(m string) string {
		return url.PathEscape(value(m[1 : len(m)-1]))
	})
}

// matchRoute reports whether a request path (of a case, possibly with
// {variables}) is one the OpenAPI path stands for. literals counts the
// segments that matched a literal, so the most specific route can be
// picked: /api/tokens/current before /api/tokens/{id}.
func matchRoute(pattern, requestPath string) (literals int, ok bool) {
	want := strings.Split(strings.Trim(pattern, "/"), "/")
	got := strings.Split(strings.Trim(requestPath, "/"), "/")
	if len(want) != len(got) {
		return 0, false
	}
	for i, segment := range want {
		if pathParam.MatchString(segment) && pathParam.FindString(segment) == segment {
			if got[i] == "" {
				return 0, false
			}
			continue
		}
		if segment != got[i] {
			return 0, false
		}
		literals++
	}
	return literals, true
}

// maxSlug keeps golden file names short enough for every file system.
const maxSlug = 96

// routeSlug is the golden file name of a matrix route, without ".json":
// "GET /api/users/{id}" gives "GET_api_users__id".
func routeSlug(method, pattern string) string {
	p := strings.TrimPrefix(pattern, "/")
	p = pathParam.ReplaceAllString(p, "_$1")
	slug := safeName(strings.ReplaceAll(p, "/", "_"))
	if pattern == "/" {
		slug = "root"
	}
	if len(slug) > maxSlug {
		sum := sha256.Sum256([]byte(pattern))
		slug = slug[:maxSlug] + "-" + hex.EncodeToString(sum[:4])
	}
	return method + "_" + slug
}
