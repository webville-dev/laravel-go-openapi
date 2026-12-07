package generator

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// What Laravel's own functions and middleware answer with can't be read
// from the application's source, so it is written down here. The tables
// were read from go.laravel.com v0.1.0.

const (
	dbPkg         = "go.laravel.com/db"
	middlewarePkg = "go.laravel.com/middleware"

	// notFound is the status of a missing row. It is the one cause the
	// flow analysis takes off an error, where the handler tests for the
	// missing row and answers something else.
	notFound = http.StatusNotFound
)

// The reasons that Laravel answers 401 and 403 for besides the usual one
// for the status, as the responses' descriptions give them.
const (
	reasonUnverified = "The user's email address isn't verified."
	reasonSignature  = "The link's signature is invalid or the link has expired."
	reasonVerifyLink = "The verification link is invalid, has expired, or was sent to another user."
)

// missing are the calls whose error is a *db.NotFoundError when no row
// matches, which web.Fail answers with a 404.
var missing = []string{
	modelPkg + ".Builder.First",
	modelPkg + ".Builder.Sole",
	modelPkg + ".Builder.Find",
	modelPkg + ".Find",
	modelPkg + ".FindMorph",
	dbPkg + ".Query.First",
	dbPkg + ".Query.FirstInto",
	dbPkg + ".Query.Sole",
	dbPkg + ".Query.Find",
}

// A middlewareEffect is what one of Laravel's middleware does to every
// route behind it.
type middlewareEffect struct {
	// causes are the errors it answers with.
	causes causes
	// scheme is the security scheme it asks for: "bearer" or "session".
	scheme string
	// signed marks a middleware that checks a signed URL.
	signed bool
	// own are the headers of the errors it answers with, and passes
	// those it sets on every response it passes on from next.
	own, passes []*headerDef
}

// middlewares are Laravel's middleware, by the name the route table gives
// them without their type arguments.
var middlewares = map[string]middlewareEffect{
	authPkg + ".via":                  {causes: causes{{status: http.StatusUnauthorized}}, scheme: "bearer"},
	authPkg + ".Authenticate":         {causes: causes{{status: http.StatusUnauthorized}}, scheme: "session"},
	authPkg + ".RequireVerifiedEmail": {causes: causes{{status: http.StatusUnauthorized}, {status: http.StatusForbidden, reason: reasonUnverified}}},
	middlewarePkg + ".ValidateSignature": {
		causes: causes{{status: http.StatusForbidden, reason: reasonSignature}},
		signed: true,
	},
	// The 429 is a *rate.TooManyAttemptsError, whose Header method gives
	// all four. Every other response has the two that Throttle sets after
	// next returns, or the same two from a stricter throttle inside it.
	middlewarePkg + ".Throttle": {
		causes: causes{{status: http.StatusTooManyRequests}},
		own:    []*headerDef{headerRetryAfter, headerRateLimit, headerRateRemaining, headerRateReset},
		passes: []*headerDef{headerRateLimit, headerRateRemaining},
	},
}

// always returns Laravel's headers as ones an answer always has.
func always(defs []*headerDef) []headerUse {
	uses := make([]headerUse, len(defs))
	for i, def := range defs {
		uses[i] = headerUse{name: def.name, def: def, sure: true}
	}

	return uses
}

// middlewareName returns a middleware's name without its type arguments,
// so "go.laravel.com/auth.via[app/models.User]" is "go.laravel.com/auth.via"
// and "app/middleware.Require[app/models.User].func1" keeps ".func1".
func middlewareName(name string) string {
	return strings.TrimSuffix(stripTypeArgs(name), "-fm")
}

// middleware documents what the route's middleware does before the handler
// runs: Laravel's from the table, and the application's own from its
// source, as a handler's is read.
//
// Each is a layer around the next, outermost first, and the handler is
// the innermost: what a middleware sets on the response of next is on
// the answers of the layers inside it, and never on its own.
func (b *builder) middleware() {
	defer func() { b.layer = len(b.route.Middleware) }()
	for layer, name := range b.route.Middleware {
		b.layer = layer
		bare := middlewareName(name)
		if effect, ok := middlewares[bare]; ok {
			for _, one := range effect.causes {
				b.impliedFrom(b.source(always(effect.own)...), one.status, one.reason)
			}
			if len(effect.passes) > 0 {
				b.passing[layer] = append(b.passing[layer], always(effect.passes))
			}
			b.signed = b.signed || effect.signed
			b.secure(effect.scheme)

			continue
		}
		if strings.HasPrefix(bare, "go.laravel.com") {
			continue
		}

		fn, cl, site, near, why := b.g.middlewareFunc(bare)
		if cl != nil {
			prevUnbound, prevUsed := b.g.unbound, b.g.usedUnbound
			bound, unbound, warnMsg := b.g.resolveTypeArgs(cl.owner, ownerName(cl.decl.pkg, cl.owner), "middleware", "", "", false)
			if warnMsg != "" {
				b.g.unbound = unbound
				b.g.usedUnbound = false
			}
			b.errorsOnly = true
			b.walkClosure(cl.decl.pkg, cl.lit, bound)
			b.errorsOnly = false
			if site.IsValid() {
				b.declare(b.g.declaredResponses(b.g.directives[site]))
				b.place(b.g.declaredHeaders(b.g.directives[site]), true)
			}
			if warnMsg != "" && b.g.usedUnbound {
				b.g.warn(cl.owner.Pos(), warnMsg)
			}
			b.g.unbound, b.g.usedUnbound = prevUnbound, prevUsed

			continue
		}

		decl, ok := b.g.funcs[fn]
		if fn == nil || !ok {
			if fn != nil && why == "" {
				why = "its body couldn't be read"
			}
			if why != "" {
				b.g.warn(near, fmt.Sprintf("the middleware %s couldn't be read (%s), so the errors it answers with aren't documented: declare it as a type or a function", name, why))
			}
			continue
		}

		// Only the errors are the middleware's to document: it passes
		// every other request on to the handler.
		b.errorsOnly = true
		b.walk(decl, nil, nil, 0)
		b.errorsOnly = false
		b.declare(b.g.declaredResponses(b.g.directives[site]))
		b.place(b.g.declaredHeaders(b.g.directives[site]), true)
	}
}

// middlewareFunc finds the function or resolved closure that runs a
// middleware of the application's: the Handle method of a type, a
// function, or a closure. site is where the middleware's directives are
// filed (the type, function, or middleware factory), and near is the
// position for a warning when the middleware can't be read.
func (g *generator) middlewareFunc(name string) (fn *types.Func, cl *resolvedClosure, site, near token.Pos, why string) {
	path, symbol := splitHandler(name)
	pkg := g.pkgs[path]
	if pkg == nil {
		return nil, nil, token.NoPos, token.NoPos, "its package's source couldn't be read"
	}

	if found, foundSite := lookupMiddleware(pkg, symbol); found != nil {
		return found, nil, foundSite, found.Pos(), ""
	}

	cl, near, reason, isClosure := g.resolveClosure(pkg, symbol, roleMiddleware, "", "")
	if cl != nil {
		if isMiddlewareFactory(cl.decl.pkg, cl.decl.decl) {
			site = cl.decl.decl.Name.Pos()
		}

		return nil, cl, site, cl.lit.Pos(), ""
	}
	if reason != "" {
		return nil, nil, token.NoPos, near, reason
	}
	if isClosure && g.closuresOff {
		g.warnClosuresOff()

		return nil, nil, token.NoPos, token.NoPos, ""
	}

	return nil, nil, token.NoPos, token.NoPos, "it wasn't found in its package"
}

// secure documents the authentication that a middleware asks for.
func (b *builder) secure(scheme string) {
	switch scheme {
	case "bearer":
		b.g.security.Set("bearerAuth", &spec.SecurityScheme{
			Type:        "http",
			Scheme:      "bearer",
			Description: "Send the API token in the Authorization header: `Authorization: Bearer <token>`.",
		})
		b.op.Security = []map[string][]string{{"bearerAuth": {}}}
	case "session":
		if b.op.Security != nil {
			// A token guard on the same route is the one a client uses.
			return
		}
		b.g.security.Set("sessionAuth", &spec.SecurityScheme{
			Type:        "apiKey",
			In:          "cookie",
			Name:        b.g.cfg.SessionCookie,
			Description: "The session cookie that logging in sets.",
		})
		b.op.Security = []map[string][]string{{"sessionAuth": {}}}
	}
}

// signedParameters documents the query parameters of a signed URL, which
// Laravel reads itself: auth.VerifyEmail and the ValidateSignature
// middleware check them. A link that never expires has no expires.
func (b *builder) signedParameters() {
	has := func(name string) bool {
		return slices.ContainsFunc(b.op.Parameters, func(p *spec.Parameter) bool { return p.In == "query" && p.Name == name })
	}
	const follow = " It is part of the signed link: follow the link as it was sent."

	if !has("expires") {
		b.op.Parameters = append(b.op.Parameters, &spec.Parameter{
			Name:        "expires",
			In:          "query",
			Description: "When the link stops working, as a Unix time in seconds." + follow,
			Schema:      &spec.Schema{Type: "integer", Format: "int64"},
		})
	}
	if !has("signature") {
		b.op.Parameters = append(b.op.Parameters, &spec.Parameter{
			Name:        "signature",
			In:          "query",
			Required:    true,
			Description: "The link's signature." + follow,
			Schema:      &spec.Schema{Type: "string", Pattern: "^[0-9A-Fa-f]{64}$"},
		})
	}
}

// effect documents what a call of one of Laravel's functions says about
// the operation, and returns what each of its results may answer with as
// an error. known is false for a function the tables don't have.
func (b *builder) effect(f *frame, call *ast.CallExpr, fn *types.Func, key string) (results []causes, known bool) {
	arg := func(i int) ast.Expr {
		if i < len(call.Args) {
			return call.Args[i]
		}

		return nil
	}
	// last gives the error, which is a function's last result, its causes.
	last := func(held causes) []causes {
		results := make([]causes, fn.Signature().Results().Len())
		if len(results) > 0 {
			results[len(results)-1] = held
		}

		return results
	}

	switch {
	case slices.Contains(missing, key):
		return last(causes{{status: notFound}}), true

	case key == authPkg+".VerifyEmail":
		b.signed = true

		return last(causes{{status: http.StatusUnauthorized}, {status: http.StatusForbidden, reason: reasonVerifyLink}}), true

	case key == authPkg+".Authorize" || key == authPkg+".AuthorizeFor":
		b.implied(http.StatusForbidden)
		// The policy's own error is the one both return. The policy is the
		// last argument: AuthorizeFor is given who it asks about before it.
		return last(f.causesOf(arg(len(call.Args) - 1))), true

	case key == authPkg+".Can" || key == authPkg+".Allows":
		// A denial becomes false, nil; any other error the policy returns
		// comes back as the error result. The policy is the last argument:
		// Allows is given who it asks about before it.
		return last(f.causesOf(arg(len(call.Args) - 1)).withoutDenials()), true

	case key == authPkg+".Ability.Allowed" || key == authPkg+".GuestAbility.Allowed":
		// Allowed delegates to Can with the receiver as the policy.
		return last(f.causesOf(receiver(call)).withoutDenials()), true

	case key == authPkg+".Found":
		// A missing user is nil, nil.
		return last(f.causesOf(arg(1)).without(notFound)), true

	case key == authPkg+".Deny" || key == authPkg+".Allow":
		return last(causes{{status: http.StatusForbidden, denial: true}}), true

	case key == authPkg+".DenyAsNotFound":
		return last(causes{{status: notFound, denial: true}}), true

	case key == authPkg+".DenyWithStatus":
		if status, ok := f.constInt(arg(0)); ok {
			return last(causes{{status: int(status), denial: true}}), true
		}
		b.g.warn(call.Pos(), "the status isn't a constant, so the error response it sends isn't documented")

		return nil, true

	case key == dbPkg+".Transaction":
		// The transaction returns the error its callback returns.
		if lit, ok := ast.Unparen(arg(1)).(*ast.FuncLit); ok {
			if returned := f.lits[lit]; len(returned) > 0 {
				return last(returned[len(returned)-1]), true
			}
		}

		return nil, true

	case key == "fmt.Errorf":
		// An error that wraps another answers as the one it wraps does.
		return last(b.wrapped(f, call)), true

	case key == "errors.Join":
		// An error that joins others answers as any of them does.
		var held causes
		for _, one := range call.Args {
			if implementsError(f.info().TypeOf(one)) {
				held = held.with(f.causesOf(one)...)
			}
		}

		return last(held), true

	case key == dbPkg+".IsNotFound" || key == "errors.Is" || key == "errors.As" || key == "errors.AsType":
		// A test for the missing row that isn't an if's condition handles
		// the miss somehow, so the error no longer implies a 404.
		if obj := f.missingTest(call); obj != nil && !f.refined[call] {
			f.errs.apply([]fact{{obj, false}})
		}

		return nil, true
	}

	return nil, false
}

// wrapped returns what the errors that a call of fmt.Errorf wraps answer
// with. Only the operand of a %w is wrapped: an error written with %v or
// %s is text in the new error, which errors.Is and Laravel see nothing
// of, so the response it would have answered with isn't one the new error
// answers with.
//
// A format that isn't a constant doesn't say which operands it wraps, so
// none is read as wrapped, and an operand that would have answered with
// something is a warning.
func (b *builder) wrapped(f *frame, call *ast.CallExpr) causes {
	if len(call.Args) == 0 {
		return nil
	}
	operands := call.Args[1:]

	format := f.constant(call.Args[0])
	if format == nil || format.Kind() != constant.String || call.Ellipsis.IsValid() {
		for _, one := range operands {
			if implementsError(f.info().TypeOf(one)) && len(f.causesOf(one)) > 0 {
				b.g.warn(call.Pos(), "the format isn't a constant, so the errors it wraps can't be read: the responses they answer with aren't documented")
				break
			}
		}

		return nil
	}

	var held causes
	for _, i := range wrappedOperands(constant.StringVal(format)) {
		if i < len(operands) && implementsError(f.info().TypeOf(operands[i])) {
			held = held.with(f.causesOf(operands[i])...)
		}
	}

	return held
}

// wrappedOperands returns which operands of a format its %w verbs take,
// counted from 0 for the first after the format. It counts as the fmt
// package does: a * for a width or a precision takes an operand, an
// index such as %[2]w chooses one, and %% takes none.
func wrappedOperands(format string) []int {
	var wrapped []int
	next := 0
	for i := 0; i < len(format); {
		if format[i] != '%' {
			i++
			continue
		}
		i++

		// index reads an operand's index, [n], and reports whether what
		// is there is one that fmt accepts.
		index := func() bool {
			if i >= len(format) || format[i] != '[' {
				return true
			}
			end := strings.IndexByte(format[i:], ']')
			if end < 0 {
				i = len(format)

				return false
			}
			n, err := strconv.Atoi(format[i+1 : i+end])
			i += end + 1
			if err != nil || n < 1 {
				return false
			}
			next = n - 1

			return true
		}
		// number reads a width or a precision: digits, or a * that takes
		// an operand.
		number := func() {
			if i < len(format) && format[i] == '*' {
				next++
				i++

				return
			}
			for i < len(format) && format[i] >= '0' && format[i] <= '9' {
				i++
			}
		}

		for i < len(format) && strings.IndexByte("+-# 0", format[i]) >= 0 {
			i++
		}
		ok := index()
		number()
		if i < len(format) && format[i] == '.' {
			i++
			ok = index() && ok
			number()
		}
		ok = index() && ok
		if i >= len(format) {
			break
		}

		verb, size := utf8.DecodeRuneInString(format[i:])
		i += size
		switch {
		case verb == '%':
			// A percent sign, which takes no operand.
		case !ok:
			// fmt prints BADINDEX for the verb, and wraps nothing with it.
		default:
			if verb == 'w' {
				wrapped = append(wrapped, next)
			}
			next++
		}
	}

	return wrapped
}

// missingTest returns the error variable that call tests for being the
// error of a missing row: db.IsNotFound(err), errors.Is(err,
// sql.ErrNoRows), or errors.As and errors.AsType for *db.NotFoundError.
func (f *frame) missingTest(call *ast.CallExpr) types.Object {
	fn := callee(f.info(), call)
	if fn == nil || len(call.Args) == 0 {
		return nil
	}
	id, ok := ast.Unparen(call.Args[0]).(*ast.Ident)
	if !ok {
		return nil
	}
	obj := f.info().ObjectOf(id)

	switch funcKey(fn) {
	case dbPkg + ".IsNotFound":
		return obj
	case "errors.Is":
		if len(call.Args) == 2 {
			if target := identOf(ast.Unparen(call.Args[1])); target != nil {
				if v, ok := f.info().ObjectOf(target).(*types.Var); ok && v.Pkg() != nil && v.Pkg().Path() == "database/sql" && v.Name() == "ErrNoRows" {
					return obj
				}
			}
		}
	case "errors.As":
		if len(call.Args) == 2 {
			if ptr, ok := f.info().TypeOf(call.Args[1]).(*types.Pointer); ok && isNamed(ptr.Elem(), dbPkg, "NotFoundError") {
				return obj
			}
		}
	case "errors.AsType":
		if instance, ok := f.info().Instances[calleeIdent(call)]; ok && instance.TypeArgs.Len() == 1 && isNamed(instance.TypeArgs.At(0), dbPkg, "NotFoundError") {
			return obj
		}
	}

	return nil
}

// composite documents an error built as a literal: &web.Error{Status: 409}.
func (b *builder) composite(f *frame, lit *ast.CompositeLit) {
	if !isNamed(f.info().TypeOf(lit), webPkg, "Error") {
		return
	}
	var status int64
	var known bool
	var header ast.Expr
	for _, element := range lit.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		name, ok := pair.Key.(*ast.Ident)
		switch {
		case !ok:
		case name.Name == "Status":
			if status, known = f.constInt(pair.Value); !known {
				b.g.warn(pair.Value.Pos(), "the status isn't a constant, so the error response it sends isn't documented")
			}
		case name.Name == "Header":
			header = pair.Value
		}
	}
	if known {
		// The headers go where the status does: on the response of every
		// place the literal is written, whether or not it fails there.
		b.failFrom(b.source(b.literalHeaders(f, header)...), int(status))
	}
}

// constInt returns the integer that expr is where the walk is, through a
// helper's parameters.
func (f *frame) constInt(expr ast.Expr) (int64, bool) {
	if expr == nil {
		return 0, false
	}
	value := f.constant(expr)
	if value == nil {
		return 0, false
	}

	return constInt64(value)
}
