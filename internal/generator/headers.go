package generator

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// A headerDef is a header that Laravel sets itself, whose meaning and
// type are known without reading the application: they were read from
// go.laravel.com v0.2.0.
type headerDef struct {
	// name is the header as Laravel's documentation spells it.
	name        string
	description string
	schema      spec.Schema
}

var (
	// headerLocation is a reference and not a URI, since Laravel sends a
	// path such as /login as it was given. It has no const: WithQuery and
	// WithFragment rewrite it after the redirect is built.
	headerLocation = &headerDef{
		name:        "Location",
		description: "Where the client is redirected.",
		schema:      spec.Schema{Type: "string", Format: "uri-reference"},
	}
	headerDisposition = &headerDef{
		name:        "Content-Disposition",
		description: "How the browser should present the file, with its filename.",
		schema:      spec.Schema{Type: "string"},
	}
	headerRetryAfter = &headerDef{
		name:        "Retry-After",
		description: "How many seconds to wait before trying again.",
		schema:      spec.Schema{Type: "integer", Minimum: new(1.0)},
	}
	headerRateLimit = &headerDef{
		name:        "X-RateLimit-Limit",
		description: "The maximum number of requests allowed in the rate-limit window.",
		schema:      spec.Schema{Type: "integer", Minimum: new(1.0)},
	}
	headerRateRemaining = &headerDef{
		name:        "X-RateLimit-Remaining",
		description: "How many requests are left in the current window.",
		schema:      spec.Schema{Type: "integer", Minimum: new(0.0)},
	}
	headerRateReset = &headerDef{
		name:        "X-RateLimit-Reset",
		description: "When the next request is allowed, as a Unix time in seconds.",
		schema:      spec.Schema{Type: "integer", Format: "int64"},
	}
)

// responseHeaders are the headers that Laravel's own responses are built
// with. web.File isn't here: it names no file, and sets no
// Content-Disposition. What DiskFile adds to keep a stored file from
// running as a page is left out, as the headers of Laravel's security
// middleware are.
var responseHeaders = map[string]*headerDef{
	webPkg + ".Redirect":       headerLocation,
	webPkg + ".RedirectRoute":  headerLocation,
	webPkg + ".Back":           headerLocation,
	webPkg + ".Download":       headerDisposition,
	webPkg + ".DiskFile":       headerDisposition,
	webPkg + ".DiskDownload":   headerDisposition,
	webPkg + ".Attachment":     headerDisposition,
	webPkg + ".StreamDownload": headerDisposition,
}

// undocumented reports whether a header that the code sets is left out
// of the document: Content-Type is the response's media type, and a
// cookie isn't described as a header.
func undocumented(name string) bool {
	return strings.EqualFold(name, "Content-Type") || strings.EqualFold(name, "Set-Cookie")
}

// A headerWrite is a call that sets a header on a response: WithHeader,
// or Set and Add on the response's Header. It is kept as it is written
// until the walk reaches the response, where its name can be read.
type headerWrite struct {
	// call is the call that sets the header.
	call        *ast.CallExpr
	name, value ast.Expr
	// direct marks a WithHeader chained onto the call that builds the
	// response, with no variable in between: every response that call
	// builds has the header.
	direct bool
}

// A headerUse is a header that one answer has.
type headerUse struct {
	// name is the header as the code spells it.
	name string
	// def is set for a header that Laravel sets, and nil for one that the
	// application does.
	def *headerDef
	// value is the header's value where it is a constant, as constant
	// says.
	value    string
	constant bool
	// sure marks a header that the answer always has. One set on a
	// response held in a variable isn't sure: the statement may not run.
	sure bool
	// pos is where the header is set, for a warning to name.
	pos token.Pos
}

// A source is one cause of a status: a response that a middleware or the
// handler builds, an error it fails with, or one that Laravel answers
// with on its behalf. A status has as many as the walk found, and a
// header that each of them has is one the status always has.
type source struct {
	// layer says who answered: the index of a middleware in the route's
	// list, outermost first, or the length of the list for the handler.
	layer int
	// headers are the headers the answer has.
	headers []headerUse
}

// source returns an answer of the layer being walked, with the headers
// that the callers of the function being walked chained onto its result
// and those of set.
func (b *builder) source(set ...headerUse) source {
	return source{layer: b.layer, headers: slices.Concat(b.inherited, set)}
}

// bare returns an answer of the layer being walked that has no header,
// whatever is chained onto the response: Laravel renders the 404 of a
// file that isn't there as a new response, and copies no header to it.
func (b *builder) bare() source {
	return source{layer: b.layer}
}

// from returns the answer that call builds, with the headers that
// Laravel builds it with and those the function sets on it.
func (b *builder) from(f *frame, call *ast.CallExpr) source {
	set, known := b.sets(f, call)
	if !known {
		return b.bare()
	}

	return b.source(set...)
}

// sets returns the headers of the response that call builds. known is
// false for a response whose status isn't a constant: nothing says which
// response its headers are on, so they are left out, with a warning for
// those the application set.
func (b *builder) sets(f *frame, call *ast.CallExpr) (set []headerUse, known bool) {
	f.used[call] = true

	for _, w := range f.headers[call] {
		name, ok := f.headerName(w)
		if !ok {
			b.g.warn(w.call.Pos(), "a header's name isn't a constant, so the header isn't documented: declare it with //openapi:header")
			continue
		}
		if name == "" || undocumented(name) {
			continue
		}
		use := headerUse{name: name, sure: w.direct, pos: w.call.Pos()}
		if value := f.constant(w.value); value != nil && value.Kind() == constant.String {
			use.value, use.constant = constant.StringVal(value), true
		}
		set = append(set, use)
	}
	if _, runtime := f.runtime[call]; runtime {
		for _, use := range set {
			b.g.warn(use.pos, fmt.Sprintf("the header %q is set on a response whose status isn't a constant, so it isn't documented: declare it with //openapi:header", use.name))
		}

		return nil, false
	}

	if fn := callee(f.info(), call); fn != nil {
		key := funcKey(fn)
		if def := responseHeaders[key]; def != nil {
			use := headerUse{name: def.name, def: def, sure: true, pos: call.Pos()}
			if key == webPkg+".Redirect" && len(call.Args) == 1 {
				if value := f.constant(call.Args[0]); value != nil && value.Kind() == constant.String {
					use.value, use.constant = constant.StringVal(value), true
				}
			}
			set = append(set, use)
		}
	}

	return set, true
}

// headerName returns the name that a write gives its header, where it is
// a constant here.
func (f *frame) headerName(w headerWrite) (string, bool) {
	name := f.constant(w.name)
	if name == nil || name.Kind() != constant.String {
		return "", false
	}

	return constant.StringVal(name), true
}

// wrote records a call that sets a header on the response that on holds.
// method marks WithHeader, which returns the response for more to be
// chained onto, and is the one that the response's media type is read
// from.
func (f *frame) wrote(call *ast.CallExpr, on ast.Expr, method bool) {
	base, direct := f.responseSource(on)
	if name, ok := constString(f.info(), call.Args[0]); ok && undocumented(name) {
		value, known := constString(f.info(), call.Args[1])
		if method && known && base != nil && strings.EqualFold(name, "Content-Type") {
			value, _, _ = strings.Cut(value, ";")
			if _, set := f.media[base]; !set {
				f.media[base] = strings.TrimSpace(value)
			}
		}

		return
	}

	w := headerWrite{call: call, name: call.Args[0], value: call.Args[1], direct: method && direct}
	if base == nil {
		f.lost = append(f.lost, w)
		return
	}
	if _, ok := f.headers[base]; !ok {
		f.bases = append(f.bases, base)
	}
	f.headers[base] = append(f.headers[base], w)
}

// unfollowed reports the headers that the function sets on a response
// the walk couldn't document them on: one it can't follow back to the
// call that built it, as after res = res.WithHeader(...), or one built
// by a call that it reads no response from.
func (b *builder) unfollowed(f *frame) {
	report := func(w headerWrite) {
		what := "a header"
		if name, ok := f.headerName(w); ok {
			if undocumented(name) {
				return
			}
			what = fmt.Sprintf("the header %q", name)
		}
		b.g.warn(w.call.Pos(), what+" is set on a response that can't be followed back to the call that builds it, so it isn't documented: declare it with //openapi:header")
	}

	for _, w := range f.lost {
		report(w)
	}
	for _, base := range f.bases {
		if f.seen[base] && !f.used[base] {
			for _, w := range f.headers[base] {
				report(w)
			}
		}
	}
}

// passes reports whether call calls the next handler from a middleware:
// a value of type web.Next, as the middleware's own parameter is.
func (b *builder) passes(f *frame, call *ast.CallExpr) bool {
	if !b.errorsOnly {
		return false
	}
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := f.info().ObjectOf(id).(*types.Var)

	return ok && isNamed(v.Type(), webPkg, "Next")
}

// literalHeaders returns the headers of a web.Error written as a
// literal: Header: http.Header{"Retry-After": {"120"}}.
func (b *builder) literalHeaders(f *frame, expr ast.Expr) []headerUse {
	if expr == nil || f.info().Types[expr].IsNil() {
		return nil
	}
	lit, ok := ast.Unparen(expr).(*ast.CompositeLit)
	if !ok {
		b.g.warn(expr.Pos(), "the error's headers aren't written out here with constant names, so they aren't documented: declare them with //openapi:header")
		return nil
	}

	var set []headerUse
	for _, element := range lit.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key := f.constant(pair.Key)
		if key == nil || key.Kind() != constant.String {
			b.g.warn(pair.Key.Pos(), "a header's name isn't a constant, so the header isn't documented: declare it with //openapi:header")
			continue
		}
		name := constant.StringVal(key)
		if name == "" || undocumented(name) {
			continue
		}

		use := headerUse{name: name, sure: true, pos: pair.Pos()}
		constants := 0
		if values, ok := ast.Unparen(pair.Value).(*ast.CompositeLit); ok {
			for _, one := range values.Elts {
				if value := f.constant(one); value != nil && value.Kind() == constant.String {
					use.value, use.constant = constant.StringVal(value), true
					set = append(set, use)
					constants++
				}
			}
		}
		if constants == 0 {
			set = append(set, use)
		}
	}

	return set
}

// A headerDoc is one header of a status, from every answer that has it
// and every directive that names it.
type headerDoc struct {
	// spellings are the ways the application's code writes the name.
	spellings []string
	// def is set when Laravel sets the header, and user when the
	// application does: a header may be both.
	def  *headerDef
	user bool
	// values are the constant values the code gives it.
	values []string
	// sure counts the answers that always have the header.
	sure     int
	required bool
	// read marks a header that the code shows, which a directive may
	// describe and not restate.
	read bool
	// name, description and schema are what a directive says.
	name        string
	description string
	schema      *spec.Schema
}

// framework reports whether the header's type is Laravel's to say: it
// sets the header, and nothing the application wrote could say otherwise.
// A Retry-After that the application sets as well may be a date, so the
// header is then a string, as any the application sets is.
func (h *headerDoc) framework() bool {
	return h.def != nil && (!h.user || h.def.schema.Type == "string")
}

// spelling returns the header's name for the document: Laravel's own
// spelling for a header it sets, or else the first of the code's
// spellings in byte order, which puts X-Queue before x-queue.
func (h *headerDoc) spelling() string {
	if h.def != nil {
		return h.def.name
	}
	if len(h.spellings) > 0 {
		return slices.Min(h.spellings)
	}

	return h.name
}

// prose returns the header's description: a directive's, or Laravel's
// for a header that is its own.
func (h *headerDoc) prose() string {
	if h.description != "" || !h.framework() {
		return h.description
	}

	return h.def.description
}

// object returns the header as the document has it. A constant value is
// an example and not a const: a statement that sets another value may be
// one the walk didn't read.
func (h *headerDoc) object() *spec.Header {
	schema := h.schema
	if schema == nil {
		schema = &spec.Schema{Type: "string"}
		if h.framework() {
			copied := h.def.schema
			schema = &copied
		}
		if values := slices.Compact(slices.Sorted(slices.Values(h.values))); len(values) > 0 && schema.Type == "string" {
			for _, value := range values {
				schema.Examples = append(schema.Examples, value)
			}
		}
	}

	return &spec.Header{Description: h.prose(), Required: h.required, Schema: schema}
}

// passed returns the headers that each middleware sets on the responses
// it passes on, by the middleware's layer. One is sure when every call
// of next in the middleware has it for sure.
func (b *builder) passed() map[int][]headerUse {
	out := map[int][]headerUse{}
	for layer, calls := range b.passing {
		always := map[string]int{}
		for _, uses := range calls {
			sure := map[string]bool{}
			for _, use := range uses {
				if use.sure {
					sure[strings.ToLower(use.name)] = true
				}
			}
			for name := range sure {
				always[name]++
			}
		}
		for _, uses := range calls {
			for _, use := range uses {
				use.sure = always[strings.ToLower(use.name)] == len(calls)
				out[layer] = append(out[layer], use)
			}
		}
	}

	return out
}

// headersOf gathers the headers of one status from its answers, each
// with those that the middleware outside it set on the way out. A header
// is required when every answer always has it.
func headersOf(out *outcome, passed map[int][]headerUse) map[string]*headerDoc {
	docs := map[string]*headerDoc{}
	for _, from := range out.sources {
		uses := slices.Clone(from.headers)
		for layer := range from.layer {
			uses = append(uses, passed[layer]...)
		}

		sure := map[string]bool{}
		for _, use := range uses {
			key := strings.ToLower(use.name)
			doc := docs[key]
			if doc == nil {
				doc = &headerDoc{read: true}
				docs[key] = doc
			}
			if use.def != nil {
				doc.def = use.def
			} else {
				doc.user = true
				doc.spellings = append(doc.spellings, use.name)
			}
			if use.constant {
				doc.values = append(doc.values, use.value)
			}
			sure[key] = sure[key] || use.sure
		}
		for key, always := range sure {
			if always {
				docs[key].sure++
			}
		}
	}
	for _, doc := range docs {
		doc.required = doc.sure == len(out.sources)
	}

	return docs
}

// answeredBy reports whether one of the status's answers is of a layer
// that accepts it.
func (out *outcome) answeredBy(accepts func(layer int) bool) bool {
	return slices.ContainsFunc(out.sources, func(from source) bool { return accepts(from.layer) })
}

// headers writes the headers of every response: those the walk read, and
// then those the directives declare.
func (b *builder) headers(statuses []int) map[int]map[string]*headerDoc {
	passed := b.passed()
	docs := map[int]map[string]*headerDoc{}
	for _, status := range statuses {
		docs[status] = headersOf(b.status[status], passed)
	}

	for _, h := range b.declaredHeaders {
		var schema *spec.Schema
		if h.typ != "" {
			t, ok := b.g.headerType(h.declaredHeader)
			if !ok {
				continue
			}
			schema = b.g.schema(t, response, h.d.pos)
		}

		var targets []int
		switch {
		case h.status == 0 && h.middleware:
			// What a middleware sets on every response is on those it
			// passes on, and not on its own.
			targets = slices.DeleteFunc(slices.Clone(statuses), func(status int) bool {
				return !b.status[status].answeredBy(func(layer int) bool { return layer > h.layer })
			})
		case h.status == 0:
			targets = slices.DeleteFunc(slices.Clone(statuses), func(status int) bool {
				return !b.status[status].answeredBy(func(layer int) bool { return layer == h.layer })
			})
		case h.middleware && (b.status[h.status] == nil || !b.status[h.status].answeredBy(func(layer int) bool { return layer == h.layer })):
			// A status on a middleware is its own response, and not the
			// handler's of the same status.
			b.g.diagnose(h.d.pos, fmt.Sprintf("%s names a response that the middleware doesn't answer with: declare it first, with //openapi:response %d", h.d, h.status))
			continue
		case b.status[h.status] == nil:
			b.g.diagnose(h.d.pos, fmt.Sprintf("%s names a response that the operation doesn't have: declare it first, with //openapi:response %d", h.d, h.status))
			continue
		default:
			targets = []int{h.status}
		}

		news, contradicts := false, false
		for _, status := range targets {
			key := strings.ToLower(h.name)
			doc := docs[status][key]
			if doc == nil {
				docs[status][key] = &headerDoc{name: h.name, description: h.description, schema: schema}
				news = true

				continue
			}
			if h.description != "" && h.description != doc.prose() {
				doc.description, news = h.description, true
			}
			switch {
			case schema == nil:
			case !doc.read:
				doc.schema, news = schema, true
			case doc.framework():
				if schema.Type != doc.def.schema.Type {
					contradicts = true
					b.g.diagnose(h.d.pos, fmt.Sprintf("%s says the header is %s, but Laravel sends it as %s: the code's type is kept", h.d, h.typ, doc.def.schema.Type))
				}
			case !sameJSON(schema, &spec.Schema{Type: "string"}):
				// The code shows a string, which every header is: the
				// directive says what the text holds.
				doc.schema, news = schema, true
			}
		}
		if len(targets) > 0 && !news && !contradicts {
			b.g.diagnose(h.d.pos, fmt.Sprintf("%s restates what the code shows: remove it", h.d))
		}
	}

	return docs
}

// written returns the headers of a response as the document's Headers
// object, sorted by name without regard to case, or nil for none.
func written(docs map[string]*headerDoc) *spec.Map[*spec.Header] {
	if len(docs) == 0 {
		return nil
	}

	out := spec.NewMap[*spec.Header]()
	for _, key := range slices.Sorted(func(yield func(string) bool) {
		for key := range docs {
			if !yield(key) {
				return
			}
		}
	}) {
		out.Set(docs[key].spelling(), docs[key].object())
	}

	return out
}

// A declaredHeader is a header that //openapi:header declares.
type declaredHeader struct {
	// d is the directive, for a problem with the header to quote.
	d *directive
	// status is the status of the response that has the header, or 0 for
	// *, every response.
	status int
	// name is the header's name.
	name string
	// typ is the Go type of the header's value, or "" for a string.
	typ string
	// description is "" when the directive gives none.
	description string
}

// A placedHeader is a declared header with the middleware or handler
// that declares it.
type placedHeader struct {
	declaredHeader
	// layer is the layer of what declares the header, as a source's is.
	layer int
	// middleware is false for a handler.
	middleware bool
}

// headerToken is a header's name: a token of RFC 9110.
var headerToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// declaredHeader reads //openapi:header <status|*> <Name> [<type>]
// ["<description>"].
func (g *generator) declaredHeader(d *directive) (declaredHeader, bool) {
	parts := words(d.args)
	out := declaredHeader{d: d}
	if parts[0] != "*" {
		status, err := strconv.Atoi(parts[0])
		if err != nil || len(parts[0]) != 3 || status < 100 || status > 599 {
			g.diagnose(d.pos, fmt.Sprintf("//openapi:header needs a status first, such as 200, or * for every response: %q isn't one", parts[0]))
			return declaredHeader{}, false
		}
		out.status = status
	}
	if len(parts) < 2 {
		g.diagnose(d.pos, fmt.Sprintf("%s needs the header's name after the status, such as X-Total-Count", d))
		return declaredHeader{}, false
	}
	out.name, parts = parts[1], parts[2:]
	switch {
	case !headerToken.MatchString(out.name):
		g.diagnose(d.pos, fmt.Sprintf("%s names the header %s, which isn't a header's name: a name is letters, digits and hyphens, such as X-Total-Count", d, out.name))
		return declaredHeader{}, false
	case strings.EqualFold(out.name, "Content-Type"):
		g.diagnose(d.pos, fmt.Sprintf("%s: Content-Type is the body's media type: give it in //openapi:response", d))
		return declaredHeader{}, false
	}

	if len(parts) > 0 {
		if last := parts[len(parts)-1]; strings.HasPrefix(last, `"`) || strings.HasPrefix(last, "`") {
			if description, err := strconv.Unquote(last); err == nil {
				out.description, parts = description, parts[:len(parts)-1]
			}
		}
	}
	if len(parts) > 1 {
		g.diagnose(d.pos, fmt.Sprintf("%s has %q after the header's name: a type is one word, and a description is in quotes", d, strings.Join(parts, " ")))
		return declaredHeader{}, false
	}
	if len(parts) == 1 {
		out.typ = parts[0]
	}

	return out, true
}

// declaredHeaders reads the //openapi:header directives of a list. A
// header that is declared twice for one status keeps the first.
func (g *generator) declaredHeaders(list []*directive) []declaredHeader {
	var out []declaredHeader
	for _, d := range named(list, "header") {
		h, ok := g.declaredHeader(d)
		if !ok {
			continue
		}
		if slices.ContainsFunc(out, func(other declaredHeader) bool {
			return other.status == h.status && strings.EqualFold(other.name, h.name)
		}) {
			g.diagnose(d.pos, fmt.Sprintf("//openapi:header %s %s is given twice: the first is used", words(d.args)[0], h.name))
			continue
		}
		out = append(out, h)
	}

	return out
}

// headerType returns the Go type that a declared header names. ok is
// false for a type that can't be resolved, or one whose value isn't a
// single piece of text, both of which are reported. It builds no schema,
// so it serves to check a directive that no route reaches.
func (g *generator) headerType(h declaredHeader) (t types.Type, ok bool) {
	t, err := g.resolveType(h.d, h.typ)
	if err != nil {
		g.diagnose(h.d.pos, fmt.Sprintf("//openapi:header %s", err))
		return nil, false
	}
	if !isScalar(t) {
		g.diagnose(h.d.pos, fmt.Sprintf("//openapi:header names %s, which isn't a type a header's value can have: the types are a string, a number, a bool, time.Time, or a named type of one of those", h.typ))
		return nil, false
	}

	return t, true
}

// isScalar reports whether a value of type t is written as one piece of
// text: a string, a number, a bool, or a time.
func isScalar(t types.Type) bool {
	t = types.Unalias(t)
	if _, pointer := t.(*types.Pointer); pointer {
		return false
	}
	if isNamed(t, "time", "Time") {
		return true
	}
	basic, ok := t.Underlying().(*types.Basic)

	return ok && basic.Kind() != types.Uintptr && basic.Info()&(types.IsString|types.IsInteger|types.IsFloat|types.IsBoolean) != 0 && basic.Info()&types.IsUntyped == 0
}

// place files the headers that a middleware or the handler declares, for
// finish to add once every response is known.
func (b *builder) place(list []declaredHeader, middleware bool) {
	for _, h := range list {
		b.declaredHeaders = append(b.declaredHeaders, placedHeader{declaredHeader: h, layer: b.layer, middleware: middleware})
	}
}
