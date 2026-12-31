// These checks parse source files directly so inactive build tags are included.
package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/module"
	sql "github.com/rqlite/sql"
)

const project = "github.com/Yui100901/matrestra/"

func allowed(file, imp string) bool {
	dep := strings.TrimPrefix(imp, project)
	if strings.Contains(strings.ToLower(imp), "yui100901/veyops") || strings.Contains(imp, "nexus-core") {
		return false
	}
	// The optional outbound node uses public device messages and native
	// counters. Keep host services, shell execution and SSH out of the
	// production client, including the Windows-only service sources.
	if strings.HasPrefix(file, "cmd/matrestra-node/") || strings.HasPrefix(file, "internal/nodeagent/") {
		if imp == "os/exec" || imp == "golang.org/x/crypto/ssh" || strings.HasPrefix(imp, "golang.org/x/crypto/ssh/") {
			return false
		}
		if strings.HasPrefix(imp, project) {
			return dep == "internal/nodeagent" || strings.HasPrefix(dep, "internal/nodeagent/") ||
				dep == "protocol/device" || dep == "sdk/terminal"
		}
	}
	if strings.HasPrefix(file, "internal/platform/") && (strings.HasPrefix(dep, "internal/modules/") || strings.HasPrefix(dep, "internal/host")) {
		return false
	}
	if !strings.HasPrefix(file, "internal/modules/") {
		return true
	}
	from := strings.Split(file, "/")
	if strings.HasPrefix(dep, "internal/host") || strings.HasPrefix(dep, "integrations/") {
		return false
	}
	layer := from[3]
	if layer == "app" || layer == "domain" || layer == "contract" {
		if imp == "net/http" || strings.HasPrefix(imp, "net/http/") || strings.HasPrefix(imp, "github.com/go-chi/") || dep == "internal/platform/httpx" {
			return false
		}
		if layer != "app" && (imp == "database/sql" || strings.HasPrefix(dep, "internal/platform/store")) {
			return false
		}
	}
	if !strings.HasPrefix(dep, "internal/modules/") {
		return true
	}
	to := strings.Split(dep, "/")
	if len(to) < 4 {
		return false
	}
	if from[2] != to[2] {
		// Cross-domain orchestration belongs in the host; contracts carry no stores.
		return to[3] == "contract" && layer != "domain" && layer != "store"
	}
	switch layer {
	case "domain":
		return to[3] == "domain"
	case "contract":
		return to[3] == "domain" || to[3] == "contract"
	case "app":
		return to[3] != "http"
	case "store":
		return to[3] != "http" && to[3] != "app"
	case "http":
		return to[3] != "store"
	}
	return true
}

type tableGuard struct {
	owned      map[string]bool
	references map[string]bool
}

func (g tableGuard) VisitEnd(n sql.Node) (sql.Node, error) { return n, nil }

func (g tableGuard) Visit(n sql.Node) (sql.Visitor, sql.Node, error) {
	var name *sql.Ident
	switch x := n.(type) {
	case *sql.QualifiedTableName:
		name = x.Name
	case *sql.InsertStatement:
		name = x.Table
	case *sql.CreateTableStatement:
		name = x.Name
	case *sql.AlterTableStatement:
		if x.NewName != nil && !g.owned[strings.ToLower(x.NewName.Name)] {
			return nil, n, fmt.Errorf("undeclared rename target %s", x.NewName.Name)
		}
		name = x.Name
	case *sql.DropTableStatement:
		name = x.Name
	case *sql.CreateIndexStatement:
		name = x.Table
	case *sql.CreateTriggerStatement:
		name = x.Table
	case *sql.ForeignKeyConstraint:
		name = x.ForeignTable
		if g.references[strings.ToLower(name.Name)] {
			return g, n, nil
		}
	case *sql.AttachStatement, *sql.DetachStatement, *sql.CreateVirtualTableStatement, *sql.QualifiedTableFunctionName:
		return nil, n, fmt.Errorf("unsupported cross-database or virtual source")
	}
	if name != nil && !g.owned[strings.ToLower(name.Name)] {
		return nil, n, fmt.Errorf("undeclared table %s", name.Name)
	}
	return g, n, nil
}

func (g tableGuard) check(query string) error {
	statements, err := sql.NewParser(strings.NewReader(query)).ParseStatements()
	if err != nil {
		return err
	}
	for _, stmt := range statements {
		if _, err := sql.Walk(g, stmt); err != nil {
			return err
		}
	}
	return nil
}

var sqlStart = regexp.MustCompile(`(?is)^\s*(?:(?:--[^\n]*\n|/\*.*?\*/)\s*)*(?:select|with|update|delete|replace|insert|alter|create|drop|attach|detach)\s+`)

func checkGo(file string, src []byte, g *tableGuard) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		return err
	}
	for _, imp := range f.Imports {
		target, err := strconv.Unquote(imp.Path.Value)
		if err != nil || !allowed(file, target) {
			return fmt.Errorf("forbidden import %s", target)
		}
	}
	if g == nil {
		return nil
	}
	ast.Inspect(f, func(node ast.Node) bool {
		if err != nil {
			return false
		}
		switch x := node.(type) {
		case *ast.BasicLit:
			if x.Kind != token.STRING {
				return true
			}
			value, _ := strconv.Unquote(x.Value)
			if sqlStart.MatchString(value) {
				if e := g.check(value); e != nil {
					err = fmt.Errorf("line %d: %w", fset.Position(x.Pos()).Line, e)
				}
			}
		case *ast.CallExpr:
			selector, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || !slices.Contains([]string{"Exec", "ExecContext", "Query", "QueryContext", "QueryRow", "QueryRowContext", "Prepare", "PrepareContext"}, selector.Sel.Name) {
				return true
			}
			pos := 0
			if strings.HasSuffix(selector.Sel.Name, "Context") {
				pos = 1
			}
			if len(x.Args) > pos {
				switch x.Args[pos].(type) {
				case *ast.BasicLit:
				case *ast.Ident:
					id := x.Args[pos].(*ast.Ident)
					if id.Obj == nil || id.Obj.Kind != ast.Con {
						err = fmt.Errorf("line %d: SQL must use a local constant", fset.Position(x.Pos()).Line)
					}
				default:
					err = fmt.Errorf("line %d: dynamic SQL", fset.Position(x.Pos()).Line)
				}
			}
		}
		return true
	})
	return err
}

func TestBoundaries(t *testing.T) {
	root := os.DirFS("../..")
	dirs, err := fs.ReadDir(root, "internal/modules")
	if err != nil {
		t.Fatal(err)
	}
	defs := map[string]module.Definition{}
	var catalog []module.Definition
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		raw, err := fs.ReadFile(root, "internal/modules/"+d.Name()+"/manifest.json")
		if err != nil {
			t.Fatal(err)
		}
		def, err := module.Parse(raw)
		if err != nil || def.ID != d.Name() {
			t.Fatalf("%s metadata: %v", d.Name(), err)
		}
		defs[d.Name()] = def
		catalog = append(catalog, def)
	}
	raw, err := fs.ReadFile(root, "internal/platform/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	kernel, err := module.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	defs[kernel.ID] = kernel
	if _, err := module.Resolve(append(catalog, kernel)); err != nil {
		t.Fatal(err)
	}
	err = fs.WalkDir(root, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if slices.Contains([]string{".git", "web/node_modules", "web/dist", "agent/node_modules", "data", "out", "vendor"}, file) {
				return fs.SkipDir
			}
			return nil
		}
		if file != "go.mod" && path.Base(file) == "go.mod" {
			return fmt.Errorf("second go.mod: %s", file)
		}
		if (path.Ext(file) != ".go" && path.Ext(file) != ".sql") || strings.HasSuffix(file, "_test.go") {
			return nil
		}
		contents, err := fs.ReadFile(root, file)
		if err != nil {
			return err
		}
		var guard *tableGuard
		if strings.HasPrefix(file, "internal/modules/") {
			def := defs[strings.Split(file, "/")[2]]
			guard = &tableGuard{map[string]bool{}, map[string]bool{}}
			for _, name := range def.Tables {
				guard.owned[name] = true
			}
			for _, dep := range def.Requires {
				for _, name := range defs[dep].Tables {
					guard.references[name] = true
				}
			}
		}
		if path.Ext(file) == ".go" {
			err = checkGo(file, contents, guard)
		} else if guard != nil {
			err = guard.check(string(contents))
		}
		if err != nil {
			t.Errorf("%s: %v", file, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCounterexamples(t *testing.T) {
	const file = "internal/modules/engine/app/run.go"
	for _, tc := range []struct {
		file, imp string
		ok        bool
	}{
		{file, project + "internal/modules/delivery/store", false},
		{file, project + "internal/modules/projects/app", false},
		{file, project + "internal/modules/actions/store", false},
		{file, project + "internal/modules/nodes/app", false},
		{file, project + "internal/modules/ssh/app", false},
		{"internal/modules/engine/domain/compile.go", project + "internal/modules/projects/contract", false},
		{file, project + "internal/modules/delivery/app", false},
		{file, project + "internal/modules/delivery/contract", true},
		{file, "net/http", false},
		{file, "github.com/Yui100901/veyops/internal/store", false},
		{"internal/platform/store/db.go", project + "internal/modules/iam/store", false},
		{"internal/host/adapter.go", project + "internal/modules/delivery/app", true},
		{"cmd/matrestra-node/main.go", project + "internal/nodeagent", true},
		{"internal/nodeagent/session.go", project + "sdk/terminal", true},
		{"internal/nodeagent/diagnostic.go", project + "internal/nodeagent/metrics", true},
		{"cmd/matrestra-node/service_windows.go", project + "internal/host", false},
		{"internal/nodeagent/session.go", project + "internal/modules/licenses/app", false},
		{"internal/nodeagent/diagnostic.go", "os/exec", false},
		{"internal/nodeagent/diagnostic.go", "golang.org/x/crypto/ssh", false},
	} {
		quote := strconv.Quote(tc.imp)
		err := checkGo(tc.file, []byte("package example\nimport alias "+quote), nil)
		if (err == nil) != tc.ok {
			t.Errorf("import %s: %v", tc.imp, err)
		}
	}
	g := tableGuard{map[string]bool{"runs": true}, map[string]bool{"jobs": true}}
	for _, q := range []string{
		"SELECT * FROM hidden", `SELECT * FROM runs r JOIN "Other" o ON 1`,
		"UPDATE runs SET v=(SELECT v FROM hidden)", "SELECT * FROM runs, hidden",
		"INSERT INTO hidden SELECT * FROM runs", "DELETE FROM jobs",
		"CREATE TABLE runs (id TEXT REFERENCES secrets(id))",
	} {
		if g.check(q) == nil {
			t.Errorf("accepted %s", q)
		}
	}
	for _, q := range []string{"SELECT 'FROM hidden' FROM runs", "CREATE TABLE runs (id TEXT REFERENCES jobs(id))"} {
		if err := g.check(q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	if checkGo(file, []byte(`package p; func run(){ db.Exec("DELETE FROM "+table) }`), &g) == nil {
		t.Error("accepted dynamic SQL")
	}
}
