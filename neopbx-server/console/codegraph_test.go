package console

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// codeGraph is the server's code as a call graph, for tests that ask what
// a route's handler can reach. Every package of the module is checked from
// its source; the standard library and other modules come from the build's
// export data. A function is known by types.Func.FullName; a function
// literal belongs to the function it is written in.
type codeGraph struct {
	fset  *token.FileSet
	pkgs  map[string]*types.Package
	files map[string][]*ast.File
	infos map[string]*types.Info
	// calls are the functions each function names in its body: calls,
	// method values and function values. iface are its calls of interface
	// methods, resolved to every method of the module that implements them.
	calls map[string]map[string]bool
	iface map[string][]*types.Func
	// strings are the string literals each function holds.
	strings map[string][]string
	// named are the module's named types, for interface calls; impls
	// remembers what each interface method resolved to.
	named []*types.Named
	impls map[string][]string
	// pkg is the package each function is written in.
	pkg map[string]string
	// varUses are the package variables each function names; varText the
	// strings a package variable is set to, varFuncs the functions it is
	// set to (a function literal counts as the function it is written in).
	varUses  map[string][]*types.Var
	varText  map[*types.Var][]string
	varFuncs map[*types.Var][]string
	// held remembers what holds answered.
	held map[heldKey]bool
}

type heldKey struct {
	fn string
	re *regexp.Regexp
}

const modulePath = "github.com/neodeskapp/neopbx/neopbx-server"

type listedPackage struct {
	ImportPath string
	Dir        string
	Export     string
	GoFiles    []string
	Standard   bool
}

var sharedCodeGraph struct {
	once  sync.Once
	graph *codeGraph
}

// loadCodeGraph is the module's code graph, made once for all tests that
// ask it: type-checking the module takes most of a minute. The tests only
// read it, one after the other, as it remembers what it resolved.
func loadCodeGraph(t *testing.T) *codeGraph {
	t.Helper()
	sharedCodeGraph.once.Do(func() { sharedCodeGraph.graph = makeCodeGraph(t) })
	if sharedCodeGraph.graph == nil {
		t.Fatal("the code graph could not be made, see the first test that asked for it")
	}
	return sharedCodeGraph.graph
}

// makeCodeGraph checks the module's packages, each after its
// dependencies.
func makeCodeGraph(t *testing.T) *codeGraph {
	t.Helper()
	cmd := exec.Command("go", "list", "-deps", "-export", "-json", modulePath+"/...")
	cmd.Dir = ".."
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("go list: %v\n%s", err, errOut.String())
	}
	var list []listedPackage
	dec := json.NewDecoder(&out)
	for dec.More() {
		var p listedPackage
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		list = append(list, p)
	}
	g := &codeGraph{fset: token.NewFileSet(), pkgs: map[string]*types.Package{}, files: map[string][]*ast.File{},
		infos: map[string]*types.Info{}, calls: map[string]map[string]bool{}, iface: map[string][]*types.Func{}, strings: map[string][]string{},
		impls: map[string][]string{}, held: map[heldKey]bool{}, pkg: map[string]string{},
		varUses: map[string][]*types.Var{}, varText: map[*types.Var][]string{}, varFuncs: map[*types.Var][]string{}}
	exports := map[string]string{}
	for _, p := range list {
		exports[p.ImportPath] = p.Export
	}
	fromExport := importer.ForCompiler(g.fset, "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exports[path]
		if !ok || f == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(f)
	})
	imp := importerFunc(func(path string) (*types.Package, error) {
		if p, ok := g.pkgs[path]; ok {
			return p, nil
		}
		return fromExport.Import(path)
	})
	// go list -deps lists every package after its dependencies
	for _, p := range list {
		if p.Standard || !strings.HasPrefix(p.ImportPath, modulePath) {
			continue
		}
		var files []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(g.fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{},
			Types: map[ast.Expr]types.TypeAndValue{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		conf := types.Config{Importer: imp}
		pkg, err := conf.Check(p.ImportPath, g.fset, files, info)
		if err != nil {
			t.Fatalf("check %s: %v", p.ImportPath, err)
		}
		g.pkgs[p.ImportPath], g.files[p.ImportPath], g.infos[p.ImportPath] = pkg, files, info
		for _, name := range pkg.Scope().Names() {
			if tn, ok := pkg.Scope().Lookup(name).(*types.TypeName); ok {
				if n, ok := tn.Type().(*types.Named); ok && !types.IsInterface(n) {
					g.named = append(g.named, n)
				}
			}
		}
		g.index(p.ImportPath)
	}
	// A function that names a package variable holds the strings it is
	// set to and calls the functions it is set to
	for fn, vars := range g.varUses {
		for _, v := range vars {
			g.strings[fn] = append(g.strings[fn], g.varText[v]...)
			for _, c := range g.varFuncs[v] {
				g.calls[fn][c] = true
			}
		}
	}
	return g
}

// packageVar is the package-level variable an expression names, if any.
func packageVar(info *types.Info, e ast.Expr) *types.Var {
	var id *ast.Ident
	switch e := e.(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	default:
		return nil
	}
	v, ok := info.Uses[id].(*types.Var)
	if !ok {
		v, ok = info.Defs[id].(*types.Var)
	}
	if !ok || v.Pkg() == nil || v.Parent() != v.Pkg().Scope() {
		return nil
	}
	return v
}

// setVar records what a package variable is set to.
func (g *codeGraph) setVar(info *types.Info, key string, v *types.Var, value ast.Expr) {
	ast.Inspect(value, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			g.varFuncs[v] = append(g.varFuncs[v], key)
			return false
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				if c := constant.MakeFromLiteral(n.Value, token.STRING, 0); c.Kind() == constant.String {
					g.varText[v] = append(g.varText[v], constant.StringVal(c))
				}
			}
		case *ast.Ident:
			switch o := info.Uses[n].(type) {
			case *types.Func:
				g.varFuncs[v] = append(g.varFuncs[v], o.Origin().FullName())
			case *types.Const:
				if o.Val().Kind() == constant.String {
					g.varText[v] = append(g.varText[v], constant.StringVal(o.Val()))
				}
			}
		}
		return true
	})
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// index records what each function of a package names and holds.
func (g *codeGraph) index(path string) {
	info := g.infos[path]
	for _, f := range g.files[path] {
		for _, decl := range f.Decls {
			key := path + ".init"
			var body ast.Node = decl
			if fd, ok := decl.(*ast.FuncDecl); ok {
				if fd.Body == nil {
					continue
				}
				key = info.Defs[fd.Name].(*types.Func).FullName()
				body = fd.Body
			}
			if g.calls[key] == nil {
				g.calls[key] = map[string]bool{}
			}
			g.pkg[key] = path
			if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
				for _, spec := range gd.Specs {
					vs := spec.(*ast.ValueSpec)
					for i, name := range vs.Names {
						if v := packageVar(info, name); v != nil && i < len(vs.Values) {
							g.setVar(info, key, v, vs.Values[i])
						}
					}
				}
			}
			ast.Inspect(body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.AssignStmt:
					if len(n.Lhs) == len(n.Rhs) {
						for i, l := range n.Lhs {
							if v := packageVar(info, l); v != nil {
								g.setVar(info, key, v, n.Rhs[i])
							}
						}
					}
				case *ast.Ident:
					if v := packageVar(info, n); v != nil {
						g.varUses[key] = append(g.varUses[key], v)
					}
					// A string constant counts as the text it stands for
					if c, ok := info.Uses[n].(*types.Const); ok && c.Val().Kind() == constant.String {
						g.strings[key] = append(g.strings[key], constant.StringVal(c.Val()))
						return true
					}
					fn, ok := info.Uses[n].(*types.Func)
					if !ok {
						return true
					}
					if recv := fn.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
						g.iface[key] = append(g.iface[key], fn)
						return true
					}
					g.calls[key][fn.Origin().FullName()] = true
				case *ast.BinaryExpr:
					// SQL put together from literals and constants counts
					// as the text the compiler makes of it
					if tv, ok := info.Types[n]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
						g.strings[key] = append(g.strings[key], constant.StringVal(tv.Value))
					}
				case *ast.BasicLit:
					if n.Kind == token.STRING {
						if v := constant.MakeFromLiteral(n.Value, token.STRING, 0); v.Kind() == constant.String {
							g.strings[key] = append(g.strings[key], constant.StringVal(v))
						}
					}
				}
				return true
			})
		}
	}
}

// implementations are the module's methods that a call of an interface
// method may run.
func (g *codeGraph) implementations(m *types.Func) []string {
	key := m.FullName()
	if out, ok := g.impls[key]; ok {
		return out
	}
	iface, _ := m.Signature().Recv().Type().Underlying().(*types.Interface)
	if iface == nil {
		return nil
	}
	out := []string{}
	for _, n := range g.named {
		for _, t := range []types.Type{n, types.NewPointer(n)} {
			if !types.Implements(t, iface) {
				continue
			}
			obj, _, _ := types.LookupFieldOrMethod(t, true, m.Pkg(), m.Name())
			if fn, ok := obj.(*types.Func); ok {
				out = append(out, fn.Origin().FullName())
			}
			break
		}
	}
	g.impls[key] = out
	return out
}

// reach is every function the roots can run, each with the one it was
// reached from. It does not go on from a function in stop.
func (g *codeGraph) reach(roots []string, stop map[string]bool) map[string]string {
	from := map[string]string{}
	queue := slices.Clone(roots)
	for _, r := range roots {
		from[r] = ""
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if stop[cur] {
			continue
		}
		next := make([]string, 0, len(g.calls[cur]))
		for c := range g.calls[cur] {
			next = append(next, c)
		}
		for _, m := range g.iface[cur] {
			next = append(next, g.implementations(m)...)
		}
		slices.Sort(next)
		for _, c := range next {
			if _, seen := from[c]; !seen {
				from[c] = cur
				queue = append(queue, c)
			}
		}
	}
	return from
}

// trail is the way from a root to fn, for a failure message.
func trail(from map[string]string, fn string) string {
	var steps []string
	for cur := fn; cur != ""; cur = from[cur] {
		steps = append([]string{strings.ReplaceAll(cur, modulePath+"/", "")}, steps...)
	}
	return strings.Join(steps, " → ")
}

// registration is a route as the code adds it.
type registration struct {
	method, path string
	// handler are the functions the handler expression names.
	handler []string
	// middleware are the functions the middleware expressions name.
	middleware []string
	at         string
}

var routeMethods = map[string]string{"Get": "GET", "Post": "POST", "Put": "PUT", "Patch": "PATCH", "Delete": "DELETE", "Handle": ""}

// registrations are the routes the module adds through kit.Router, and
// where it adds one whose method or path is not a constant.
func (g *codeGraph) registrations() (out []registration, unknown []string) {
	for path, files := range g.files {
		info := g.infos[path]
		for _, f := range files {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				method, ok := routeMethods[sel.Sel.Name]
				if !ok {
					return true
				}
				recv := info.Types[sel.X].Type
				if recv == nil || !strings.HasSuffix(recv.String(), modulePath+"/console/kit.Router") {
					return true
				}
				args := call.Args
				at := g.fset.Position(call.Pos()).String()
				if method == "" {
					v := info.Types[args[0]].Value
					if v == nil {
						unknown = append(unknown, at)
						return true
					}
					method, args = constant.StringVal(v), args[1:]
				}
				v := info.Types[args[0]].Value
				if v == nil {
					unknown = append(unknown, at)
					return true
				}
				r := registration{method: method, path: constant.StringVal(v), at: at, handler: names(info, args[1])}
				for _, mw := range args[2:] {
					r.middleware = append(r.middleware, names(info, mw)...)
				}
				out = append(out, r)
				return true
			})
		}
	}
	return out, unknown
}

// names are the functions an expression names.
func names(info *types.Info, e ast.Expr) []string {
	var out []string
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if fn, ok := info.Uses[id].(*types.Func); ok {
				out = append(out, fn.Origin().FullName())
			}
		}
		return true
	})
	return out
}

// holds reports whether a function holds a string literal the pattern
// matches.
func (g *codeGraph) holds(fn string, re *regexp.Regexp) bool {
	key := heldKey{fn, re}
	held, asked := g.held[key]
	if !asked {
		held = slices.ContainsFunc(g.strings[fn], re.MatchString)
		g.held[key] = held
	}
	return held
}
