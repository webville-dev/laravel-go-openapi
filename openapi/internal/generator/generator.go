// Package generator builds an OpenAPI document from a Laravel application's
// route table and the Go source of its handlers.
//
// The route table says which paths exist, which function handles each, and
// which middleware runs. Everything else is read from the source with
// go/packages: a handler's calls on the request (Validate, Query, PathInt)
// give the parameters and the body, the forms' Rules methods give the
// constraints, and the responses it builds give the response schemas.
package generator

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/web"
	"golang.org/x/tools/go/packages"

	"github.com/example/laravel-openapi/internal/spec"
)

// Config says what to document and how.
type Config struct {
	// Dir is the application's root, where its go.mod is.
	Dir string

	Title       string
	Version     string
	Description string
	// Servers are the base URLs the API answers at.
	Servers []string

	// Include reports whether a route is documented. Nil documents the
	// routes of the API group that the application's own functions handle.
	Include func(web.Route) bool

	// ExactLengths writes a string's Min and Max as minLength and maxLength,
	// for an application that removed the TrimStrings middleware. Without
	// it, a limit is written so that it measures the trimmed text, as
	// Laravel does.
	ExactLengths bool

	// SessionCookie names the session cookie, for routes behind
	// auth.Authenticate alone.
	SessionCookie string
}

// A Warning is something the generator couldn't read from the source, so
// the document says less than the application does.
type Warning struct {
	// Route is the method and path, such as "POST /api/posts".
	Route string
	// Pos is the file and line, relative to the application's root.
	Pos string
	// Message says what couldn't be read and what the document has instead.
	Message string
}

func (w Warning) String() string {
	return strings.TrimSpace(fmt.Sprintf("%s: %s: %s", cmp.Or(w.Pos, "-"), w.Route, w.Message))
}

// Result is a generated document and what it leaves out.
type Result struct {
	Document *spec.Document
	Warnings []Warning
}

type generator struct {
	cfg  Config
	fset *token.FileSet

	// pkgs are the packages read from source, by import path.
	pkgs map[string]*packages.Package
	// funcs are the declarations of the functions and methods in pkgs.
	funcs map[*types.Func]funcDecl
	// docs are the doc comments of fields, types, and constants, by the
	// position of the name they document.
	docs map[token.Pos]string

	schemas *spec.Map[*spec.Schema]
	// names maps a type in a mode to its component's name, and taken maps
	// the other way.
	names map[string]string
	taken map[string]string
	rules map[*types.TypeName]*typeRules

	security *spec.Map[*spec.SecurityScheme]
	tags     map[string]string

	// route is the operation being built, which warnings name.
	route    string
	warnings []Warning
	warned   map[Warning]bool
}

type funcDecl struct {
	decl *ast.FuncDecl
	pkg  *packages.Package
}

// Generate documents routes, reading the handlers from the source in
// cfg.Dir.
func Generate(cfg Config, routes []web.Route) (*Result, error) {
	include := cfg.Include
	if include == nil {
		include = IsAPIRoute
	}
	routes = slices.DeleteFunc(slices.Clone(routes), func(route web.Route) bool { return !include(route) })

	g := &generator{
		cfg:      cfg,
		fset:     token.NewFileSet(),
		pkgs:     map[string]*packages.Package{},
		funcs:    map[*types.Func]funcDecl{},
		docs:     map[token.Pos]string{},
		schemas:  spec.NewMap[*spec.Schema](),
		names:    map[string]string{},
		taken:    map[string]string{},
		rules:    map[*types.TypeName]*typeRules{},
		security: spec.NewMap[*spec.SecurityScheme](),
		tags:     map[string]string{},
		warned:   map[Warning]bool{},
	}
	if err := g.load(routes); err != nil {
		return nil, err
	}

	doc := &spec.Document{
		OpenAPI: "3.1.0",
		Info: spec.Info{
			Title:       cmp.Or(cfg.Title, "API"),
			Description: cfg.Description,
			Version:     cmp.Or(cfg.Version, "1.0.0"),
		},
		Paths: spec.NewMap[*spec.PathItem](),
	}
	for _, server := range cfg.Servers {
		doc.Servers = append(doc.Servers, spec.Server{URL: server})
	}

	ids := map[string]int{}
	for _, route := range routes {
		methods := slices.DeleteFunc(slices.Clone(route.Methods), func(method string) bool { return method == http.MethodHead })
		path, params := openAPIPath(route.URI)
		if len(methods) == 0 {
			g.route = "ANY " + route.URI
			g.warn(token.NoPos, "the route answers every method, which OpenAPI can't say: it is left out. Register it for the methods it handles")
			continue
		}

		for _, method := range methods {
			g.route = method + " " + route.URI
			op := g.operation(route, method, params)
			if op.OperationID != "" {
				ids[op.OperationID]++
				if n := ids[op.OperationID]; n > 1 {
					op.OperationID = fmt.Sprintf("%s.%s", op.OperationID, strings.ToLower(method))
				}
			}

			item, ok := doc.Paths.Get(path)
			if !ok {
				item = &spec.PathItem{}
				doc.Paths.Set(path, item)
			}
			if !item.Set(method, op) {
				g.warn(token.NoPos, fmt.Sprintf("OpenAPI has no %s operation: it is left out", method))
			}
		}
	}

	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for name := range g.tags {
			if !yield(name) {
				return
			}
		}
	}) {
		doc.Tags = append(doc.Tags, spec.Tag{Name: name, Description: g.tags[name]})
	}

	g.schemas.Sort()
	g.security.Sort()
	if g.schemas.Len() > 0 || g.security.Len() > 0 {
		doc.Components = &spec.Components{}
		if g.schemas.Len() > 0 {
			doc.Components.Schemas = g.schemas
		}
		if g.security.Len() > 0 {
			doc.Components.SecuritySchemes = g.security
		}
	}

	return &Result{Document: doc, Warnings: g.warnings}, nil
}

// IsAPIRoute reports whether route is one of the application's own in the
// API group: its errors are always JSON, and neither Laravel nor a
// standard http.Handler answers it.
func IsAPIRoute(route web.Route) bool {
	return route.JSON && !route.Standard && !strings.Contains(route.URI, "...}") &&
		!strings.HasPrefix(route.Handler, "go.laravel.com") && strings.Contains(route.Handler, ".")
}

// load reads the application's packages, and those of the handlers outside
// it, from source. Their dependencies come from the build cache's export
// data, which is why loading takes about a second rather than ten.
func (g *generator) load(routes []web.Route) error {
	patterns := []string{"./..."}
	for _, route := range routes {
		if pkg, _ := splitHandler(route.Handler); pkg != "" && !slices.Contains(patterns, pkg) {
			patterns = append(patterns, pkg)
		}
	}

	loaded, err := packages.Load(&packages.Config{
		Dir:  g.cfg.Dir,
		Fset: g.fset,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
			packages.NeedTypes | packages.NeedTypesSizes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedModule,
	}, patterns...)
	if err != nil {
		return fmt.Errorf("openapi: reading the application's source in %s: %w", g.cfg.Dir, err)
	}

	var problems []string
	for _, pkg := range loaded {
		// A handler in a package that has no source to read, such as one a
		// test registered, costs its own route's documentation and a
		// warning, not the whole document.
		if len(pkg.GoFiles) == 0 && slices.Contains(patterns[1:], pkg.PkgPath) {
			continue
		}
		for _, problem := range pkg.Errors {
			problems = append(problems, problem.Error())
		}
		if pkg.Types == nil || pkg.TypesInfo == nil {
			continue
		}
		g.pkgs[pkg.PkgPath] = pkg
		for _, file := range pkg.Syntax {
			g.index(pkg, file)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("openapi: the application's source doesn't compile, so its handlers can't be read:\n%s", strings.Join(problems, "\n"))
	}

	return nil
}

// index records the declarations and doc comments of file.
func (g *generator) index(pkg *packages.Package, file *ast.File) {
	if key := packageDocKey(pkg); file.Doc != nil && g.docs[key] == "" {
		g.docs[key] = docText(file.Doc)
	}

	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func); ok && decl.Body != nil {
				g.funcs[fn] = funcDecl{decl, pkg}
			}
		case *ast.GenDecl:
			for _, s := range decl.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					doc := s.Doc
					if doc == nil && len(decl.Specs) == 1 {
						doc = decl.Doc
					}
					g.docs[s.Name.Pos()] = docText(doc)
					if st, ok := s.Type.(*ast.StructType); ok {
						g.indexFields(st)
					}
				case *ast.ValueSpec:
					doc := cmp.Or(s.Doc, s.Comment)
					if doc == nil && len(decl.Specs) == 1 {
						doc = decl.Doc
					}
					for _, name := range s.Names {
						g.docs[name.Pos()] = docText(doc)
					}
				}
			}
		}
	}
}

func (g *generator) indexFields(st *ast.StructType) {
	for _, field := range st.Fields.List {
		doc := docText(cmp.Or(field.Doc, field.Comment))
		for _, name := range field.Names {
			g.docs[name.Pos()] = doc
		}
		if nested, ok := field.Type.(*ast.StructType); ok {
			g.indexFields(nested)
		}
	}
}

// packageDocKey is where a package's doc comment is kept in docs: no name
// is declared at position -1-n, so the key can't collide.
func packageDocKey(pkg *packages.Package) token.Pos {
	if len(pkg.Syntax) == 0 {
		return token.NoPos
	}

	return -pkg.Syntax[0].Pos() - 1
}

func (g *generator) warn(pos token.Pos, message string) {
	w := Warning{Route: g.route, Pos: g.position(pos), Message: message}
	if g.warned[w] {
		return
	}
	g.warned[w] = true
	g.warnings = append(g.warnings, w)
}

// position returns pos as a file and line relative to the application's
// root, or "" for no position.
func (g *generator) position(pos token.Pos) string {
	if !pos.IsValid() {
		return ""
	}
	at := g.fset.Position(pos)
	name := at.Filename
	if rel, err := filepath.Rel(g.cfg.Dir, name); err == nil && !strings.HasPrefix(rel, "..") {
		name = filepath.ToSlash(rel)
	}

	return fmt.Sprintf("%s:%d", name, at.Line)
}

var param = regexp.MustCompile(`\{([^}]+)\}`)

// openAPIPath returns uri in OpenAPI's form and its parameters' names, so
// "/posts/{post:slug}" is "/posts/{post}".
func openAPIPath(uri string) (path string, params []string) {
	path = param.ReplaceAllStringFunc(uri, func(segment string) string {
		name := strings.Trim(segment, "{}")
		name, _, _ = strings.Cut(name, ":")
		name = strings.TrimSuffix(strings.TrimSuffix(name, "?"), "...")
		params = append(params, name)

		return "{" + name + "}"
	})

	return path, params
}

var closure = regexp.MustCompile(`^(\w+)\.func(\d+)`)

// splitHandler splits a route's handler, such as "app/handlers/posts.Index"
// or "app/handlers/posts.(*Posts).Index-fm", into its package and the rest.
func splitHandler(handler string) (pkg, symbol string) {
	slash := strings.LastIndex(handler, "/")
	dot := strings.Index(handler[slash+1:], ".")
	if dot < 0 || strings.ContainsAny(handler, " \t") {
		return "", ""
	}

	return handler[:slash+1+dot], strings.TrimSuffix(handler[slash+1+dot+1:], "-fm")
}

// handler finds the declaration of a route's handler. When the handler is
// a closure, which the route table doesn't say enough to find, it returns
// the position of the function that declares the closure.
func (g *generator) handler(route web.Route) (fn *types.Func, near token.Pos, why string) {
	path, symbol := splitHandler(route.Handler)
	pkg := g.pkgs[path]
	if m := closure.FindStringSubmatch(symbol); m != nil {
		if pkg != nil {
			if outer := pkg.Types.Scope().Lookup(m[1]); outer != nil {
				near = outer.Pos()
			}
		}

		return nil, near, "the handler is a closure, which the route table can't name: declare it as a function to document its request and responses"
	}
	if pkg == nil {
		return nil, token.NoPos, fmt.Sprintf("the handler %s isn't in a package whose source could be read", route.Handler)
	}

	receiver, method, isMethod := strings.Cut(symbol, ".")
	receiver = strings.Trim(receiver, "(*)")
	if bracket := strings.Index(receiver, "["); bracket >= 0 {
		receiver = receiver[:bracket]
	}
	obj := pkg.Types.Scope().Lookup(receiver)
	if !isMethod {
		if fn, ok := obj.(*types.Func); ok {
			return fn, fn.Pos(), ""
		}
	} else if named, ok := obj.(*types.TypeName); ok {
		found, _, _ := types.LookupFieldOrMethod(types.NewPointer(named.Type()), true, pkg.Types, method)
		if fn, ok := found.(*types.Func); ok {
			return fn, fn.Pos(), ""
		}
	}

	return nil, token.NoPos, fmt.Sprintf("the handler %s wasn't found in its package", route.Handler)
}

// operation documents one method of route.
func (g *generator) operation(route web.Route, method string, params []string) *spec.Operation {
	b := &builder{
		g:      g,
		route:  route,
		op:     &spec.Operation{Responses: spec.NewMap[*spec.Response]()},
		params: map[string]*spec.Parameter{},
		status: map[int]*outcome{},
	}
	for _, name := range params {
		p := &spec.Parameter{Name: name, In: "path", Required: true, Schema: &spec.Schema{Type: "string"}}
		b.params[name] = p
		b.op.Parameters = append(b.op.Parameters, p)
	}
	if strings.Contains(route.URI, "?}") {
		g.warn(token.NoPos, "the route has an optional path parameter, which OpenAPI can't say: it is documented as required")
	}

	b.secure()

	fn, near, why := g.handler(route)
	pkgPath, symbol := splitHandler(route.Handler)
	b.op.OperationID = cmp.Or(route.Name, operationID(pkgPath, symbol))
	if fn == nil {
		g.warn(near, why)
		b.op.Tags = b.tag(g.pkgs[pkgPath], route)
		b.finish(false)

		return b.op
	}

	decl, ok := g.funcs[fn.Origin()]
	if !ok {
		g.warn(fn.Pos(), fmt.Sprintf("the handler %s has no body that could be read", route.Handler))
		b.finish(false)

		return b.op
	}
	b.op.Tags = b.tag(decl.pkg, route)
	b.op.Summary, b.op.Description, b.op.Deprecated = summarize(docText(decl.decl.Doc), fn.Name())

	b.walk(decl, nil, nil, 0)
	b.finish(true)

	return b.op
}

// operationID names an operation whose route has no name after its
// handler, so app/handlers/posts.Index is "posts.index".
func operationID(pkgPath, symbol string) string {
	if pkgPath == "" || closure.MatchString(symbol) {
		return ""
	}
	symbol = strings.NewReplacer("(", "", ")", "", "*", "").Replace(symbol)
	parts := strings.Split(symbol, ".")
	for i, part := range parts {
		parts[i] = strings.ToLower(part[:1]) + part[1:]
	}

	return pkgPath[strings.LastIndex(pkgPath, "/")+1:] + "." + strings.Join(parts, ".")
}

// tag groups the operation with the others its package handles, and
// describes the group with the package's doc comment. Routes declared in
// the routes package itself are grouped by their first path segment.
func (b *builder) tag(pkg *packages.Package, route web.Route) []string {
	name, description := "", ""
	if pkg != nil && pkg.Name != "routes" && pkg.Name != "main" {
		name = pkg.Name
		description = describe(b.g.docs[packageDocKey(pkg)], "Package "+pkg.Name)
	} else {
		segments := strings.Split(strings.Trim(route.URI, "/"), "/")
		if len(segments) > 1 {
			segments = segments[1:] // Past the API prefix.
		}
		name = segments[0]
	}
	if name == "" || strings.HasPrefix(name, "{") {
		return nil
	}
	name = strings.ToUpper(name[:1]) + name[1:]
	b.g.tags[name] = cmp.Or(b.g.tags[name], description)

	return []string{name}
}

// secure documents the authentication that the route's middleware asks
// for.
func (b *builder) secure() {
	guard := slices.ContainsFunc(b.route.Middleware, func(name string) bool {
		return strings.Contains(strings.ToLower(name), "/auth.via")
	})
	session := slices.ContainsFunc(b.route.Middleware, func(name string) bool {
		return strings.HasSuffix(name, "/auth.Authenticate")
	})

	switch {
	case guard:
		b.g.security.Set("bearerAuth", &spec.SecurityScheme{
			Type:        "http",
			Scheme:      "bearer",
			Description: "Send the API token in the Authorization header: `Authorization: Bearer <token>`.",
		})
		b.op.Security = []map[string][]string{{"bearerAuth": {}}}
	case session:
		b.g.security.Set("sessionAuth", &spec.SecurityScheme{
			Type:        "apiKey",
			In:          "cookie",
			Name:        cmp.Or(b.g.cfg.SessionCookie, "laravel_session"),
			Description: "The session cookie that logging in sets.",
		})
		b.op.Security = []map[string][]string{{"sessionAuth": {}}}
	default:
		return
	}
	b.implied(http.StatusUnauthorized)
}
