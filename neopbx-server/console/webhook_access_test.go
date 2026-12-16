package console

import (
	"go/ast"
	"go/types"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// Who may read a webhook's events is decided in package webhooks, where
// the data is read, not in the route handlers (decisions P130, P151b,
// #1888). This test reads the module as a call graph and fails for:
//
//   - SQL that reads a delivery's request or answer body, or the body of
//     the event a delivery sends (webhook_events.body), outside package
//     webhooks;
//   - an exported function of the package that reaches such a read, along
//     any chain of calls and interface methods, and returns a delivery that
//     did not come out of webhooks.forReader (or out of another exported
//     function this test holds to the same);
//   - a package variable that holds such a reader, which would hand it out;
//   - SQL that sets where a webhook's events go or switches it on (its
//     address, events, department, networks, secret, or enabled from a
//     value) in a function that does not run the read check
//     (webhooks.mayAll or MayRead).
//
// So a new route, command or job that hands out delivery bodies or points
// events somewhere new fails here unless it goes through the package's
// checked functions, which take the reader's grants.
var (
	// The SQL comes in pieces (a SELECT and a constant of columns), so a
	// read is a function holding a SELECT and a body column not being set
	selectSQL   = regexp.MustCompile(`(?i)\bSELECT\b`)
	bodyColumn  = regexp.MustCompile(`(?i)\b(request|response)_body\b\s*([^=\s]|$)`)
	eventsTable = regexp.MustCompile(`(?i)\bwebhook_events\b`)
	eventBody   = regexp.MustCompile(`(?i)\b(\w+\.)?body\b\s*([^=\s]|$)`)
	hookWrite   = regexp.MustCompile("(?is)\\b(INSERT\\s+INTO\\s+[\"`]?webhooks\\b|UPDATE\\s+[\"`]?webhooks[\"`]?\\s+SET\\b(.*?)(\\bWHERE\\b|$))")
	whereColumn = regexp.MustCompile(`(?i)\b(url|events|department_id|allowed_networks|secret_sealed)\s*=|\benabled\s*=\s*(\?|1|true)`)
)

func TestWebhookDataIsCheckedWhereItIsRead(t *testing.T) {
	g := loadCodeGraph(t)
	pkg := modulePath + "/webhooks"
	checks := []string{pkg + ".mayAll", pkg + ".MayRead"}
	var problems []string

	// The functions that read bodies, and every function that reaches one
	bases := map[string]bool{}
	for fn := range g.calls {
		if !g.holds(fn, selectSQL) {
			continue
		}
		if !g.holds(fn, bodyColumn) && !(g.holds(fn, eventsTable) && g.holds(fn, eventBody)) {
			continue
		}
		bases[fn] = true
		if g.pkg[fn] != pkg {
			problems = append(problems, fn+" reads delivery or event bodies outside package webhooks")
		}
	}
	if len(bases) < 3 {
		t.Fatalf("found %d readers of delivery and event bodies: the pattern is wrong", len(bases))
	}
	readers := g.reachingAny(bases)

	// What an exported reader returns comes out of forReader
	info := g.infos[pkg]
	isDelivery := func(tp types.Type) bool { return tp != nil && strings.Contains(tp.String(), pkg+".Delivery") }
	returnsDelivery := func(fn *types.Func) bool {
		res := fn.Signature().Results()
		for i := range res.Len() {
			if isDelivery(res.At(i).Type()) {
				return true
			}
		}
		return false
	}
	checked := 0
	for _, f := range g.files[pkg] {
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil || !fd.Name.IsExported() {
				continue
			}
			fn := info.Defs[fd.Name].(*types.Func)
			if !readers[fn.FullName()] || !returnsDelivery(fn) {
				continue
			}
			checked++
			for _, bad := range uncheckedReturns(fd, info, pkg, isDelivery) {
				problems = append(problems, fn.FullName()+" returns a delivery that did not go through webhooks.forReader: "+bad)
			}
		}
	}
	if checked < 3 {
		t.Fatalf("found %d exported functions that return deliveries: the walk is wrong", checked)
	}

	// No package variable hands a reader out
	for v, funcs := range g.varFuncs {
		for _, fn := range funcs {
			// A function literal in the value counts as the package's init
			if strings.HasSuffix(fn, ".init") {
				continue
			}
			if bases[fn] || (readers[fn] && strings.HasPrefix(fn, pkg+".") && !exportedName(fn)) {
				problems = append(problems, "package variable "+v.Pkg().Path()+"."+v.Name()+" holds "+fn+", which reads bodies")
			}
		}
	}

	writers := 0
	for fn, calls := range g.calls {
		changes := false
		for _, s := range g.strings[fn] {
			for _, m := range hookWrite.FindAllStringSubmatch(s, -1) {
				if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(m[0])), "INSERT") || whereColumn.MatchString(m[2]) {
					changes = true
				}
			}
		}
		if !changes {
			continue
		}
		writers++
		ok := false
		for _, c := range checks {
			ok = ok || calls[c]
		}
		if !ok {
			problems = append(problems, fn+" sets where a webhook's events go or switches it on without the read check")
		}
	}
	if writers < 3 {
		t.Fatalf("found %d writers of where webhooks deliver: the pattern is wrong", writers)
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

// exportedName reports whether the function's own name is exported.
func exportedName(fn string) bool {
	name := fn[strings.LastIndex(fn, ".")+1:]
	return name != "" && name[0] >= 'A' && name[0] <= 'Z'
}

// reachingAny are the functions from which one of targets can be reached,
// through calls and interface methods, the targets included.
func (g *codeGraph) reachingAny(targets map[string]bool) map[string]bool {
	callers := map[string][]string{}
	for fn, calls := range g.calls {
		for c := range calls {
			callers[c] = append(callers[c], fn)
		}
		for _, m := range g.iface[fn] {
			for _, impl := range g.implementations(m) {
				callers[impl] = append(callers[impl], fn)
			}
		}
	}
	out := map[string]bool{}
	var queue []string
	for fn := range targets {
		out[fn] = true
		queue = append(queue, fn)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range callers[cur] {
			if !out[c] {
				out[c] = true
				queue = append(queue, c)
			}
		}
	}
	return out
}

// uncheckedReturns are the returned deliveries of fd that do not come out
// of forReader: a call of forReader or of an exported function of the
// package (held to the same rule), a variable every assignment of which is
// such a value (or an append of them, or an empty literal).
func uncheckedReturns(fd *ast.FuncDecl, info *types.Info, pkg string, isDelivery func(types.Type) bool) []string {
	assigned := map[types.Object][]ast.Expr{}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				id, ok := l.(*ast.Ident)
				if !ok {
					continue
				}
				obj := info.ObjectOf(id)
				if obj == nil {
					continue
				}
				if len(n.Rhs) == len(n.Lhs) {
					assigned[obj] = append(assigned[obj], n.Rhs[i])
				} else {
					assigned[obj] = append(assigned[obj], n.Rhs[0])
				}
			}
		case *ast.ValueSpec:
			for i, id := range n.Names {
				obj := info.ObjectOf(id)
				if i < len(n.Values) {
					assigned[obj] = append(assigned[obj], n.Values[i])
				} else if len(n.Values) == 1 {
					assigned[obj] = append(assigned[obj], n.Values[0])
				}
			}
		}
		return true
	})
	var ok func(e ast.Expr, seen map[types.Object]bool) bool
	callee := func(c *ast.CallExpr) *types.Func {
		var id *ast.Ident
		switch f := c.Fun.(type) {
		case *ast.Ident:
			id = f
		case *ast.SelectorExpr:
			id = f.Sel
		}
		if id == nil {
			return nil
		}
		fn, _ := info.Uses[id].(*types.Func)
		return fn
	}
	ok = func(e ast.Expr, seen map[types.Object]bool) bool {
		switch e := e.(type) {
		case *ast.ParenExpr:
			return ok(e.X, seen)
		case *ast.CompositeLit:
			return len(e.Elts) == 0
		case *ast.CallExpr:
			if id, isIdent := e.Fun.(*ast.Ident); isIdent && id.Name == "append" && info.Uses[id] == types.Universe.Lookup("append") {
				for _, a := range e.Args[1:] {
					if !ok(a, seen) {
						return false
					}
				}
				return ok(e.Args[0], seen)
			}
			fn := callee(e)
			if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != pkg {
				return false
			}
			return fn.Name() == "forReader" || fn.Exported()
		case *ast.Ident:
			obj := info.ObjectOf(e)
			if obj == nil || seen[obj] {
				return true
			}
			seen[obj] = true
			values, found := assigned[obj]
			if !found {
				// Declared without a value: the zero value
				return true
			}
			return !slices.ContainsFunc(values, func(v ast.Expr) bool { return !ok(v, seen) })
		}
		return false
	}
	var bad []string
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		r, isReturn := n.(*ast.ReturnStmt)
		if !isReturn {
			return true
		}
		for _, res := range r.Results {
			if isDelivery(info.TypeOf(res)) && !ok(res, map[types.Object]bool{}) {
				bad = append(bad, types.ExprString(res))
			}
		}
		return true
	})
	return bad
}
