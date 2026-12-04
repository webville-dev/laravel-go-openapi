package generator

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// fieldRules are the rules of one field, as read from the source of its
// form's Rules method.
type fieldRules struct {
	required bool
	// min and max are the bounds of Min, Max, Between, and Size, which
	// measure the field by its type.
	min, max   *float64
	multipleOf *float64
	// enum are the values that In allows, and not the ones that NotIn
	// refuses. Nil is no such rule, or one whose values couldn't be read.
	enum []any
	// enumOf is the named type that In's values are of, as Plan is for
	// In(PlanFree, PlanPro), or nil when they are of a plain type.
	enumOf *types.Named
	not    []any
	// format is the format of the rules that are always written as one,
	// such as Email and UUID. The last of them wins.
	format string
	// patterns are the field's own Regex rules, translated, in the order
	// they are written. They come before any pattern in text.
	patterns []string
	// filled marks a field that can't be empty when it is sent, and
	// present one that must be sent, empty or not.
	filled, present bool
	// accepted is true for a field that must be accepted, such as a
	// checkbox, and false for one that must be declined.
	accepted *bool
	// text are the rules that a string's schema can say, in the order they
	// are written.
	text []textRule
	// requiredKeys and allowedKeys are the keys a map must and may have.
	requiredKeys, allowedKeys []string
	// each holds the rules inside rule.Each, for a list's items.
	each *fieldRules
	// distinct marks a list whose items must all differ.
	distinct bool
	// confirmed marks a field that must match its <name>_confirmation,
	// which the request sends and the form needn't declare.
	confirmed bool
	// extra are the rules that JSON Schema can't express.
	extra []string
	// unread are the warnings about rules that couldn't be read, which a
	// directive on the field can answer. They are reported once, where the
	// field is first documented.
	unread []unread
}

// textRule is a rule about text that has a keyword in JSON Schema: a
// format, a pattern, or an encoding. It is listed by name in x-rules where
// the keyword can't be written: on a field that isn't text, beside another
// format, or beside another pattern, since two patterns need an allOf that
// client generators such as orval can't read.
type textRule struct {
	// name is the rule as x-rules lists it when its keyword can't be
	// written.
	name string
	// format, pattern, and encoding are the keyword's value. One of them
	// is set.
	format, pattern, encoding string
}

// namedPatterns are the patterns of Laravel's rules that are regular
// expressions, in Go's syntax as go.laravel.com/validation/rule declares
// them, and of ASCII, which it checks in code.
// TestNamedRulesMatchLaravels checks each against the rule itself.
var namedPatterns = map[string]string{
	"ULID":      `^[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}$`,
	"HexColor":  `(?i)^#(?:(?:[0-9a-f]{3}){1,2}|(?:[0-9a-f]{4}){1,2})\n?$`,
	"Alpha":     `^[\pL\pM]+$`,
	"AlphaNum":  `^[\pL\pM\pN]+$`,
	"AlphaDash": `^[\pL\pM\pN_-]+$`,
	"ASCII":     `^[\x00-\x7F]*$`,
}

// namedFormats are the rules that a format says.
var namedFormats = map[string]string{
	"IPv4":     "ipv4",
	"IPv6":     "ipv6",
	"Date":     "date",
	"DateTime": "date-time",
}

// unread is a warning about a rule that couldn't be read. It is held with
// the field's rules and not reported at once, because a directive on the
// field may say what the rule couldn't: report gives the warning the first
// time the field is documented, and a field that a directive describes
// drops it.
type unread struct {
	pos     token.Pos
	message string
}

// reading is the Rules method being read.
type reading struct {
	info *types.Info
	// field is the field whose rules are being read.
	field string
	// locals are the method's variables that are assigned a value once.
	locals map[types.Object]ast.Expr
}

// typeRules are the rules that one type's Rules method gives its fields.
// A field the method doesn't mention has no entry, and a type without a
// Rules method, or with one the generator couldn't read, has no fields.
type typeRules struct {
	fields map[*types.Var]*fieldRules
}

// rulesOf returns the rules of a form's fields, with those of the structs
// it embeds.
func (g *generator) rulesOf(t types.Type) map[*types.Var]*fieldRules {
	t, _ = strip(t)
	named, ok := t.(*types.Named)
	if !ok {
		return nil
	}

	rules := map[*types.Var]*fieldRules{}
	g.collectRules(named, rules, map[*types.TypeName]bool{})

	return rules
}

// collectRules adds the rules of named's own fields to into, then those of
// the structs it embeds, at any depth. A form's rules for its own fields
// and an embedded form's for its fields never meet, since each is keyed by
// its own field. seen ends the walk for a struct that embeds itself
// through a pointer.
func (g *generator) collectRules(named *types.Named, into map[*types.Var]*fieldRules, seen map[*types.TypeName]bool) {
	if seen[named.Obj()] {
		return
	}
	seen[named.Obj()] = true

	maps.Copy(into, g.typeRules(named).fields)
	if st, ok := named.Underlying().(*types.Struct); ok {
		g.embeddedRules(st, into, seen)
	}
}

// embeddedRules adds to into the rules of the structs that st embeds.
func (g *generator) embeddedRules(st *types.Struct, into map[*types.Var]*fieldRules, seen map[*types.TypeName]bool) {
	for i := range st.NumFields() {
		if !st.Field(i).Embedded() {
			continue
		}
		inner, _ := strip(st.Field(i).Type())
		if embedded, ok := inner.(*types.Named); ok {
			g.collectRules(embedded, into, seen)
		}
	}
}

// passed are the rule.Field arguments that a handler passes to
// ValidateInto, ValidateInInto, or QueryInto: the arguments of call from
// the index from, as they are written in the function that f walks.
type passed struct {
	f    *frame
	call *ast.CallExpr
	from int
}

// passedRules returns the rules that a handler passes for the fields of
// t, with those of the structs t embeds. Laravel runs them in place of
// t's own Rules method, which isn't read here; a struct that t embeds or
// holds is still checked by its own.
//
// A list that is spread into the call is built when the request arrives,
// and an empty one would leave t's own rules in force, so neither is
// known: the fields are documented without rules, with a warning.
func (g *generator) passedRules(t types.Type, given *passed) map[*types.Var]*fieldRules {
	own := &typeRules{fields: map[*types.Var]*fieldRules{}}
	if given.call.Ellipsis.IsValid() {
		g.warn(given.call.Pos(), "the fields' rules are a list built when the request arrives, so they can't be read: the fields are documented without them")
	} else {
		info := given.f.info()
		g.reading = &reading{info: info}
		if body := given.f.decl.decl.Body; body != nil {
			g.reading.locals = onceAssigned(info, body)
		}
		for _, arg := range given.call.Args[given.from:] {
			g.readField(given.f.decl, arg, own)
		}
		g.reading = nil
	}

	rules := own.fields
	seen := map[*types.TypeName]bool{}
	inner, _ := strip(t)
	if named, ok := inner.(*types.Named); ok {
		seen[named.Obj()] = true
	}
	if st, ok := inner.Underlying().(*types.Struct); ok {
		g.embeddedRules(st, rules, seen)
	}

	return rules
}

// typeRules reads the Rules method that named declares.
func (g *generator) typeRules(named *types.Named) *typeRules {
	if cached, ok := g.rules[named.Obj()]; ok {
		return cached
	}
	rules := &typeRules{fields: map[*types.Var]*fieldRules{}}
	g.rules[named.Obj()] = rules

	origin := named.Origin()
	for method := range origin.Methods() {
		if method.Name() != "Rules" {
			continue
		}
		decl, ok := g.funcs[method]
		if !ok {
			g.warn(method.Pos(), fmt.Sprintf("the source of %s.Rules couldn't be read, so its rules aren't documented", named.Obj().Name()))
			break
		}
		g.readRules(decl, rules)
	}

	return rules
}

// readRules reads the fields' rules from the validation.For call of a
// Rules method.
func (g *generator) readRules(decl funcDecl, into *typeRules) {
	info := decl.pkg.TypesInfo
	var calls []*ast.CallExpr
	ast.Inspect(decl.decl.Body, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if fn := callee(info, call); fn != nil && funcKey(fn) == validationPkg+".For" {
				calls = append(calls, call)
			}
		}

		return true
	})

	switch len(calls) {
	case 0:
		g.warn(decl.decl.Pos(), "the rules aren't built with validation.For, so they can't be read: the fields are documented without them")
		return
	case 1:
	default:
		g.warn(decl.decl.Pos(), "the rules are chosen when the request arrives, with more than one validation.For: only the last is documented")
	}

	g.reading = &reading{info: info, locals: onceAssigned(info, decl.decl.Body)}
	defer func() { g.reading = nil }()

	call := calls[len(calls)-1]
	if call.Ellipsis.IsValid() {
		g.warn(call.Pos(), "the fields' rules are a list built when the request arrives, so they can't be read: the fields are documented without them")
		return
	}
	for _, arg := range call.Args[1:] {
		g.readField(decl, arg, into)
	}
}

// readField reads one rule.Field(&form.Name, rules...).
func (g *generator) readField(decl funcDecl, expr ast.Expr, into *typeRules) {
	info := decl.pkg.TypesInfo

	// Label and Invalid are chained onto the Field call.
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	for ok {
		if fn := callee(info, call); fn != nil && funcKey(fn) == rulePkg+".Field" {
			break
		}
		sel, isMethod := call.Fun.(*ast.SelectorExpr)
		if !isMethod {
			ok = false
			break
		}
		call, ok = ast.Unparen(sel.X).(*ast.CallExpr)
	}
	if !ok || len(call.Args) == 0 {
		g.warn(expr.Pos(), "this field's rules aren't a rule.Field call, so they can't be read")
		return
	}

	v := fieldOf(info, call.Args[0])
	if v == nil {
		g.warn(call.Args[0].Pos(), "the field isn't named as &form.Field, so its rules can't be read")
		return
	}
	rules := into.fields[v]
	if rules == nil {
		rules = &fieldRules{}
		into.fields[v] = rules
	}
	if call.Ellipsis.IsValid() {
		g.warn(call.Pos(), fmt.Sprintf("the rules of %s are a list built when the request arrives, so they can't be read", v.Name()))
		return
	}
	g.reading.field = v.Name()
	for _, arg := range call.Args[1:] {
		g.readRule(info, arg, rules, false)
	}
}

// fieldOf returns the field that &form.Field points to.
func fieldOf(info *types.Info, expr ast.Expr) *types.Var {
	unary, ok := ast.Unparen(expr).(*ast.UnaryExpr)
	if !ok || unary.Op != token.AND {
		return nil
	}
	sel, ok := ast.Unparen(unary.X).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	if _, direct := ast.Unparen(sel.X).(*ast.Ident); !direct {
		return nil
	}
	selection := info.Selections[sel]
	if selection == nil {
		return nil
	}
	v, _ := selection.Obj().(*types.Var)

	return v
}

// readRule reads one rule into rules. A rule inside rule.When applies to
// some requests only, so it is listed as conditional rather than enforced.
func (g *generator) readRule(info *types.Info, expr ast.Expr, rules *fieldRules, conditional bool) {
	expr = ast.Unparen(expr)
	extra := func() {
		name := g.ruleName(info, expr)
		if conditional {
			name = "when:" + name
		}
		if !slices.Contains(rules.extra, name) {
			rules.extra = append(rules.extra, name)
		}
	}
	number := func(arg ast.Expr) *float64 {
		value := info.Types[arg].Value
		if value == nil || (value.Kind() != constant.Int && value.Kind() != constant.Float) {
			g.warn(arg.Pos(), "the limit isn't a constant, so it isn't documented")
			return nil
		}
		n, _ := constant.Float64Val(value)

		return &n
	}
	values := func(call *ast.CallExpr) []any {
		unknown := func() []any {
			rules.unread = append(rules.unread, unread{call.Pos(), fmt.Sprintf(
				"the values of %s are built when the request arrives, so they aren't documented: pass constants or a package-level list of them, or declare them with //openapi:type",
				g.reading.field,
			)})

			return nil
		}

		var out []any
		for i, arg := range call.Args {
			if call.Ellipsis.IsValid() && i == len(call.Args)-1 {
				// In(statuses...) takes a list, which is the same for every
				// request when nothing changes it.
				spread, ok := g.constList(info, arg, g.reading.locals, 0)
				if !ok {
					return unknown()
				}
				out = append(out, spread...)

				continue
			}
			value, ok := constValue(info.Types[arg].Value)
			if !ok {
				return unknown()
			}
			out = append(out, value)
		}

		// The same value twice says nothing more.
		var distinct []any
		for _, value := range out {
			if !slices.Contains(distinct, value) {
				distinct = append(distinct, value)
			}
		}

		return distinct
	}

	// matching records a rule that text match the Go pattern source.
	matching := func(source string) {
		pattern, err := ecmaPattern(source)
		if err != nil {
			extra()
			return
		}
		rules.text = append(rules.text, textRule{name: g.ruleName(info, expr), pattern: pattern})
	}
	// counts returns a rule's arguments when there are want of them and
	// all are constant whole numbers of at least zero.
	counts := func(call *ast.CallExpr, want int) ([]int64, bool) {
		if len(call.Args) != want {
			return nil, false
		}
		var out []int64
		for _, arg := range call.Args {
			n, ok := constInt(info, arg)
			if !ok || n < 0 || call.Ellipsis.IsValid() {
				return nil, false
			}
			out = append(out, n)
		}

		return out, true
	}
	// texts returns a rule's arguments when all are constant text.
	texts := func(call *ast.CallExpr) ([]string, bool) {
		var out []string
		for _, arg := range call.Args {
			text, ok := constString(info, arg)
			if !ok || call.Ellipsis.IsValid() {
				return nil, false
			}
			out = append(out, text)
		}

		return out, true
	}
	// alternatives writes texts as a group that matches any one of them.
	// An empty text matches nothing in Laravel, and is left out.
	alternatives := func(texts []string) (string, bool) {
		var quoted []string
		for _, text := range texts {
			if text != "" {
				quoted = append(quoted, regexp.QuoteMeta(text))
			}
		}

		return "(?:" + strings.Join(quoted, "|") + ")", len(quoted) > 0
	}

	if conditional {
		if call, ok := expr.(*ast.CallExpr); !ok || ruleKey(info, call) != rulePkg+".When" {
			extra()
			return
		}
	}

	switch e := expr.(type) {
	case *ast.SelectorExpr, *ast.Ident:
		obj := info.ObjectOf(identOf(e))
		if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != rulePkg {
			if _, local := obj.(*types.Var); local && obj.Parent() != obj.Pkg().Scope() {
				g.warn(expr.Pos(), fmt.Sprintf("the rule %s is a variable set when the request arrives, so it can't be read", obj.Name()))
				return
			}
			extra()
			return
		}

		switch obj.Name() {
		case "Required":
			rules.required = true
		case "Email":
			rules.format = "email"
		case "URL":
			rules.format = "uri"
		case "UUID":
			rules.format = "uuid"
		case "Distinct":
			rules.distinct = true
		case "Password":
			rules.format = "password"
			extra()
		case "Confirmed":
			// That the two match is still only said in x-rules.
			rules.confirmed = true
			extra()
		case "Present":
			rules.present = true
		case "Filled":
			rules.filled = true
		case "Accepted", "Declined":
			// Both fail a field that isn't sent.
			rules.required = true
			rules.accepted = new(obj.Name() == "Accepted")
		case "Base64":
			rules.text = append(rules.text, textRule{name: g.ruleName(info, expr), encoding: "base64"})
		case "Bail", "String", "File":
			// These say nothing that the field's type doesn't.
		default:
			if format, ok := namedFormats[obj.Name()]; ok {
				rules.text = append(rules.text, textRule{name: g.ruleName(info, expr), format: format})
			} else if source, ok := namedPatterns[obj.Name()]; ok {
				matching(source)
			} else {
				extra()
			}
		}

	case *ast.CallExpr:
		// A method chained onto a rule adjusts it, as Message and Ignore
		// do, so the rule it is chained onto is the one to read.
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && info.Selections[sel] != nil {
			if isNamed(info.TypeOf(sel.X), rulePkg, "PasswordRule") {
				rules.format = "password"
				if sel.Sel.Name == "Min" && len(e.Args) == 1 {
					rules.min = number(e.Args[0])
				}
				g.readRule(info, sel.X, rules, false)

				return
			}
			if isNamed(info.TypeOf(sel.X), rulePkg, "Check") || isNamed(info.TypeOf(sel.X), rulePkg, "EachRule") {
				g.readRule(info, sel.X, rules, false)
				return
			}
			extra()

			return
		}

		arg := func(i int) ast.Expr {
			if i < len(e.Args) {
				return e.Args[i]
			}

			return nil
		}
		switch ruleKey(info, e) {
		case rulePkg + ".Min":
			rules.min = number(arg(0))
		case rulePkg + ".Max":
			rules.max = number(arg(0))
		case rulePkg + ".Between":
			rules.min, rules.max = number(arg(0)), number(arg(1))
		case rulePkg + ".Size":
			rules.min = number(arg(0))
			rules.max = rules.min
		case rulePkg + ".MultipleOf":
			rules.multipleOf = number(arg(0))
		case rulePkg + ".In":
			rules.enum, rules.enumOf = values(e), typeArgument(info, e)
		case rulePkg + ".NotIn":
			rules.not = values(e)
		case rulePkg + ".Regex":
			source, ok := constString(info, arg(0))
			if !ok {
				g.warn(e.Pos(), "the pattern isn't a constant, so it isn't documented")
				break
			}
			pattern, err := ecmaPattern(source)
			if err != nil {
				// The document is looser than the application here, and
				// never wrong: the rule is still listed for a reader.
				g.warn(e.Pos(), fmt.Sprintf("the pattern %s can't be written as an ECMA-262 pattern (%s): it is listed in x-rules instead", source, err))
				if name := "regex:" + source; !slices.Contains(rules.extra, name) {
					rules.extra = append(rules.extra, name)
				}
				break
			}
			rules.patterns = append(rules.patterns, pattern)
		case rulePkg + ".Digits":
			if n, ok := counts(e, 1); ok {
				matching(fmt.Sprintf(`^[0-9]{%d}$`, n[0]))
			} else {
				extra()
			}
		case rulePkg + ".DigitsBetween":
			if n, ok := counts(e, 2); ok && n[0] <= n[1] {
				matching(fmt.Sprintf(`^[0-9]{%d,%d}$`, max(n[0], 1), n[1]))
			} else {
				extra()
			}
		case rulePkg + ".MinDigits":
			if n, ok := counts(e, 1); ok {
				matching(fmt.Sprintf(`^[0-9]{%d,}$`, max(n[0], 1)))
			} else {
				extra()
			}
		case rulePkg + ".MaxDigits":
			if n, ok := counts(e, 1); ok && n[0] >= 1 {
				matching(fmt.Sprintf(`^[0-9]{1,%d}$`, n[0]))
			} else {
				extra()
			}
		case rulePkg + ".StartsWith", rulePkg + ".EndsWith":
			affixes, ok := texts(e)
			group, some := alternatives(affixes)
			switch {
			case !ok || !some:
				extra()
			case ruleKey(info, e) == rulePkg+".StartsWith":
				matching("^" + group)
			default:
				matching(group + "$")
			}
		case rulePkg + ".RequiredKeys":
			if keys, ok := texts(e); ok && rules.requiredKeys == nil {
				rules.requiredKeys = keys
			} else {
				extra()
			}
		case rulePkg + ".AllowedKeys":
			if keys, ok := texts(e); ok && rules.allowedKeys == nil {
				rules.allowedKeys = keys
			} else {
				extra()
			}
		case rulePkg + ".URLSchemes":
			rules.format = "uri"
			extra()
		case rulePkg + ".UUIDVersion":
			rules.format = "uuid"
			extra()
		case rulePkg + ".Each":
			if rules.each == nil {
				rules.each = &fieldRules{}
			}
			for _, inner := range e.Args {
				g.readRule(info, inner, rules.each, false)
			}
			// Distinct is written on the items, and says of the list that
			// no two are the same.
			rules.distinct = rules.distinct || rules.each.distinct
		case rulePkg + ".When":
			for _, inner := range e.Args[1:] {
				g.readRule(info, inner, rules, true)
			}
		case rulePkg + ".Message":
			g.readRule(info, arg(0), rules, false)
		default:
			extra()
		}

	default:
		extra()
	}
}

// identOf returns the identifier that names what expr refers to: expr
// itself, or the selected name of pkg.Name and value.Field. It returns nil
// for any other expression, which types.Info.ObjectOf reads as no object.
func identOf(expr ast.Expr) *ast.Ident {
	switch e := expr.(type) {
	case *ast.Ident:
		return e
	case *ast.SelectorExpr:
		return e.Sel
	}

	return nil
}

// ruleKey names the function that a rule's call calls, as funcKey does,
// such as "go.laravel.com/validation/rule.When". It returns "" for a call
// of a function value or a conversion.
func ruleKey(info *types.Info, call *ast.CallExpr) string {
	if fn := callee(info, call); fn != nil {
		return funcKey(fn)
	}

	return ""
}

// ruleName names a rule that JSON Schema can't express as Laravel writes
// rules, such as "unique:Post,slug" or "starts_with:a,b". A rule of the
// application's own is named by its type or function, such as
// "rules.Slug".
func (g *generator) ruleName(info *types.Info, expr ast.Expr) string {
	expr = ast.Unparen(expr)

	switch e := expr.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		return g.symbolName(info.ObjectOf(identOf(e)))

	case *ast.CompositeLit:
		if named, ok := types.Unalias(info.TypeOf(e)).(*types.Named); ok {
			return g.symbolName(named.Obj())
		}

	case *ast.CallExpr:
		// The rule that methods are chained onto names the chain.
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && info.Selections[sel] != nil {
			return g.ruleName(info, sel.X)
		}
		fn := callee(info, e)
		if fn == nil {
			// A conversion, such as rule.Func(check) or rules.Lowercase(true).
			if isNamed(info.TypeOf(e), rulePkg, "Func") {
				return "custom"
			}
			if named, ok := types.Unalias(info.TypeOf(e)).(*types.Named); ok {
				return g.symbolName(named.Obj())
			}

			break
		}

		name := g.symbolName(fn)
		switch funcKey(fn) {
		case modelPkg + ".Unique", modelPkg + ".Exists":
			name = strings.ToLower(fn.Name())
			if id := calleeIdent(e); id != nil {
				if instance, ok := info.Instances[id]; ok && instance.TypeArgs.Len() > 0 {
					return joinRule(name, append([]string{typeName(instance.TypeArgs.At(0))}, g.ruleArgs(info, e)...))
				}
			}
		}

		return joinRule(name, g.ruleArgs(info, e))
	}

	return "custom"
}

// joinRule writes a rule as Laravel does, "name:first,second", or the name
// alone for a rule without arguments. An argument that holds a comma isn't
// escaped, as Laravel's own form has no way to.
func joinRule(name string, args []string) string {
	if len(args) == 0 {
		return name
	}

	return name + ":" + strings.Join(args, ",")
}

// symbolName names a rule's variable, type, or function: Laravel's own in
// Laravel's spelling, and the application's with its package.
func (g *generator) symbolName(obj types.Object) string {
	if obj == nil {
		return "custom"
	}
	if obj.Pkg() == nil {
		return obj.Name()
	}
	if strings.HasPrefix(obj.Pkg().Path(), "go.laravel.com") {
		return snake(obj.Name())
	}

	return obj.Pkg().Name() + "." + obj.Name()
}

// ruleArgs writes a rule's arguments: a constant as its value, another
// field by its JSON name, and anything else as it is written in the
// source.
func (g *generator) ruleArgs(info *types.Info, call *ast.CallExpr) []string {
	var args []string
	for _, arg := range call.Args {
		if value, ok := constValue(info.Types[arg].Value); ok {
			args = append(args, fmt.Sprint(value))
			continue
		}
		if v := fieldOf(info, arg); v != nil {
			args = append(args, g.jsonName(info, arg, v))
			continue
		}
		if _, isFunc := ast.Unparen(arg).(*ast.FuncLit); isFunc {
			continue
		}
		args = append(args, types.ExprString(arg))
	}

	return args
}

// jsonName returns the JSON name of the field v that &form.Field names,
// or the field's own name when expr isn't of that shape.
func (g *generator) jsonName(info *types.Info, expr ast.Expr, v *types.Var) string {
	unary, ok := ast.Unparen(expr).(*ast.UnaryExpr)
	if !ok {
		return v.Name()
	}
	sel, ok := ast.Unparen(unary.X).(*ast.SelectorExpr)
	if !ok || info.TypeOf(sel.X) == nil {
		return v.Name()
	}
	owner, _ := strip(info.TypeOf(sel.X))
	if st, ok := owner.Underlying().(*types.Struct); ok {
		for _, field := range g.fields(st, request) {
			if field.v == v {
				return field.name
			}
		}
	}

	return v.Name()
}

// untrimmed are the fields that TrimStrings leaves as they are sent.
var untrimmed = []string{"password", "password_confirmation", "current_password"}

// constrain returns schema with a field's rules applied, as far as JSON
// Schema can say them. The rest are listed under x-rules.
func (g *generator) constrain(schema *spec.Schema, t types.Type, rules *fieldRules, name string) *spec.Schema {
	if component := g.enumOf(schema, rules); component != nil {
		schema = component
	}
	out := *schema
	if schema.Ref != "" {
		// A reference can't hold keywords of its own in every tool, so the
		// rules sit beside it.
		out = spec.Schema{AllOf: []*spec.Schema{schema}}
		if component := g.deref(schema); rules.enum != nil && component.Enum != nil {
			if sameValues(rules.enum, component.Enum) {
				// In lists every value of the enum, as the component does.
				narrowed := *rules
				narrowed.enum = nil
				rules = &narrowed
			} else {
				// In lists the values of an enum that the field takes, so
				// the field's schema is those values rather than the whole
				// enum.
				out = spec.Schema{Type: component.Type}
			}
		}
	}
	plain := func() bool {
		return schema.Ref != "" && len(out.AllOf) == 1 && out.Enum == nil && out.Not == nil && out.XRules == nil && out.Items == nil
	}

	count := func(n *float64) *int {
		if n == nil {
			return nil
		}

		return new(int(*n))
	}

	// Some rules have a keyword only for fields of some types. On the
	// others they are listed by name.
	var unsaid []string
	if rules.accepted != nil {
		accepted := *rules.accepted
		switch k := kind(t); {
		case rules.enum != nil:
			unsaid = append(unsaid, acceptance(accepted))
		case k == kindBool:
			out.Enum = []any{accepted}
		case k == kindString && accepted:
			out.Enum = []any{"yes", "on", "1", "true"}
		case k == kindString:
			out.Enum = []any{"no", "off", "0", "false"}
		default:
			unsaid = append(unsaid, acceptance(accepted))
		}
	}
	if kind(t) != kindString {
		for _, one := range rules.text {
			unsaid = append(unsaid, one.name)
		}
	}
	keyed := false
	if inner, _ := strip(t); kind(t) == kindObject {
		_, keyed = inner.Underlying().(*types.Map)
	}
	if !keyed {
		if rules.requiredKeys != nil {
			unsaid = append(unsaid, joinRule("required_keys", rules.requiredKeys))
		}
		if rules.allowedKeys != nil {
			unsaid = append(unsaid, joinRule("allowed_keys", rules.allowedKeys))
		}
	}

	switch kind(t) {
	case kindString:
		g.constrainString(&out, rules, name)
	case kindNumber:
		// A limit can't widen what the field's type holds.
		if rules.min != nil && (out.Minimum == nil || *rules.min > *out.Minimum) {
			out.Minimum = rules.min
		}
		if rules.max != nil && (out.Maximum == nil || *rules.max < *out.Maximum) {
			out.Maximum = rules.max
		}
		out.MultipleOf = rules.multipleOf
	case kindArray:
		out.MinItems, out.MaxItems = count(rules.min), count(rules.max)
		if (rules.required || rules.filled) && out.MinItems == nil {
			out.MinItems = new(1)
		}
		out.UniqueItems = rules.distinct
		if rules.each != nil && out.Items != nil {
			inner, _ := strip(t)
			var elem types.Type
			switch u := inner.Underlying().(type) {
			case *types.Slice:
				elem = u.Elem()
			case *types.Array:
				elem = u.Elem()
			}
			if elem != nil {
				out.Items = g.constrain(out.Items, elem, rules.each, name)
			}
		}
	case kindObject:
		out.MinProperties, out.MaxProperties = count(rules.min), count(rules.max)
		if keyed {
			if rules.filled && out.MinProperties == nil {
				out.MinProperties = new(1)
			}
			out.Required = append(out.Required, rules.requiredKeys...)
			if rules.allowedKeys != nil {
				names := make([]any, len(rules.allowedKeys))
				for i, key := range rules.allowedKeys {
					names[i] = key
				}
				out.PropertyNames = &spec.Schema{Enum: names}
			}
		}
		if m, ok := t.Underlying().(*types.Map); ok && rules.each != nil && out.AdditionalProperties != nil {
			out.AdditionalProperties = g.constrain(out.AdditionalProperties, m.Elem(), rules.each, name)
		}
	case kindUpload:
		// An upload's size is measured in kilobytes, which a schema of the
		// request's text can't say.
		if rules.min != nil {
			out.XRules = append(out.XRules, fmt.Sprintf("min:%g", *rules.min))
		}
		if rules.max != nil {
			out.XRules = append(out.XRules, fmt.Sprintf("max:%g", *rules.max))
		}
	}

	if rules.enum != nil {
		out.Enum = rules.enum
		out.XEnumVarNames = nil
		if component := g.deref(schema); component.XEnumVarNames != nil {
			// The values keep the names that the enum gives them.
			for _, value := range rules.enum {
				if i := slices.Index(component.Enum, value); i >= 0 {
					out.XEnumVarNames = append(out.XEnumVarNames, component.XEnumVarNames[i])
				}
			}
			if len(out.XEnumVarNames) != len(rules.enum) {
				out.XEnumVarNames = nil
			}
		}
	}
	if rules.not != nil {
		out.Not = &spec.Schema{Enum: rules.not}
	}
	out.XRules = append(out.XRules, unsaid...)
	out.XRules = append(out.XRules, rules.extra...)

	if plain() {
		return schema
	}

	return &out
}

// constrainString applies the rules of a string field.
func (g *generator) constrainString(out *spec.Schema, rules *fieldRules, name string) {
	if rules.format != "" {
		out.Format = rules.format
	}
	for _, one := range rules.text {
		switch {
		case one.encoding != "":
			out.ContentEncoding = one.encoding
		case one.format == "":
			// A pattern, which is written with the lengths below.
		case out.Format == "" || out.Format == one.format:
			out.Format = one.format
		default:
			out.XRules = append(out.XRules, one.name)
		}
	}

	if rules.enum != nil || out.Enum != nil {
		// The values say how long the text is.
		return
	}
	filled := rules.required || rules.filled

	lo, hi := 0, -1
	if rules.min != nil {
		lo = int(*rules.min)
	}
	if rules.max != nil {
		hi = int(*rules.max)
	}
	if filled {
		lo = max(lo, 1)
	}

	// A field has one pattern. Its own comes first, and then a named
	// rule's: the named rules after that are listed.
	patterns := slices.Clone(rules.patterns)
	for _, one := range rules.text {
		switch {
		case one.pattern == "":
		case len(patterns) == 0:
			patterns = append(patterns, one.pattern)
		default:
			out.XRules = append(out.XRules, one.name)
		}
	}
	switch {
	// Beside a pattern of the field's own, the limits are plain lengths,
	// since client generators such as orval can't combine two patterns.
	// They are exact for a pattern that rejects surrounding whitespace, as
	// a slug's does, and otherwise stricter than Laravel only for text
	// padded past the limit.
	case g.cfg.ExactLengths || slices.Contains(untrimmed, name) || len(patterns) > 0:
		if lo > 0 {
			out.MinLength = new(lo)
		}
		if hi >= 0 {
			out.MaxLength = new(hi)
		}
	default:
		// Laravel trims the text and then measures it, and reads a blank
		// field as one that wasn't sent. minLength alone can't reject
		// what Laravel accepts when the field is required, but maxLength
		// could: " ab " is within Max(2). So the limit is written as a
		// pattern that measures the text between the surrounding spaces.
		if filled && lo > 0 {
			out.MinLength = new(lo)
		}
		if hi >= 0 || lo >= 2 {
			if pattern, ok := trimmedLength(lo, hi, !filled); ok {
				patterns = append([]string{pattern}, patterns...)
			} else {
				out.XRules = append(out.XRules, lengthRule(lo, hi))
			}
			out.Description = strings.Join(nonEmpty([]string{out.Description, lengthSentence(lo, hi)}), "\n\n")
		}
	}

	switch len(patterns) {
	case 0:
	case 1:
		out.Pattern = patterns[0]
	default:
		for _, pattern := range patterns {
			out.AllOf = append(out.AllOf, &spec.Schema{Pattern: pattern})
		}
	}
}

// acceptance names the rule that a field be accepted or declined.
func acceptance(accepted bool) string {
	if accepted {
		return "accepted"
	}

	return "declined"
}

// typeArgument returns the named type that a generic rule is called with,
// as models.Plan is for rule.In(models.PlanFree, models.PlanPro), or nil
// when it is called with a plain type such as string.
func typeArgument(info *types.Info, call *ast.CallExpr) *types.Named {
	fun := ast.Unparen(call.Fun)
	if index, ok := fun.(*ast.IndexExpr); ok {
		// The type is written out, as in rule.In[models.Plan](...).
		fun = index.X
	}
	id := identOf(fun)
	if id == nil {
		return nil
	}
	instance, ok := info.Instances[id]
	if !ok || instance.TypeArgs.Len() != 1 {
		return nil
	}
	named, _ := types.Unalias(instance.TypeArgs.At(0)).(*types.Named)

	return named
}

// enumOf returns a reference to the enum that a field's In rule lists in
// full, for a field of a plain type: a string checked with
// In(PlanFree, PlanPro, PlanEnterprise) takes a Plan, so it is documented
// as one, and a client has one type for the value where it would have had
// two that it can't pass for each other. It is nil for a field that is
// documented as its own type says.
//
// The rule's values have to be of the enum's type. Values that are only
// equal to a type's, such as In("free", "pro", "enterprise"), may be
// another list altogether, which is free to change apart from the type.
func (g *generator) enumOf(schema *spec.Schema, rules *fieldRules) *spec.Schema {
	if rules.enumOf == nil || rules.enum == nil || schema.Ref != "" {
		return nil
	}
	var all []any
	for _, c := range g.constants(rules.enumOf) {
		if value, ok := constValue(c.Val()); ok && !slices.Contains(all, value) {
			all = append(all, value)
		}
	}
	// A part of the type's values is a list of the field's own.
	if !sameValues(rules.enum, all) {
		return nil
	}

	ref := g.schema(rules.enumOf, request, token.NoPos)
	if component := g.deref(ref); ref.Ref == "" || component.Type != schema.Type || !sameValues(rules.enum, component.Enum) {
		return nil
	}

	return ref
}

// sameValues reports whether two lists hold the same values, in any order,
// each as many times. Values are compared as sameJSON compares them, by the
// JSON the document will hold, so the integer 1 is the float 1.0 and the
// decoded JSON number 1.
func sameValues(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[string]int, len(a))
	for _, value := range a {
		encoded, _ := json.Marshal(value)
		counts[string(encoded)]++
	}
	for _, value := range b {
		encoded, _ := json.Marshal(value)
		if counts[string(encoded)] == 0 {
			return false
		}
		counts[string(encoded)]--
	}

	return true
}

// report warns about the rules of a field that couldn't be read, the first
// time the field is documented.
func (g *generator) report(rules *fieldRules) {
	for rules != nil {
		for _, one := range rules.unread {
			g.warn(one.pos, one.message)
		}
		rules.unread = nil
		rules = rules.each
	}
}
