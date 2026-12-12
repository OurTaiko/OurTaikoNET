package apidoc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// documentPath is the hand-written part of the document, where the routes registered with
// HandleFunc are described. The routes declared as typed operations are not registered with
// a pattern this test reads; internal/apispec puts their descriptions in the document.
var documentPath = filepath.Join(filepath.Dir(File()), "openapi.base.yaml")

func TestDocumentIsValid(t *testing.T) {
	if err := Valid(Document(t)); err != nil {
		t.Fatal(err)
	}
}

// Where routes are registered with a pattern written out ("GET /api/charts/{id}"), and where
// version 2 puts each package's routes: a song source's under /sources/{source}, the rest at
// the root.
var packages = []struct{ dir, under string }{
	{"../songs/httpapi", "/sources/{source}"},
	{"../profile/httpapi", ""},
	{"../site", ""},
	{"../rewards/grants", ""},
	{"../rewards/rules", ""},
}

// Routes registered under a prefix their caller gives (rewards.Store.Routes and
// battle.Store.Routes, mounted by internal/app) or answered before the mux (internal/api/v2):
// no pattern in the code names them whole, so they are listed here. Change this list with
// those packages.
var mounted = []string{
	"GET /me/rewards",
	"POST /me/rewards/seen",
	"GET /game/rewards",
	"POST /game/rewards/seen",
	"GET /game/battle/{series}",
	"PUT /game/battle/{series}",
	"GET /distribution/source",
	"GET /files/{path}",
}

// Routes the document leaves out on purpose.
var undocumented = []struct{ pattern, why string }{
	{`^\S+ /admin/`, "administrators' routes"},
	{`^\S+ /sources/\{source\}/auth/`, "a source's own sign-in is answered 404 by internal/site: the site has one, /auth/"},
	{`^PATCH /sources/\{source\}/me$`, "retired with the Fanmade site's own accounts (410)"},
	{`^POST /sources/\{source\}/scores$`, "the Fanmade site's score route from before /game/scores"},
	{`^POST /sources/\{source\}/game/dan-attempts$`, "deprecated 2026-11-10 for /game/dan-results"},
}

var methods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

// name is a route with its path parameters' names taken out: the document may call {id} what
// the code calls {chart}.
func name(method, path string) string {
	return method + " " + regexp.MustCompile(`\{[^}]*\}`).ReplaceAllString(path, "{}")
}

// registered reads the patterns given to HandleFunc and Handle in dir.
func registered(t *testing.T, dir, under string) map[string]string {
	t.Helper()
	routes := map[string]string{}
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no Go files in %s (%v)", dir, err)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			pattern, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			method, path, ok := strings.Cut(pattern, " ")
			// Patterns without a method are the catch-alls; only /api/ is version 2's.
			if !ok || !methods[method] || !strings.HasPrefix(path, "/api/") {
				return true
			}
			path = under + strings.TrimPrefix(path, "/api")
			routes[name(method, path)] = method + " " + path + " (" + fset.Position(lit.Pos()).String() + ")"
			return true
		})
	}
	return routes
}

// documented reads the operations of the document.
func documented(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(documentPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `yaml:"operationId"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: %v", documentPath, err)
	}
	routes, ids := map[string]string{}, map[string]string{}
	for path, item := range doc.Paths {
		for method, op := range item {
			method = strings.ToUpper(method)
			if !methods[method] {
				t.Errorf("%s: %s is not a method this API uses", path, method)
				continue
			}
			where := method + " " + path
			if op.OperationID == "" {
				t.Errorf("%s has no operationId", where)
			} else if other, dup := ids[op.OperationID]; dup {
				t.Errorf("operationId %s names both %s and %s", op.OperationID, other, where)
			}
			ids[op.OperationID] = where
			routes[name(method, path)] = where
		}
	}
	if len(routes) == 0 {
		t.Fatalf("%s describes no routes", documentPath)
	}
	return routes
}

func TestDocumentHasTheRoutesTheCodeHas(t *testing.T) {
	code := map[string]string{}
	for _, p := range packages {
		for k, v := range registered(t, p.dir, p.under) {
			code[k] = v
		}
	}
	for _, route := range mounted {
		method, path, _ := strings.Cut(route, " ")
		code[name(method, path)] = route + " (mounted; internal/apidoc)"
	}
	left := func(route string) bool {
		for _, u := range undocumented {
			if regexp.MustCompile(u.pattern).MatchString(route) {
				return true
			}
		}
		return false
	}
	doc := documented(t)

	var missing, stale []string
	for k, where := range code {
		method, path, _ := strings.Cut(where, " ")
		path, _, _ = strings.Cut(path, " ")
		if _, ok := doc[k]; !ok && !left(method+" "+path) {
			missing = append(missing, where)
		}
	}
	for k, where := range doc {
		if _, ok := code[k]; !ok {
			stale = append(stale, where)
		} else if left(where) {
			stale = append(stale, where+" (listed as left out on purpose)")
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("registered in the code, not in %s (describe them, or list them in undocumented with the reason):\n  %s", documentPath, strings.Join(missing, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("in %s, not registered in the code:\n  %s", documentPath, strings.Join(stale, "\n  "))
	}
}
