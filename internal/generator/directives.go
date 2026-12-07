package generator

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// A directive is a comment that says what the code can't: //openapi:name
// arguments, written as Go's own directives are, with no space after the
// slashes, so that go doc leaves the line out.
//
// A directive never overrules the code. A fact the generator reads from
// the source is kept, and a directive that restates or contradicts it is
// reported. A directive fills a gap, such as a response the handler builds
// where the generator can't see, or the types an any field holds. Prose is
// the exception: a summary, description, or tag is an opinion, and there
// the directive wins.
type directive struct {
	// name is the word after //openapi:, such as "response". It is always
	// one of directiveSpecs: an unknown directive is reported and never
	// becomes a directive.
	name string
	// args is the rest of the line, trimmed. It is "" for a directive
	// written alone.
	args string
	// pos is where the comment starts, which a problem with it names.
	pos token.Pos
	// pkg is the package the comment is in, whose imports its types see.
	pkg *packages.Package
}

// String returns the directive as it is written in the source, for a
// warning to quote.
func (d *directive) String() string {
	return strings.TrimSpace("//openapi:" + d.name + " " + d.args)
}

// site is what a directive's comment documents.
type site int

const (
	onPackage site = iota
	onFunc
	onType
	onField
)

// String names the site with its article, as a warning says where a
// directive was found: "a function".
func (s site) String() string {
	return [...]string{"a package", "a function", "a type", "a field"}[s]
}

// directiveSpec says where a directive may be written.
type directiveSpec struct {
	// sites are the places the directive means something. Written
	// anywhere else, it is reported and dropped.
	sites []site
	// where names the sites for a reader.
	where string
	// repeats marks a directive that may be given more than once.
	repeats bool
	// args is whether the directive takes arguments: 1 for must, -1 for
	// mustn't, 0 for may.
	args int
}

// directiveSpecs are the directives the generator knows, by the name after
// //openapi:. A name that isn't here is reported with the one it was
// probably meant to be. The README's Directives section documents each for
// the application's author, and has to change when this table does.
var directiveSpecs = map[string]directiveSpec{
	"summary":     {sites: []site{onFunc}, where: "a handler", args: 1},
	"description": {sites: []site{onFunc, onType, onField}, where: "a handler, a type, or a field", repeats: true},
	"tag":         {sites: []site{onFunc, onPackage}, where: "a handler or a package", repeats: true, args: 1},
	"response":    {sites: []site{onFunc, onType}, where: "a handler or a middleware", repeats: true, args: 1},
	"header":      {sites: []site{onFunc, onType}, where: "a handler or a middleware", repeats: true, args: 1},
	"type":        {sites: []site{onType, onField}, where: "a type or a field", args: 1},
	"freeform":    {sites: []site{onType, onField}, where: "a type or a field", args: -1},
	"example":     {sites: []site{onType, onField}, where: "a type or a field", repeats: true, args: 1},
	"deprecated":  {sites: []site{onFunc, onType, onField}, where: "a handler, a type, or a field"},
	"hide":        {sites: []site{onFunc, onPackage}, where: "a handler or a package", args: -1},
}

// spaced is a directive written with a space after the slashes, which Go
// reads as an ordinary comment.
var spaced = regexp.MustCompile(`^//[ \t]+openapi:([a-z]+)`)

// diagnose reports a problem with a directive. It is a warning that no
// route owns, and fails --strict like any other.
func (g *generator) diagnose(pos token.Pos, message string) {
	w := Warning{Pos: g.position(pos), Message: message}
	if g.warned[w] {
		return
	}
	g.warned[w] = true
	g.diagnostics = append(g.diagnostics, diagnostic{pos, w})
}

// A diagnostic is a warning about a directive. Its position is kept
// beside the warning, whose own position is text, so that the diagnostics
// can be sorted into the order of the source: they are found as the files
// are indexed and as the routes are read, which is no order a reader would
// follow.
type diagnostic struct {
	pos     token.Pos
	warning Warning
}

// indexDirectives reads the directives of file, checks that each is one
// the generator knows, written where it can apply, and files it under the
// name it documents.
func (g *generator) indexDirectives(pkg *packages.Package, file *ast.File) {
	found := map[*ast.Comment]*directive{}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if m := spaced.FindStringSubmatch(comment.Text); m != nil {
				if _, known := directiveSpecs[m[1]]; known {
					written := strings.TrimSpace(strings.TrimPrefix(comment.Text, "//"))
					g.diagnose(comment.Pos(), fmt.Sprintf("%q is an ordinary comment, and shows up in the description: write //%s", "// "+written, written))
				}

				continue
			}
			text, ok := strings.CutPrefix(comment.Text, "//openapi:")
			if !ok {
				continue
			}
			name, args, _ := strings.Cut(strings.TrimRight(text, "\r"), " ")
			if tabbed, rest, ok := strings.Cut(name, "\t"); ok {
				name, args = tabbed, rest+" "+args
			}
			d := &directive{name: name, args: strings.TrimSpace(args), pos: comment.Pos(), pkg: pkg}

			def, known := directiveSpecs[name]
			switch {
			case !known:
				g.diagnose(d.pos, fmt.Sprintf("//openapi:%s isn't a directive: %s", name, suggest(name)))
				continue
			case def.args > 0 && d.args == "":
				g.diagnose(d.pos, fmt.Sprintf("//openapi:%s needs %s", name, needs[name]))
				continue
			case def.args < 0 && d.args != "":
				g.diagnose(d.pos, fmt.Sprintf("//openapi:%s takes no arguments: remove %q", name, d.args))
				continue
			}
			found[comment] = d
		}
	}
	if len(found) == 0 {
		return
	}

	// attach files a comment group's directives under key, when the
	// directive can apply to what the group documents.
	attach := func(group *ast.CommentGroup, at site, key token.Pos, into map[token.Pos][]*directive) {
		if group == nil {
			return
		}
		for _, comment := range group.List {
			d, ok := found[comment]
			if !ok {
				continue
			}
			delete(found, comment)

			def := directiveSpecs[d.name]
			if !slices.Contains(def.sites, at) {
				g.diagnose(d.pos, fmt.Sprintf("//openapi:%s applies to %s, not to %s", d.name, def.where, at))
				continue
			}
			if !def.repeats && slices.ContainsFunc(into[key], func(other *directive) bool { return other.name == d.name }) {
				g.diagnose(d.pos, fmt.Sprintf("//openapi:%s is given twice: the first is used", d.name))
				continue
			}
			into[key] = append(into[key], d)
		}
	}
	// misplaced reports the directives of a comment that documents
	// something no directive applies to.
	misplaced := func(group *ast.CommentGroup, what string) {
		if group == nil {
			return
		}
		for _, comment := range group.List {
			if d, ok := found[comment]; ok {
				delete(found, comment)
				g.diagnose(d.pos, fmt.Sprintf("//openapi:%s applies to %s, not to %s", d.name, directiveSpecs[d.name].where, what))
			}
		}
	}

	if g.packageDirectives[pkg] == nil {
		g.packageDirectives[pkg] = map[token.Pos][]*directive{}
	}
	attach(file.Doc, onPackage, token.NoPos, g.packageDirectives[pkg])

	var fields func(st *ast.StructType)
	fields = func(st *ast.StructType) {
		for _, field := range st.Fields.List {
			for _, group := range []*ast.CommentGroup{field.Doc, field.Comment} {
				switch len(field.Names) {
				case 0:
					misplaced(group, "an embedded field")
				case 1:
					attach(group, onField, field.Names[0].Pos(), g.directives)
				default:
					misplaced(group, "several fields at once: declare each field on its own line")
				}
			}
			if nested, ok := field.Type.(*ast.StructType); ok {
				fields(nested)
			}
		}
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			attach(decl.Doc, onFunc, decl.Name.Pos(), g.directives)
		case *ast.GenDecl:
			for _, one := range decl.Specs {
				switch s := one.(type) {
				case *ast.TypeSpec:
					attach(s.Doc, onType, s.Name.Pos(), g.directives)
					if len(decl.Specs) == 1 {
						attach(decl.Doc, onType, s.Name.Pos(), g.directives)
					}
					if st, ok := s.Type.(*ast.StructType); ok {
						fields(st)
					}
				case *ast.ValueSpec:
					misplaced(s.Doc, "a constant or a variable")
					misplaced(s.Comment, "a constant or a variable")
				}
			}
			if decl.Tok != token.TYPE || len(decl.Specs) != 1 {
				misplaced(decl.Doc, "a group of declarations")
			}
		}
	}

	for _, d := range found {
		g.diagnose(d.pos, fmt.Sprintf("//openapi:%s isn't in the doc comment of %s: a blank line may separate it from the declaration", d.name, directiveSpecs[d.name].where))
	}
}

// needs says what a directive's arguments are, for one written without.
var needs = map[string]string{
	"summary":  "the summary",
	"tag":      "the tag's name",
	"response": "a status first, such as 403",
	"header":   "a status or * first, and then the header's name, such as 200 X-Total-Count",
	"type":     "the types or values, such as TaskSubject | CommentSubject | nil",
	"example":  "the example, as JSON",
}

// suggest names the directive that a misspelled one was meant to be, or
// lists them all.
func suggest(name string) string {
	names := make([]string, 0, len(directiveSpecs))
	for known := range directiveSpecs {
		names = append(names, known)
	}
	slices.Sort(names)
	for _, known := range names {
		if distance(name, known) <= 2 {
			return "did you mean //openapi:" + known + "?"
		}
	}

	return "the directives are " + strings.Join(names, ", ")
}

// distance is how many letters must be added, removed, or changed to turn
// a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		previous := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			current := row[j]
			if a[i-1] == b[j-1] {
				row[j] = previous
			} else {
				row[j] = 1 + min(previous, row[j], row[j-1])
			}
			previous = current
		}
	}

	return row[len(b)]
}

// named returns the directives of one name.
func named(list []*directive, name string) []*directive {
	var out []*directive
	for _, d := range list {
		if d.name == name {
			out = append(out, d)
		}
	}

	return out
}

// first returns the first directive of a name, or nil.
func first(list []*directive, name string) *directive {
	if found := named(list, name); len(found) > 0 {
		return found[0]
	}

	return nil
}

// text joins the arguments of the description directives: each is a line,
// and an empty one is a paragraph break.
func text(list []*directive) string {
	lines := make([]string, len(list))
	for i, d := range list {
		lines[i] = d.args
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// deprecation applies //openapi:deprecated and Go's own "Deprecated:"
// paragraph to a description, and reports whether either is there.
func deprecation(list []*directive, doc, description string) (string, bool) {
	deprecated := false
	for paragraph := range strings.SplitSeq(doc, "\n\n") {
		deprecated = deprecated || strings.HasPrefix(paragraph, "Deprecated:")
	}
	if d := first(list, "deprecated"); d != nil {
		deprecated = true
		if d.args != "" {
			description = strings.Join(nonEmpty([]string{description, "Deprecated: " + d.args}), "\n\n")
		}
	}

	return description, deprecated
}

// guarding are the directives that a middleware takes, with what each
// declares.
var guarding = map[string]string{"response": "responses", "header": "headers"}

// checkHandlers reports the directives that only a handler or a middleware
// can carry, on a function or type that can't be one. It goes by the
// signature and not by the route table, which may leave a handler out
// where a feature is switched off.
func (g *generator) checkHandlers() {
	for _, pkg := range g.pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				switch decl := decl.(type) {
				case *ast.FuncDecl:
					list := g.directives[decl.Name.Pos()]
					if len(list) == 0 {
						continue
					}
					handles, guards, factory := declShape(pkg, decl)
					owner := receiverName(decl)
					for _, d := range list {
						switch {
						case handles:
						case guards && guarding[d.name] != "" && owner != "" && !factory:
							g.diagnose(d.pos, fmt.Sprintf("%s.%s is a method, so //openapi:%s has no effect: declare the middleware's %s on its type, %s", owner, decl.Name.Name, d.name, guarding[d.name], owner))
						case guards && guarding[d.name] != "":
						case guards:
							g.diagnose(d.pos, fmt.Sprintf("%s is a middleware, which takes //openapi:response and //openapi:header alone: //openapi:%s has no effect", decl.Name.Name, d.name))
						default:
							g.diagnose(d.pos, fmt.Sprintf("%s can't be a route's handler, so //openapi:%s has no effect: a handler is a func(*web.Request) *web.Response", decl.Name.Name, d.name))
						}
					}
				case *ast.GenDecl:
					for _, one := range decl.Specs {
						s, ok := one.(*ast.TypeSpec)
						if !ok {
							continue
						}
						if guardsRoutes(pkg, s) {
							continue
						}
						for _, d := range g.directives[s.Name.Pos()] {
							if guarding[d.name] != "" {
								g.diagnose(d.pos, fmt.Sprintf("%s can't be a route's middleware, so //openapi:%s has no effect: a middleware has a Handle(*web.Request, web.Next) *web.Response method", s.Name.Name, d.name))
							}
						}
					}
				}
			}
		}
	}
}

// checkDirectives reports the //openapi:response, //openapi:header and
// //openapi:type directives that are wrong in themselves, wherever they
// are written: a status that isn't one, a body the status can't have, a
// header's name that isn't one, a union that can't be read, a type that
// the file can't see. The routes report the same as
// they are read, in the same words, which diagnose keeps to one report.
// So a directive is checked on what no route reaches too: a handler that
// is hidden or on no documented route, a middleware that none runs, a type
// that no body holds.
//
// It builds no schema, so a type that only such a directive names is no
// component, and the document is the same with it as without. What a
// directive says against the code, such as a body the handler doesn't
// answer with, takes the code's own schemas, and is still reported only
// where a route reaches it.
func (g *generator) checkDirectives() {
	// responses checks the responses and the headers that a handler or a
	// middleware declares.
	responses := func(key token.Pos) {
		for _, r := range g.declaredResponses(g.directives[key]) {
			g.bodyType(r)
		}
		for _, h := range g.declaredHeaders(g.directives[key]) {
			if h.typ != "" {
				g.headerType(h)
			}
		}
	}
	// union checks the union that a type or a field, named what,
	// declares. One written beside //openapi:freeform is never read:
	// having both is the problem that is reported.
	union := func(key token.Pos, what string) {
		list := g.directives[key]
		switch d := first(list, "type"); {
		case d == nil:
		case first(list, "freeform") != nil:
			g.hasBoth(d, what)
		default:
			g.union(d)
		}
	}
	var fields func(st *ast.StructType)
	fields = func(st *ast.StructType) {
		for _, field := range st.Fields.List {
			if len(field.Names) == 1 {
				union(field.Names[0].Pos(), field.Names[0].Name)
			}
			if nested, ok := field.Type.(*ast.StructType); ok {
				fields(nested)
			}
		}
	}

	for _, pkg := range g.pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				switch decl := decl.(type) {
				case *ast.FuncDecl:
					// On any other function, and on a middleware's
					// method, the directive has no effect, which
					// checkHandlers reports.
					handles, guards, factory := declShape(pkg, decl)
					if handles || guards && (factory || receiverName(decl) == "") {
						responses(decl.Name.Pos())
					}
					if handles && !factory {
						g.restated(g.directives[decl.Name.Pos()], docText(decl.Doc), decl.Name.Name)
					}
				case *ast.GenDecl:
					for _, one := range decl.Specs {
						s, ok := one.(*ast.TypeSpec)
						if !ok {
							continue
						}
						if guardsRoutes(pkg, s) {
							responses(s.Name.Pos())
						}
						union(s.Name.Pos(), s.Name.Name)
						if st, ok := s.Type.(*ast.StructType); ok {
							fields(st)
						}
					}
				}
			}
		}
	}
}

// receiverName returns the name of the type that a method is declared
// on, or "" for a function.
func receiverName(decl *ast.FuncDecl) string {
	if decl.Recv == nil || len(decl.Recv.List) == 0 {
		return ""
	}
	t := decl.Recv.List[0].Type
	for {
		switch e := t.(type) {
		case *ast.StarExpr:
			t = e.X
		case *ast.IndexExpr:
			t = e.X
		case *ast.IndexListExpr:
			t = e.X
		case *ast.Ident:
			return e.Name
		default:
			return ""
		}
	}
}

// restated reports a handler's //openapi:summary and //openapi:deprecated
// that say what its doc comment, doc, already says. name is the handler's.
func (g *generator) restated(list []*directive, doc, name string) {
	if d := first(list, "summary"); d != nil {
		if summary, _, _ := summarize(doc, name); d.args == summary {
			g.diagnose(d.pos, fmt.Sprintf("%s restates the doc comment's first sentence: remove it", d))
		}
	}
	if d := first(list, "deprecated"); d != nil {
		if _, already := deprecation(nil, doc, ""); already {
			g.diagnose(d.pos, "//openapi:deprecated restates the doc comment's Deprecated: paragraph: remove one of them")
		}
	}
}

// declShape reports whether a declared function is a handler or
// middleware, or a factory returning one whose body contains a matching
// function literal.
func declShape(pkg *packages.Package, decl *ast.FuncDecl) (handler, middleware, factory bool) {
	fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func)
	if !ok {
		return false, false, false
	}
	if handles, guards := handlerShape(fn.Signature()); handles || guards {
		return handles, guards, false
	}
	if isHandlerFactory(pkg, decl) {
		return true, false, true
	}
	if isMiddlewareFactory(pkg, decl) {
		return false, true, true
	}

	return false, false, false
}

// isHandlerFactory reports whether decl returns a handler type and its
// body contains a handler function literal.
func isHandlerFactory(pkg *packages.Package, decl *ast.FuncDecl) bool {
	if decl == nil {
		return false
	}
	fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func)
	if !ok {
		return false
	}

	return returnsHandler(fn.Signature()) && hasClosureOfShape(pkg.TypesInfo, decl.Body, roleHandler)
}

// isMiddlewareFactory reports whether decl returns a middleware type and
// its body contains a middleware function literal.
func isMiddlewareFactory(pkg *packages.Package, decl *ast.FuncDecl) bool {
	if decl == nil {
		return false
	}
	fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func)
	if !ok {
		return false
	}

	return returnsMiddleware(fn.Signature()) && hasClosureOfShape(pkg.TypesInfo, decl.Body, roleMiddleware)
}

// guardsRoutes reports whether a declared type can be a route's
// middleware: it has a Handle method with a middleware's signature.
func guardsRoutes(pkg *packages.Package, s *ast.TypeSpec) bool {
	obj, ok := pkg.TypesInfo.Defs[s.Name].(*types.TypeName)
	if !ok {
		return false
	}
	handle, _, _ := types.LookupFieldOrMethod(obj.Type(), true, pkg.Types, "Handle")
	fn, ok := handle.(*types.Func)
	if !ok {
		return false
	}
	_, guards := handlerShape(fn.Signature())

	return guards
}

// isExactNamed reports whether t itself (not a pointer to it) is the named
// type pkg.name.
func isExactNamed(t types.Type, pkg, name string) bool {
	if t == nil {
		return false
	}
	named, ok := types.Unalias(t).(*types.Named)

	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == pkg && named.Obj().Name() == name
}

// handlerShape reports whether a function has the signature of a handler
// (func(*web.Request) *web.Response) or of a middleware
// (func(*web.Request, web.Next) *web.Response).
func handlerShape(sig *types.Signature) (handler, middleware bool) {
	if sig == nil || sig.Results().Len() != 1 || sig.Params().Len() == 0 || sig.Variadic() {
		return false, false
	}
	result, ok := types.Unalias(sig.Results().At(0).Type()).(*types.Pointer)
	if !ok || !isExactNamed(result.Elem(), webPkg, "Response") {
		return false, false
	}
	request, ok := types.Unalias(sig.Params().At(0).Type()).(*types.Pointer)
	if !ok || !isExactNamed(request.Elem(), webPkg, "Request") {
		return false, false
	}
	switch sig.Params().Len() {
	case 1:
		return true, false
	case 2:
		return false, isExactNamed(sig.Params().At(1).Type(), webPkg, "Next")
	}

	return false, false
}

// A declared is a response that //openapi:response declares.
type declared struct {
	// d is the directive, for a problem with the response to quote.
	d *directive
	// status is the response's status code, from 100 to 599.
	status int
	// body is "" for no body given, "@error", "@empty", a media type, or a
	// Go type.
	body string
	// description replaces the reason the walk found for the status. It is
	// "" when the directive gives none.
	description string
}

var (
	// mediaType is a body declared as a media type and not a Go type, such
	// as application/pdf or image/*. Its schema is a string: text for a
	// text/ type, and binary for any other.
	mediaType = regexp.MustCompile(`^[\w.+*-]+/[\w.+*-]+$`)
	// quotedType is a type named with its import path, for a package the
	// file doesn't import: "app/support/responses".Task.
	quotedType = regexp.MustCompile(`^((?:\[\]|\*)*)"([^"]+)"\.([A-Za-z_]\w*)$`)
)

// words splits a directive's arguments at the spaces outside its strings,
// so that "an import/path".Type and "a description" are each one word.
func words(args string) []string {
	var out []string
	var word strings.Builder
	quote := rune(0)
	escaped := false
	for _, r := range args {
		switch {
		case quote != 0:
			word.WriteRune(r)
			switch {
			case escaped:
				escaped = false
			case r == '\\' && quote == '"':
				escaped = true
			case r == quote:
				quote = 0
			}
		case r == '"' || r == '`':
			quote = r
			word.WriteRune(r)
		case r == ' ' || r == '\t':
			if word.Len() > 0 {
				out = append(out, word.String())
				word.Reset()
			}
		default:
			word.WriteRune(r)
		}
	}
	if word.Len() > 0 {
		out = append(out, word.String())
	}

	return out
}

// declaredResponse reads //openapi:response <status> [<body>] ["<description>"].
func (g *generator) declaredResponse(d *directive) (declared, bool) {
	parts := words(d.args)
	status, err := strconv.Atoi(parts[0])
	if err != nil || len(parts[0]) != 3 || status < 100 || status > 599 {
		g.diagnose(d.pos, fmt.Sprintf("//openapi:response needs a status first, such as 403: %q isn't one", parts[0]))
		return declared{}, false
	}
	out := declared{d: d, status: status}
	parts = parts[1:]

	if len(parts) > 0 {
		if last := parts[len(parts)-1]; strings.HasPrefix(last, `"`) || strings.HasPrefix(last, "`") {
			if description, err := strconv.Unquote(last); err == nil {
				out.description, parts = description, parts[:len(parts)-1]
			}
		}
	}
	out.body = strings.Join(parts, " ")

	empty := status < 200 || status == 204 || status == 205 || status == 304
	switch {
	case out.body == "@error" && status < 400:
		g.diagnose(d.pos, fmt.Sprintf("//openapi:response %d @error: @error is Laravel's error body, which only a status of 400 or more has", status))
		return declared{}, false
	case out.body != "" && out.body != "@empty" && empty:
		g.diagnose(d.pos, fmt.Sprintf("//openapi:response %d has a body, and a %d response never has one: remove %s", status, status, out.body))
		return declared{}, false
	case strings.HasPrefix(out.body, "@") && out.body != "@error" && out.body != "@empty":
		g.diagnose(d.pos, fmt.Sprintf("//openapi:response has the body %s: the bodies are @error, @empty, a media type such as text/csv, or a Go type", out.body))
		return declared{}, false
	}

	return out, true
}

// content returns the media type and schema of a declared response's
// body. media is "" for a response without one.
func (g *generator) content(r declared) (media string, schema *spec.Schema, ok bool) {
	t, ok := g.bodyType(r)
	switch {
	case !ok:
		return "", nil, false
	case t != nil:
		return "application/json", g.schema(t, response, r.d.pos), true
	case r.body == "@empty", r.body == "" && r.status < 400:
		return "", nil, true
	case r.body == "@error", r.body == "":
		return "application/json", g.errorSchema(r.status), true
	case strings.HasPrefix(r.body, "text/"):
		return r.body, &spec.Schema{Type: "string"}, true
	}

	return r.body, &spec.Schema{Type: "string", Format: "binary"}, true
}

// bodyType returns the Go type that a declared response's body names. It
// is nil for a body that names none: no body, @empty, @error, or a media
// type. ok is false for a type that can't be resolved, which is reported.
// It builds no schema, so it serves to check a directive that no route
// reaches.
func (g *generator) bodyType(r declared) (t types.Type, ok bool) {
	if r.body == "" || r.body == "@empty" || r.body == "@error" || mediaType.MatchString(r.body) {
		return nil, true
	}
	t, err := g.resolveType(r.d, r.body)
	if err != nil {
		g.diagnose(r.d.pos, fmt.Sprintf("//openapi:response %s", err))
		return nil, false
	}

	return t, true
}

// resolveType returns the Go type that a directive names, as the file the
// directive is in would read it: Task, responses.Task, []responses.Task.
// A type of a package the file doesn't import is named with the package's
// path, as "app/support/responses".Task, so that no import is added for a
// comment's sake.
func (g *generator) resolveType(d *directive, expr string) (types.Type, error) {
	if m := quotedType.FindStringSubmatch(expr); m != nil {
		pkg := g.typesPackage(m[2])
		if pkg == nil {
			return nil, fmt.Errorf("names %s, but the application has no package %q", expr, m[2])
		}
		obj, ok := pkg.Scope().Lookup(m[3]).(*types.TypeName)
		if !ok || !obj.Exported() {
			return nil, fmt.Errorf("names %s, but %q has no exported type %s", expr, m[2], m[3])
		}
		t := obj.Type()
		for prefix := m[1]; prefix != ""; {
			if rest, ok := strings.CutSuffix(prefix, "[]"); ok {
				t, prefix = types.NewSlice(t), rest
			} else {
				t, prefix = types.NewPointer(t), strings.TrimSuffix(prefix, "*")
			}
		}

		return t, nil
	}

	if _, err := parser.ParseExpr(expr); err != nil {
		return nil, fmt.Errorf("names %s, which isn't a Go type", expr)
	}
	found, err := types.Eval(g.fset, d.pkg.Types, d.pos, expr)
	if err != nil || !found.IsType() {
		if pkg, _, ok := strings.Cut(strings.TrimLeft(expr, "[]*"), "."); ok && !strings.ContainsAny(pkg, "[]") {
			return nil, fmt.Errorf(`names %s, but this file doesn't import %s: import it, or name the type with its package's path, as "import/path".Type`, expr, pkg)
		}

		return nil, fmt.Errorf("names %s, which isn't a type this file can see", expr)
	}

	return found.Type, nil
}

// typesPackage finds a package by its import path among the application's
// packages and everything they import.
func (g *generator) typesPackage(path string) *types.Package {
	if pkg, ok := g.pkgs[path]; ok {
		return pkg.Types
	}

	seen := map[*types.Package]bool{}
	var find func(pkg *types.Package) *types.Package
	find = func(pkg *types.Package) *types.Package {
		if seen[pkg] {
			return nil
		}
		seen[pkg] = true
		if pkg.Path() == path {
			return pkg
		}
		for _, imported := range pkg.Imports() {
			if found := find(imported); found != nil {
				return found
			}
		}

		return nil
	}
	paths := make([]string, 0, len(g.pkgs))
	for path := range g.pkgs {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		if found := find(g.pkgs[path].Types); found != nil {
			return found
		}
	}

	return nil
}

// declaredResponses reads the //openapi:response directives of a list.
func (g *generator) declaredResponses(list []*directive) []declared {
	var out []declared
	for _, d := range named(list, "response") {
		if r, ok := g.declaredResponse(d); ok {
			out = append(out, r)
		}
	}

	return out
}

// declares reports whether a handler's directives give the body of a
// status, which replaces a body the generator can't see into.
func (b *builder) declares(status int) bool {
	for _, r := range b.declared {
		if r.status == status && r.body != "" && r.body != "@error" && r.body != "@empty" {
			return true
		}
	}

	return false
}

// declare adds the responses that //openapi:response declares to what the
// walk found. The walk's own findings are kept: a directive adds a status,
// describes one, or gives the body of one that the walk found open.
func (b *builder) declare(list []declared) {
	for _, r := range list {
		d := r.d
		media, schema, ok := b.g.content(r)
		if !ok {
			continue
		}

		out := b.status[r.status]
		if out == nil {
			out = b.outcome(r.status, false, b.source())
			if media != "" {
				out.content[media] = []*spec.Schema{schema}
			}
			out.reasons = nonEmpty([]string{r.description})

			continue
		}

		restates := r.body == ""
		if r.body != "" {
			var known []*spec.Schema
			if media != "" {
				known = out.content[media]
			}
			switch {
			case media == "" && len(out.content) == 0:
				restates = true
			case len(known) == 1 && sameJSON(known[0], schema):
				restates = true
			case len(known) == 0 && len(out.content) == 0 && media != "":
				// The walk found the status and no body to go with it.
				out.content[media] = []*spec.Schema{schema}
			default:
				b.g.diagnose(d.pos, fmt.Sprintf("%s says the body is %s, but the code answers %d with %s: the code's is kept", d, cmp.Or(r.body, "empty"), r.status, b.g.bodies(out)))
			}
		}

		switch {
		case r.description != "" && !slices.Equal(out.reasons, []string{r.description}):
			out.reasons = []string{r.description}
		case restates:
			b.g.diagnose(d.pos, fmt.Sprintf("%s restates what the code shows: remove it", d))
		}
	}
}

// bodies names the bodies of a status for a reader.
func (g *generator) bodies(out *outcome) string {
	var names []string
	for _, media := range slices.Sorted(func(yield func(string) bool) {
		for media := range out.content {
			if !yield(media) {
				return
			}
		}
	}) {
		for _, schema := range out.content[media] {
			if name, ok := strings.CutPrefix(schema.Ref, "#/components/schemas/"); ok {
				names = append(names, name)
			} else {
				names = append(names, media)
			}
		}
	}
	if len(names) == 0 {
		return "no body"
	}

	return strings.Join(names, " or ")
}

// isOpenSchema reports whether a schema says nothing of the value: any
// value, or an object with any properties.
func isOpenSchema(schema *spec.Schema) bool {
	bare := *schema
	bare.Description = ""
	if bare.Type == "object" && bare.Properties == nil && bare.AdditionalProperties == nil {
		bare.Type = nil
	}

	return sameJSON(&bare, &spec.Schema{})
}
