package generator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// A union is what //openapi:type declares: the types that an open value
// holds, or the values that a string or number takes.
type union struct {
	// d is the directive, for a problem with the union to quote.
	d *directive
	// property is the sibling property whose value says which member the
	// value is, as subject_type does for subject.
	property string
	// members are the alternatives, in the order written and without nil.
	// There is at least one, and they are all types or all values.
	members []member
	// null is whether nil is a member.
	null bool
	// literal is whether the members are values and not types.
	literal bool
}

// A member is one alternative of a union: a type or a value, never both.
type member struct {
	// tag is the value of property that goes with the member. It is ""
	// in a union that names no property.
	tag string
	// t is the Go type the member names. It is nil for a value.
	t types.Type
	// value is the value of a member written as a string, number, or
	// boolean literal. It is nil for a type.
	value any
	// text is the member as the directive writes it, without its tag, for
	// a warning to quote.
	text string
}

var (
	// unionProperty matches a union that starts with the property that
	// discriminates it, as "subject_type: task=TaskSubject | ..." does,
	// and captures the property and the members.
	unionProperty = regexp.MustCompile(`^([A-Za-z_][\w.-]*):\s+(.*)$`)
	// memberTag matches a member written with the value of the property
	// that goes with it, task=TaskSubject, and captures the two.
	memberTag = regexp.MustCompile(`^([\w.-]+)\s*=\s*(.+)$`)
)

// union reads //openapi:type [property:] [tag=]member | member | nil.
func (g *generator) union(d *directive) (*union, bool) {
	fail := func(format string, args ...any) (*union, bool) {
		g.diagnose(d.pos, fmt.Sprintf("%s: %s", d, fmt.Sprintf(format, args...)))
		return nil, false
	}

	u := &union{d: d}
	args := d.args
	if m := unionProperty.FindStringSubmatch(args); m != nil {
		u.property, args = m[1], m[2]
	}

	typeParts, valueParts := 0, 0
	for _, part := range splitMembers(args) {
		if part == "" {
			return fail("a member is missing between two |")
		}
		if part == "nil" {
			u.null = true
			continue
		}

		one := member{text: part}
		if m := memberTag.FindStringSubmatch(part); m != nil && !strings.HasPrefix(part, `"`) && !strings.HasPrefix(part, "`") {
			one.tag, one.text = m[1], m[2]
		}
		if value, ok := literalValue(one.text); ok {
			one.value = value
			valueParts++
		} else {
			t, err := g.resolveType(d, one.text)
			if err != nil {
				return fail("it %s", err)
			}
			one.t = t
			typeParts++
		}
		u.members = append(u.members, one)
	}

	switch {
	case len(u.members) == 0:
		return fail("it names no type or value")
	case typeParts > 0 && valueParts > 0:
		return fail("it mixes types and values: list the types a value holds, or the values a field takes")
	}
	u.literal = valueParts > 0

	for _, one := range u.members {
		switch {
		case u.property == "" && one.tag != "":
			return fail("%s=%s gives a value of a property that isn't named: start with the property, as in subject_type: task=TaskSubject | ...", one.tag, one.text)
		case u.property != "" && (one.tag == "" || u.literal):
			return fail("with %s: every type needs the value of %s that goes with it, as in task=TaskSubject", u.property, u.property)
		}
	}

	return u, true
}

// splitMembers splits a union at the bars outside its strings and
// brackets. In a "..." string a backslash keeps the character after it in
// the string, as Go reads one, and a `...` string has no escapes.
func splitMembers(args string) []string {
	var out []string
	quote, escaped, depth, start := rune(0), false, 0, 0
	for i, r := range args {
		switch {
		case escaped:
			escaped = false
		case quote == '"' && r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '`':
			quote = r
		case r == '[' || r == '(' || r == '{':
			depth++
		case r == ']' || r == ')' || r == '}':
			depth--
		case r == '|' && depth == 0:
			out = append(out, strings.TrimSpace(args[start:i]))
			start = i + 1
		}
	}

	return append(out, strings.TrimSpace(args[start:]))
}

// literalValue returns the value of a Go string, number, or boolean
// literal.
func literalValue(text string) (any, bool) {
	expr, err := parser.ParseExpr(text)
	if err != nil {
		return nil, false
	}
	negative := false
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.SUB {
		expr, negative = unary.X, true
	}

	switch e := expr.(type) {
	case *ast.Ident:
		if !negative && (e.Name == "true" || e.Name == "false") {
			return e.Name == "true", true
		}
	case *ast.BasicLit:
		switch e.Kind {
		case token.STRING:
			value, err := strconv.Unquote(e.Value)

			return value, err == nil && !negative
		case token.INT:
			n, err := strconv.ParseInt(e.Value, 0, 64)
			if negative {
				n = -n
			}

			return n, err == nil
		case token.FLOAT:
			n, err := strconv.ParseFloat(e.Value, 64)
			if negative {
				n = -n
			}

			return n, err == nil
		}
	}

	return nil, false
}

// opaque reports whether the JSON of a value of type t can't be read from
// the type: an interface, a map of any, or a type that writes its own
// JSON. These are the types a directive may describe.
func (g *generator) opaque(t types.Type, m mode) bool {
	t = types.Unalias(t)
	if types.IsInterface(t) {
		return true
	}
	if named, ok := t.(*types.Named); ok {
		if _, known := wellKnown(named); known || g.isPaginator(named) || isNamed(named, dbPkg, "JSON") {
			return false
		}
		method := "MarshalJSON"
		if m.read() {
			method = "UnmarshalJSON"
		}
		if hasMethod(t, method) || hasMethod(t, method+"To") || hasMethod(t, method+"From") {
			return true
		}
	}
	if mapped, ok := t.Underlying().(*types.Map); ok {
		return types.IsInterface(mapped.Elem())
	}

	return false
}

// isPaginator reports whether named is one of Laravel's paginators. It
// goes by the package alone: every named type that
// go.laravel.com/pagination declares is taken for one.
func (g *generator) isPaginator(named *types.Named) bool {
	return named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == paginationPkg
}

// hasBoth reports a field or a type, named what, that has both
// //openapi:freeform and the //openapi:type typed, of which neither is
// applied.
func (g *generator) hasBoth(typed *directive, what string) {
	g.diagnose(typed.pos, fmt.Sprintf("%s has both //openapi:freeform and //openapi:type, which can't both be so: neither is applied", what))
}

// intended returns the schema that a field's or type's directives give an
// open type, in place of the open schema and its warning. ok is false when
// no directive applies, and the type is documented as usual.
func (g *generator) intended(list []*directive, t types.Type, m mode, what string) (schema *spec.Schema, ok bool) {
	freeform, typed := first(list, "freeform"), first(list, "type")
	open := g.opaque(t, m)

	switch {
	case freeform != nil && typed != nil:
		g.hasBoth(typed, what)
		return nil, false
	case freeform != nil && !open:
		g.diagnose(freeform.pos, fmt.Sprintf("//openapi:freeform restates what the code shows: %s is %s, whose JSON the generator reads. Remove it", what, typeName(t)))
		return nil, false
	case freeform != nil:
		if _, isMap := t.Underlying().(*types.Map); isMap {
			return &spec.Schema{Type: "object", AdditionalProperties: &spec.Schema{}}, true
		}

		return &spec.Schema{}, true
	case typed == nil:
		return nil, false
	}

	u, valid := g.union(typed)
	switch {
	case !valid:
		return nil, false
	case u.literal:
		if !open {
			// The values narrow a string or a number, once its own schema
			// is known.
			return nil, false
		}

		return g.values(u, nil), true
	case !open:
		g.diagnose(typed.pos, fmt.Sprintf("%s contradicts the code: %s is %s, whose JSON the generator reads. The code's type is kept", typed, what, typeName(t)))
		return nil, false
	case u.property != "":
		// The sibling property chooses the type, which the struct's own
		// schema says: see generator.discriminate.
		return &spec.Schema{}, true
	}

	return g.oneOf(u, m), true
}

// values returns the schema of a union of values: an enum.
func (g *generator) values(u *union, base *spec.Schema) *spec.Schema {
	schema := &spec.Schema{}
	if base != nil {
		copied := *base
		schema = &copied
	}
	for _, one := range u.members {
		schema.Enum = append(schema.Enum, one.value)
	}
	if schema.Type == nil {
		schema.Type = jsonKind(u.members[0].value)
		for _, one := range u.members {
			if jsonKind(one.value) != schema.Type {
				schema.Type = nil
			}
		}
	}
	if u.null {
		return spec.Nullable(schema)
	}

	return schema
}

// oneOf returns the schema of a union of types. One schema matching is
// what oneOf asks, so when a value of one member could pass for another,
// the union is written as anyOf and reported.
func (g *generator) oneOf(u *union, m mode) *spec.Schema {
	cuts := g.cuts
	var schemas []*spec.Schema
	for _, one := range u.members {
		schemas = append(schemas, g.schema(one.t, m, u.d.pos))
	}
	if len(schemas) == 1 {
		if u.null {
			return spec.Nullable(schemas[0])
		}

		return schemas[0]
	}
	if g.cuts != cuts {
		// A member came round to a type that is being built, which is
		// reported, and accepts any value there: more than one schema
		// can match.
		if u.null {
			schemas = append(schemas, &spec.Schema{Type: "null"})
		}

		return &spec.Schema{AnyOf: schemas}
	}

	overlap := ""
	for i, a := range schemas {
		for j, b := range schemas {
			if i != j && overlap == "" && g.passesFor(b, a) {
				overlap = fmt.Sprintf("%s has every property %s must have", lowerFirst(indefinite(u.members[j].text)), lowerFirst(indefinite(u.members[i].text)))
			}
		}
	}
	if u.null {
		schemas = append(schemas, &spec.Schema{Type: "null"})
	}
	if overlap != "" {
		g.diagnose(u.d.pos, fmt.Sprintf("%s: %s, so a value can match both: the union is written as anyOf. Name the property that tells them apart, as in kind: a=A | b=B", u.d, overlap))

		return &spec.Schema{AnyOf: schemas}
	}

	return &spec.Schema{OneOf: schemas}
}

// passesFor reports whether a value of schema a could match schema b too:
// both are objects, and a has every property that b requires.
func (g *generator) passesFor(a, b *spec.Schema) bool {
	a, b = g.deref(a), g.deref(b)
	if a.Type != "object" || b.Type != "object" {
		return sameJSON(a, b)
	}
	for _, name := range b.Required {
		if _, ok := a.Properties.Get(name); !ok {
			return false
		}
	}

	return true
}

// alternatives returns the schema of a body that is one of schemas, for a
// status that the handler answers with more than one shape. oneOf fails a
// value that matches two schemas, so it is written only when none can:
// otherwise anyOf, which is true of every response.
func (g *generator) alternatives(schemas []*spec.Schema) *spec.Schema {
	for i, a := range schemas {
		for _, b := range schemas[i+1:] {
			if !g.disjoint(a, b) {
				return &spec.Schema{AnyOf: schemas}
			}
		}
	}

	return &spec.Schema{OneOf: schemas}
}

// disjoint reports whether no value that the application writes could
// match both a and b, which is what oneOf asks of its schemas. It is true
// only where that is sure: the two are of different JSON types, or list
// different values, or are objects that each require a property the other
// never has, or that both require a property which is disjoint in turn.
// Anything else might overlap: two lists, since an empty one is both; a
// map of any keys; a schema that accepts any value or is itself a union.
func (g *generator) disjoint(a, b *spec.Schema) bool {
	return g.disjointAmong(a, b, map[[2]*spec.Schema]bool{})
}

// disjointAmong is disjoint for two schemas that are reached through the
// pairs in compared. A struct can require a property of its own type, so
// a pair can come round again: its answer then depends on itself, which
// isn't sure, so the two might overlap.
func (g *generator) disjointAmong(a, b *spec.Schema, compared map[[2]*spec.Schema]bool) bool {
	a, b = g.deref(a), g.deref(b)
	if compared[[2]*spec.Schema{a, b}] {
		return false
	}
	compared[[2]*spec.Schema{a, b}] = true
	typesA, typesB := jsonTypes(a), jsonTypes(b)
	if typesA == nil || typesB == nil {
		return false
	}
	shared := slices.ContainsFunc(typesA, func(t string) bool {
		return slices.Contains(typesB, t) || t == "integer" && slices.Contains(typesB, "number") || t == "number" && slices.Contains(typesB, "integer")
	})
	if !shared {
		return true
	}
	if valuesA, valuesB := allowed(a), allowed(b); valuesA != nil && valuesB != nil {
		return !slices.ContainsFunc(valuesA, func(value any) bool { return slices.Contains(valuesB, value) })
	}
	if a.Type != "object" || b.Type != "object" {
		return false
	}

	// A struct writes only the properties it declares, so one that lacks a
	// property the other requires never passes for it.
	closed := func(s *spec.Schema) bool { return s.Properties.Len() > 0 && s.AdditionalProperties == nil }
	if closed(a) && closed(b) && !g.passesFor(a, b) && !g.passesFor(b, a) {
		return true
	}
	for _, name := range a.Required {
		if !slices.Contains(b.Required, name) {
			continue
		}
		inA, _ := a.Properties.Get(name)
		inB, _ := b.Properties.Get(name)
		if inA != nil && inB != nil && g.disjointAmong(inA, inB, compared) {
			return true
		}
	}

	return false
}

// jsonTypes returns the JSON types that a schema says its values are of,
// or nil when it doesn't say or says it through other schemas.
func jsonTypes(schema *spec.Schema) []string {
	if schema.Ref != "" || schema.AllOf != nil || schema.AnyOf != nil || schema.OneOf != nil {
		return nil
	}

	switch t := schema.Type.(type) {
	case string:
		return []string{t}
	case []string:
		return t
	}

	return nil
}

// allowed returns the values that a schema lists as the only ones it
// takes, or nil when it takes others.
func allowed(schema *spec.Schema) []any {
	if schema.Const != nil {
		return []any{schema.Const}
	}

	return schema.Enum
}

// deref returns the component that a reference names, or the schema.
func (g *generator) deref(schema *spec.Schema) *spec.Schema {
	if name, ok := strings.CutPrefix(schema.Ref, "#/components/schemas/"); ok {
		if component, found := g.schemas.Get(name); found {
			return component
		}
	}

	return schema
}

// narrow applies a union of values to a field whose schema is known: the
// values become its enum, or its items' enum for a list. The code is kept
// where it already says which values the field takes.
func (g *generator) narrow(schema *spec.Schema, t types.Type, rule *fieldRules, u *union, what string) *spec.Schema {
	target, enum := schema, []any(nil)
	if rule != nil {
		enum = rule.enum
	}
	list := kind(t) == kindArray
	if list {
		if schema.Items == nil {
			return schema
		}
		target, enum = schema.Items, nil
		if rule != nil && rule.each != nil {
			enum = rule.each.enum
		}
		inner, _ := strip(t)
		if slice, ok := inner.Underlying().(*types.Slice); ok {
			t = slice.Elem()
		}
	}

	want := map[typeKind]string{kindString: "string", kindNumber: "number"}[kind(t)]
	var values []any
	for _, one := range u.members {
		got := jsonKind(one.value)
		if got == "integer" {
			got = "number"
		}
		if want == "" || got != want {
			g.diagnose(u.d.pos, fmt.Sprintf("%s contradicts the code: %s is %s, which can't be %s. The code's type is kept", u.d, what, typeName(t), one.text))
			return schema
		}
		values = append(values, one.value)
	}

	component := g.deref(target)
	switch {
	case enum != nil && sameValues(enum, values), enum == nil && component.Enum != nil && sameValues(component.Enum, values):
		g.diagnose(u.d.pos, fmt.Sprintf("%s restates what the code shows: remove it", u.d))
		return schema
	case enum != nil:
		g.diagnose(u.d.pos, fmt.Sprintf("%s contradicts the code: the rules of %s take %s. The rules' values are kept", u.d, what, listValues(enum)))
		return schema
	case component.Enum != nil && !subset(values, component.Enum):
		g.diagnose(u.d.pos, fmt.Sprintf("%s contradicts the code: %s is one of %s. The code's values are kept", u.d, what, listValues(component.Enum)))
		return schema
	}

	narrowed := *target
	if target.Ref != "" {
		narrowed = spec.Schema{Type: component.Type}
	}
	narrowed.Enum = values
	// The values say how long the text is.
	narrowed.Pattern, narrowed.MinLength, narrowed.MaxLength = "", nil, nil
	if !list {
		narrowed.Description = schema.Description
		return &narrowed
	}
	copied := *schema
	copied.Items = &narrowed

	return &copied
}

// subset reports whether each of values is among of. Values are compared
// as sameJSON compares them, so the integer 1 is the float 1.0, which
// matters when one side was decoded from a directive's JSON and the other
// read from a Go constant. An empty values is a subset of anything.
func subset(values, of []any) bool {
	for _, value := range values {
		if !slices.ContainsFunc(of, func(other any) bool { return sameJSON(value, other) }) {
			return false
		}
	}

	return true
}

// sameJSON reports whether two values encode to the same JSON, which is
// how the document will hold them. Two schemas are the same when they say
// the same: two references to one component are, while a reference and
// the component it names are not. The callers pass constants and decoded
// JSON, which always encode: two values that don't would compare equal.
func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)

	return bytes.Equal(x, y)
}

// listValues writes values as JSON separated by commas, for a warning to
// list: "draft", "published", 3.
func listValues(values []any) string {
	parts := make([]string, len(values))
	for i, value := range values {
		encoded, _ := json.Marshal(value)
		parts[i] = string(encoded)
	}

	return strings.Join(parts, ", ")
}

// jsonKind names the JSON type of a decoded value.
func jsonKind(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case int64:
		return "integer"
	case float64:
		return "number"
	case json.Number:
		if _, err := value.Int64(); err == nil {
			return "integer"
		}

		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}

	return ""
}

// discriminate writes a struct's schema so that one property's value says
// which type another holds, as an activity's subject_type does for its
// subject. The two are siblings, so the choice is the struct's to state:
// it is oneOf a case for each value, with a discriminator that maps each
// value to its case, and nothing else.
//
// A case is the whole struct for one value: allOf the properties that
// every case has, which are a component of their own, and an object that
// fixes the property's value and gives the type that goes with it. The
// struct keeps no properties beside its oneOf. That is as valid, and it is
// what client generators don't agree on: openapi-generator's Dart writes
// code that doesn't compile, and openapi-python-client, Kiota and Swift
// take the value to be one of the cases and nothing more, so the
// properties beside them are lost.
func (g *generator) discriminate(schema *spec.Schema, parent string, fields []field, m mode) {
	// own are the two properties that each case states for itself.
	var own []string
	var cases []*spec.Schema
	for _, f := range fields {
		typed := first(g.directives[f.v.Pos()], "type")
		inner, _ := strip(f.v.Type())
		if typed == nil || first(g.directives[f.v.Pos()], "freeform") != nil || !g.opaque(inner, m) {
			continue
		}
		u, ok := g.union(typed)
		if !ok || u.property == "" {
			continue
		}

		leaveOpen := func(format string, args ...any) {
			g.diagnose(typed.pos, fmt.Sprintf("%s: %s: %s accepts any value", typed, fmt.Sprintf(format, args...), f.name))
		}
		sibling, found := schema.Properties.Get(u.property)
		switch {
		case parent == "":
			leaveOpen("only a named struct can say which type a sibling property chooses")
			continue
		case !found:
			leaveOpen("the struct has no property %s", u.property)
			continue
		case g.deref(sibling).Type != "string":
			leaveOpen("%s isn't a string", u.property)
			continue
		case schema.Discriminator != nil:
			leaveOpen("%s already chooses the type of another property, and a struct has one discriminator", schema.Discriminator.PropertyName)
			continue
		}
		if known := g.deref(sibling).Enum; known != nil {
			var values []any
			for _, one := range u.members {
				values = append(values, one.tag)
			}
			if !sameValues(known, values) {
				leaveOpen("%s is one of %s, which aren't the values given", u.property, listValues(known))
				continue
			}
		}

		members := slices.Clone(u.members)
		slices.SortFunc(members, func(a, b member) int { return strings.Compare(a.tag, b.tag) })
		schema.Discriminator = &spec.Discriminator{PropertyName: u.property, Mapping: spec.NewMap[string]()}
		own = []string{u.property, f.name}
		// What the struct says of the field, such as its description: the
		// field's schema is otherwise empty, as its type is the case's to
		// give.
		said, _ := schema.Properties.Get(f.name)
		for _, one := range members {
			payload := g.schema(one.t, m, typed.pos)
			if u.null {
				payload = spec.Nullable(payload)
			}
			payload = withProse(payload, said)
			chooser := withProse(&spec.Schema{Type: "string", Const: one.tag}, sibling)

			branch := &spec.Schema{Type: "object", Properties: spec.NewMap[*spec.Schema](), Required: []string{u.property}}
			branch.Properties.Set(u.property, chooser)
			branch.Properties.Set(f.name, payload)
			if slices.Contains(schema.Required, f.name) {
				branch.Required = append(branch.Required, f.name)
			}
			branch.Description = fmt.Sprintf("%s when its %s is %q.", indefinite(parent), u.property, one.tag)

			name := g.caseName(parent + exportedName(f.name) + exportedName(one.tag))
			g.schemas.Set(name, branch)
			cases = append(cases, branch)
			schema.OneOf = append(schema.OneOf, spec.Ref(name))
			schema.Discriminator.Mapping.Set(one.tag, "#/components/schemas/"+name)
		}
	}
	if schema.Discriminator == nil {
		return
	}

	// The properties that every case has are a component, so each case
	// refers to them and none repeats them.
	shared := &spec.Schema{
		Type:        "object",
		Description: fmt.Sprintf("What every %s has, whichever its %s is.", parent, schema.Discriminator.PropertyName),
		Properties:  spec.NewMap[*spec.Schema](),
	}
	for _, name := range schema.Properties.Keys() {
		if !slices.Contains(own, name) {
			property, _ := schema.Properties.Get(name)
			shared.Properties.Set(name, property)
		}
	}
	for _, name := range schema.Required {
		if !slices.Contains(own, name) {
			shared.Required = append(shared.Required, name)
		}
	}
	if shared.Properties.Len() > 0 {
		// The name is reserved as a case's is, so it is never one that a
		// type of the application has, and no type takes it later.
		base := g.caseName(parent + "Base")
		g.schemas.Set(base, shared)
		for _, branch := range cases {
			*branch = spec.Schema{Description: branch.Description, AllOf: []*spec.Schema{spec.Ref(base), {
				Type: "object", Properties: branch.Properties, Required: branch.Required,
			}}}
		}
	}
	*schema = spec.Schema{OneOf: schema.OneOf, Discriminator: schema.Discriminator}
}

// withProse returns schema with what from says about a property in words:
// its description, its examples, and that it is deprecated.
func withProse(schema, from *spec.Schema) *spec.Schema {
	if from == nil || from.Description == "" && from.Examples == nil && !from.Deprecated {
		return schema
	}
	out := *schema
	if from.Description != "" {
		out.Description = from.Description
	}
	if from.Examples != nil {
		out.Examples = from.Examples
	}
	out.Deprecated = out.Deprecated || from.Deprecated

	return &out
}

// lowerFirst returns text with its first byte in lower case, for the
// middle of a sentence. text is expected to start with an ASCII letter;
// an empty text is returned as it is.
func lowerFirst(text string) string {
	if text == "" {
		return text
	}

	return strings.ToLower(text[:1]) + text[1:]
}

// indefinite returns noun after its article, capitalized to start a
// sentence: "A Post", "An Order", "An integer". The article goes by the
// first letter, in either case, and not by how the word is said. An empty
// noun has no article.
func indefinite(noun string) string {
	if noun == "" {
		return ""
	}
	if strings.ContainsRune("AEIOUaeiou", rune(noun[0])) {
		return "An " + noun
	}

	return "A " + noun
}

// caseName reserves a component name for a case of a discriminated struct.
func (g *generator) caseName(base string) string {
	name := base
	for i := 2; ; i++ {
		if _, taken := g.taken[name]; !taken {
			g.taken[name] = "case:" + name

			return name
		}
		name = fmt.Sprintf("%s%d", base, i)
	}
}

// annotate applies the directives that any schema can carry: a description
// in place of the doc comment's, examples, and a deprecation.
func (g *generator) annotate(schema *spec.Schema, list []*directive, doc, what string) *spec.Schema {
	out := *schema
	if described := named(list, "description"); len(described) > 0 {
		out.Description = text(described)
	}
	out.Description, out.Deprecated = deprecation(list, doc, out.Description)

	for _, d := range named(list, "example") {
		value, ok := g.example(d, schema, what)
		if !ok {
			continue
		}
		if !slices.ContainsFunc(out.Examples, func(other any) bool { return sameJSON(other, value) }) {
			out.Examples = append(slices.Clone(out.Examples), value)
		}
	}
	if sameJSON(&out, schema) {
		return schema
	}

	return &out
}

// example reads //openapi:example <value>. The value is JSON, or for a
// string, the text itself. An example that the schema wouldn't accept is
// reported and left out.
func (g *generator) example(d *directive, schema *spec.Schema, what string) (any, bool) {
	kinds, enum := g.shape(schema)
	isString := len(kinds) > 0 && !slices.ContainsFunc(kinds, func(kind string) bool { return kind != "string" && kind != "null" })

	var value any
	decoder := json.NewDecoder(strings.NewReader(d.args))
	decoder.UseNumber()
	err := decoder.Decode(&value)
	if err == nil && decoder.More() {
		err = fmt.Errorf("more than one value")
	}
	null := value == nil && err == nil && slices.Contains(kinds, "null")
	if _, text := value.(string); isString && (err != nil || !text) && !null {
		value, err = d.args, nil
	}
	if err != nil {
		g.diagnose(d.pos, fmt.Sprintf("%s isn't JSON: write the example as it is sent, such as \"text\", 5, or [1, 2]", d))
		return nil, false
	}

	got := jsonKind(value)
	fits := len(kinds) == 0 || slices.Contains(kinds, got) || got == "integer" && slices.Contains(kinds, "number")
	switch {
	case !fits:
		g.diagnose(d.pos, fmt.Sprintf("%s contradicts the code: %s is %s, and the example is %s. It is left out", d, what, strings.Join(kinds, " or "), indefiniteKind(got)))
		return nil, false
	case enum != nil && !subset([]any{value}, enum):
		g.diagnose(d.pos, fmt.Sprintf("%s contradicts the code: %s is one of %s. It is left out", d, what, listValues(enum)))
		return nil, false
	}

	return value, true
}

// indefiniteKind returns a JSON type's name as a warning says what an
// example is: "a string", and "null" bare.
func indefiniteKind(kind string) string {
	if kind == "null" {
		return "null"
	}

	return strings.ToLower(indefinite(kind))
}

// shape returns the JSON types and the values that a schema accepts, where
// it says. No types means that the schema doesn't say.
func (g *generator) shape(schema *spec.Schema) (kinds []string, enum []any) {
	if schema.Ref == "" && len(schema.AllOf) == 1 {
		schema = schema.AllOf[0]
	}
	if len(schema.AnyOf) > 0 {
		for _, one := range schema.AnyOf {
			inner, _ := g.shape(one)
			if len(inner) == 0 {
				return nil, nil
			}
			kinds = append(kinds, inner...)
		}

		return kinds, nil
	}
	schema = g.deref(schema)
	switch t := schema.Type.(type) {
	case string:
		kinds = []string{t}
	case []string:
		kinds = t
	}

	return kinds, schema.Enum
}
