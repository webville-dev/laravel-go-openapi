package generator

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// mode is which direction a schema describes. A request's schema takes its
// required fields and limits from the form's rules. A response's schema
// says what encoding/json writes: every field without omitzero or
// omitempty is there. A bound schema is of a request that r.Bind reads
// without validating it: each value must fit its field, and that is all.
type mode int

const (
	response mode = iota
	request
	bound
)

// read reports whether a schema of this mode describes what the
// application reads.
func (m mode) read() bool { return m != response }

// typeKind is what the size rules measure of a field, which decides the
// keywords that Min, Max, Between, and Size are written as: lengths for a
// string, bounds for a number, and counts for a list or a map. A []byte
// and a type the generator writes as a string, such as a time.Time, are
// strings. kind returns it.
type typeKind int

const (
	// kindOther is a type the size rules say nothing of in a schema, such
	// as an interface or a time.Duration. It is the zero typeKind.
	kindOther typeKind = iota
	kindString
	kindNumber
	kindBool
	// kindArray is a slice or an array, a list of uploads among them.
	kindArray
	// kindObject is a map or a struct.
	kindObject
	// kindUpload is one uploaded file, whose size rules count kilobytes.
	// A schema can't say those, so they stay in x-rules.
	kindUpload
)

// field is a struct's field as JSON sees it.
type field struct {
	v *types.Var
	// name is the JSON property: the json tag's name, or else the field's
	// own.
	name string
	tag  reflect.StructTag
	// optional marks a field that encoding/json may leave out.
	optional bool
}

// fields returns the fields of st that JSON reads and writes, with the
// fields of embedded structs among them, as encoding/json flattens them.
func (g *generator) fields(st *types.Struct, m mode) []field {
	return g.flatten(st, m, map[*types.Struct]bool{})
}

// flatten is fields for a struct that is reached through the embedded
// structs in within. A struct that embeds itself, directly or through
// another, adds nothing where it comes round again: its fields are
// already there from the shallower place, which is the one that
// encoding/json keeps.
func (g *generator) flatten(st *types.Struct, m mode, within map[*types.Struct]bool) []field {
	within[st] = true
	defer delete(within, st)

	var out []field
	for i := range st.NumFields() {
		v, tag := st.Field(i), reflect.StructTag(st.Tag(i))
		name, options, _ := strings.Cut(tag.Get("json"), ",")
		if name == "-" && options == "" {
			continue
		}

		if v.Embedded() && name == "" {
			t := v.Type()
			pointer := false
			if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
				t, pointer = ptr.Elem(), true
			}
			if inner, ok := t.Underlying().(*types.Struct); ok && !g.isScalar(t) {
				if within[inner] {
					continue
				}
				for _, f := range g.flatten(inner, m, within) {
					f.optional = f.optional || pointer
					out = append(out, f)
				}

				continue
			}
		}
		if !v.Exported() {
			continue
		}

		optional := false
		for option := range strings.SplitSeq(options, ",") {
			optional = optional || option == "omitempty" || option == "omitzero"
		}
		out = append(out, field{v: v, name: cmp.Or(name, v.Name()), tag: tag, optional: optional})
	}

	return out
}

// isScalar reports whether t encodes as a single JSON value although it is
// a struct, as time.Time does.
func (g *generator) isScalar(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	_, known := wellKnown(named)

	return known || hasMethod(t, "MarshalJSON") || hasMethod(t, "MarshalJSONTo") || hasMethod(t, "MarshalText")
}

// wellKnown returns the schema of a type whose JSON the generator knows
// without reading its fields.
func wellKnown(named *types.Named) (*spec.Schema, bool) {
	obj := named.Obj()
	if obj.Pkg() == nil {
		return nil, false
	}

	switch obj.Pkg().Path() + "." + obj.Name() {
	case "time.Time":
		return &spec.Schema{Type: "string", Format: "date-time"}, true
	case "time.Duration":
		return &spec.Schema{Type: "integer", Format: "int64", Description: "A duration in nanoseconds."}, true
	case "go.laravel.com/date.Date":
		return &spec.Schema{Type: "string", Format: "date"}, true
	case "go.laravel.com/numeric.Decimal":
		return &spec.Schema{
			Type:        "string",
			Format:      "decimal",
			Pattern:     `^-?\d+(\.\d+)?$`,
			Description: "An exact decimal number, sent as a string so that no digit is lost.",
		}, true
	case webPkg + ".Upload":
		return &spec.Schema{Type: "string", Format: "binary"}, true
	case "github.com/google/uuid.UUID":
		return &spec.Schema{Type: "string", Format: "uuid"}, true
	case "net/url.URL":
		return &spec.Schema{Type: "string", Format: "uri"}, true
	case "encoding/json.RawMessage", "encoding/json/jsontext.Value":
		return &spec.Schema{}, true
	}

	return nil, false
}

// sometimes returns the type that a validation.Sometimes holds.
func sometimes(t types.Type) (types.Type, bool) {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.TypeArgs().Len() == 0 || !isNamed(named, validationPkg, "Sometimes") {
		return nil, false
	}

	return named.TypeArgs().At(0), true
}

// strip returns the type of the value a field holds, without the pointer
// or validation.Sometimes around it, and whether the value may be null.
func strip(t types.Type) (inner types.Type, nullable bool) {
	for {
		t = types.Unalias(t)
		if ptr, ok := t.(*types.Pointer); ok {
			t, nullable = ptr.Elem(), true
			continue
		}
		if held, ok := sometimes(t); ok {
			t = held
			continue
		}

		return t, nullable
	}
}

// kind returns how a field's rules measure it: Min(3) is three characters
// of a string, three items of a list, and the number three.
func kind(t types.Type) typeKind {
	t, _ = strip(t)
	if isNamed(t, webPkg, "Upload") {
		return kindUpload
	}
	if named, ok := t.(*types.Named); ok {
		if schema, known := wellKnown(named); known {
			if schema.Type == "string" {
				return kindString
			}

			return kindOther
		}
	}

	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsString != 0:
			return kindString
		case u.Info()&types.IsNumeric != 0:
			return kindNumber
		case u.Info()&types.IsBoolean != 0:
			return kindBool
		}
	case *types.Slice:
		if isNamed(u.Elem(), webPkg, "Upload") {
			return kindArray
		}
		if basic, ok := u.Elem().Underlying().(*types.Basic); ok && basic.Kind() == types.Byte {
			return kindString
		}

		return kindArray
	case *types.Array:
		return kindArray
	case *types.Map, *types.Struct:
		return kindObject
	}

	return kindOther
}

// hasUpload reports whether a form holds an uploaded file, which only a
// multipart request can send.
func (g *generator) hasUpload(t types.Type, seen map[types.Type]bool) bool {
	t, _ = strip(t)
	if seen[t] {
		return false
	}
	seen[t] = true

	if isNamed(t, webPkg, "Upload") {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return g.hasUpload(u.Elem(), seen)
	case *types.Struct:
		for field := range u.Fields() {
			if g.hasUpload(field.Type(), seen) {
				return true
			}
		}
	}

	return false
}

// typeName returns a type's name as a reader would say it, such as "Post"
// or "map[string]any".
func typeName(t types.Type) string {
	return types.TypeString(t, func(*types.Package) string { return "" })
}

// schema returns the schema of the JSON that t encodes to or is read
// from. at is where the type is used, for a warning about a type the
// generator can't see into.
func (g *generator) schema(t types.Type, m mode, at token.Pos) *spec.Schema {
	if t == nil {
		return &spec.Schema{}
	}

	switch t := types.Unalias(t).(type) {
	case *types.Pointer:
		if paginated := g.paginator(t.Elem(), m, at); paginated != nil {
			return paginated
		}
		if isNamed(t.Elem(), webPkg, "Upload") {
			// An upload is always held by a pointer, which is never nil
			// once the file is bound.
			return g.schema(t.Elem(), m, at)
		}

		return spec.Nullable(g.schema(t.Elem(), m, at))

	case *types.Named:
		if held, ok := sometimes(t); ok {
			return g.schema(held, m, at)
		}
		if isNamed(t, "go.laravel.com/db", "JSON") && t.TypeArgs().Len() > 0 {
			// A JSON column encodes as the value it wraps.
			return g.schema(t.TypeArgs().At(0), m, at)
		}
		if known, ok := wellKnown(t); ok {
			return known
		}
		if paginated := g.paginator(t, m, at); paginated != nil {
			return paginated
		}

		return g.named(t, m, at)

	case *types.Basic:
		return basic(t)

	case *types.Slice:
		if elem, ok := t.Elem().Underlying().(*types.Basic); ok && elem.Kind() == types.Byte {
			return &spec.Schema{Type: "string", Format: "byte"}
		}

		return &spec.Schema{Type: "array", Items: g.held(t.Elem(), m, at)}

	case *types.Array:
		return &spec.Schema{
			Type:     "array",
			Items:    g.held(t.Elem(), m, at),
			MinItems: new(int(t.Len())),
			MaxItems: new(int(t.Len())),
		}

	case *types.Map:
		if types.IsInterface(t.Elem()) {
			g.warn(at, fmt.Sprintf("%s holds values of any type: its schema is an object with any properties. Use a struct to document them", typeName(t)))

			return &spec.Schema{Type: "object"}
		}

		return &spec.Schema{Type: "object", AdditionalProperties: g.held(t.Elem(), m, at)}

	case *types.Struct:
		g.shapes++
		defer func() { g.shapes-- }()

		return g.object(t, m, nil, "")

	case *types.Interface:
		g.warn(at, "the value is of type any, so its JSON depends on the value: its schema accepts any value. Use a struct to document it")

		return &spec.Schema{}

	case *types.TypeParam:
		if g.unbound[t] {
			g.usedUnbound = true
			return g.constraint(t, m, at)
		}
		g.warn(at, fmt.Sprintf("the type parameter %s isn't known here: its schema accepts any value", t.Obj().Name()))
	}

	return &spec.Schema{}
}

// isUnbound reports whether t is a type parameter of a handler whose type
// arguments the source doesn't settle, which is already reported: see
// generator.handlerTypes.
func (g *generator) isUnbound(t types.Type) bool {
	param, ok := t.(*types.TypeParam)
	if ok && g.unbound[param] {
		g.usedUnbound = true
		return true
	}

	return false
}

// constraint returns the schema of a type parameter whose argument isn't
// known: what its constraint says of every type it could be. A constraint
// that lists types, as Product | Order does, says that the value is one of
// them. Any other accepts any value: any and comparable say nothing of
// the JSON, a method says nothing either, and ~string is also a type that
// writes its own JSON.
func (g *generator) constraint(t *types.TypeParam, m mode, at token.Pos) *spec.Schema {
	var schemas []*spec.Schema
	for _, term := range listed(t.Constraint()) {
		schemas = append(schemas, g.schema(term, m, at))
	}
	switch len(schemas) {
	case 0:
		return &spec.Schema{}
	case 1:
		return schemas[0]
	}

	return g.alternatives(schemas)
}

// listed returns the types that a constraint lists as the only ones it
// takes, or nil when it takes others: it lists none, or one of them is
// written with ~ or is itself a constraint.
func listed(constraint types.Type) []types.Type {
	iface, ok := constraint.Underlying().(*types.Interface)
	if !ok || iface.NumEmbeddeds() != 1 {
		return nil
	}
	union, ok := iface.EmbeddedType(0).(*types.Union)
	if !ok {
		if types.IsInterface(iface.EmbeddedType(0)) {
			return nil
		}

		return []types.Type{iface.EmbeddedType(0)}
	}

	var terms []types.Type
	for term := range union.Terms() {
		if term.Tilde() || types.IsInterface(term.Type()) {
			return nil
		}
		terms = append(terms, term.Type())
	}

	return terms
}

// held returns the schema of what a list or a map holds. It is schema,
// one shape further in: see generator.named.
func (g *generator) held(t types.Type, m mode, at token.Pos) *spec.Schema {
	g.shapes++
	defer func() { g.shapes-- }()

	return g.schema(t, m, at)
}

// expansion is a named type whose schema is being built.
type expansion struct {
	// key is the type and the mode, as generator.names has them.
	key string
	// shapes is how many lists, maps, and structs the walk was inside
	// when it came to the type.
	shapes int
	// name is the component the type became when it was found to hold
	// itself, or "" while it hasn't been.
	name string
}

// modePrefix starts a type's key in generator.names with the mode its
// schema is of.
var modePrefix = map[mode]string{response: "response:", request: "request:", bound: "bound:"}

// named returns the schema of a named type that the generator reads into.
//
// A struct is a component, which is what lets it hold itself. Any other
// named type is written out where it is used, and so one that holds
// itself, as type Tree map[string]Tree does, would be written out without
// end. The types being built are therefore kept, along the path from the
// one that was asked for and no further: a type that is used twice isn't
// one that holds itself.
//
// A type that comes round again with a list, a map, or a struct between
// becomes a component, and is referred to where it came round, so its
// JSON is still said exactly. One with nothing between, through pointers
// or the types that //openapi:type names, has no JSON that anything says.
// It is reported, and accepts any value there: a component of it would
// refer to itself and say nothing more.
func (g *generator) named(t *types.Named, m mode, at token.Pos) *spec.Schema {
	key := modePrefix[m] + types.TypeString(t, nil)
	if name, ok := g.names[key]; ok {
		return spec.Ref(name)
	}
	for _, active := range g.expanding {
		if active.key != key {
			continue
		}
		if active.shapes == g.shapes {
			g.cuts++
			g.warn(at, fmt.Sprintf("%s comes round to itself with no list, map, or struct between, through pointers or //openapi:type alone, so nothing says what its JSON is: its schema accepts any value", typeName(t)))

			return &spec.Schema{}
		}
		active.name = g.name(key, t)

		return spec.Ref(active.name)
	}

	entry := &expansion{key: key, shapes: g.shapes}
	g.expanding = append(g.expanding, entry)
	schema := g.expand(t, m, at)
	g.expanding = g.expanding[:len(g.expanding)-1]
	if entry.name == "" {
		return schema
	}

	component := *schema
	if component.Description == "" {
		component.Description = describe(g.docs[t.Obj().Pos()], t.Obj().Name())
	}
	g.schemas.Set(entry.name, &component)

	return spec.Ref(entry.name)
}

// expand builds the schema of a named type: what its directives or its
// own encoding give it, or else what its underlying type does.
func (g *generator) expand(t *types.Named, m mode, at token.Pos) *spec.Schema {
	if schema, ok := g.declaredType(t, m); ok {
		return schema
	}
	if schema := g.encoded(t, m, at); schema != nil {
		return schema
	}

	switch u := t.Underlying().(type) {
	case *types.Struct:
		return g.component(t, u, m, at)
	case *types.Basic:
		if values := g.constants(t); len(values) > 0 {
			return g.enum(t, u, values, at)
		}
	case *types.Interface:
		g.warn(at, fmt.Sprintf("%s is an interface, so its JSON depends on the value: its schema accepts any value", typeName(t)))

		return &spec.Schema{}
	}

	return g.schema(t.Underlying(), m, at)
}

// apart builds a schema that is a component of its own, which the types
// being built on the way to it don't hold: one of them that is met inside
// is read afresh, and ends at the component when it comes back to it.
func (g *generator) apart(build func() *spec.Schema) *spec.Schema {
	expanding := g.expanding
	g.expanding = nil
	defer func() { g.expanding = expanding }()

	return build()
}

// encoded returns the schema of a type that encodes itself. A type that
// writes text is a string. A type that writes its own JSON could write
// anything, so its schema accepts any value.
func (g *generator) encoded(t *types.Named, m mode, at token.Pos) *spec.Schema {
	json, text := "MarshalJSON", "MarshalText"
	if m.read() {
		json, text = "UnmarshalJSON", "UnmarshalText"
	}

	switch {
	case hasMethod(t, json) || hasMethod(t, json+"To") || hasMethod(t, json+"From"):
		g.warn(at, fmt.Sprintf("%s has its own %s, so its JSON can't be read from its fields: its schema accepts any value", typeName(t), json))

		return &spec.Schema{Description: describe(g.docs[t.Obj().Pos()], t.Obj().Name())}
	case hasMethod(t, text):
		if values := g.constants(t); len(values) > 0 {
			return nil
		}

		return &spec.Schema{Type: "string", Description: describe(g.docs[t.Obj().Pos()], t.Obj().Name())}
	}

	return nil
}

// basic returns the schema of a predeclared type. An integer has the
// format or the bounds of its size, with int and uint taken as 64 bits. An
// untyped boolean, string, integer, or float has the schema of its default
// type, and an untyped nil is null. Any other, such as a complex number, a
// uintptr, or an unsafe.Pointer, gets the empty schema, which accepts
// anything.
func basic(t *types.Basic) *spec.Schema {
	switch t.Kind() {
	case types.Bool, types.UntypedBool:
		return &spec.Schema{Type: "boolean"}
	case types.String, types.UntypedString:
		return &spec.Schema{Type: "string"}
	case types.Int, types.Int64, types.UntypedInt:
		return integer(64, false)
	case types.Int32:
		return integer(32, false)
	case types.Int16:
		return integer(16, false)
	case types.Int8:
		return integer(8, false)
	case types.Uint, types.Uint64:
		return integer(64, true)
	case types.Uint32:
		return integer(32, true)
	case types.Uint16:
		return integer(16, true)
	case types.Uint8:
		return integer(8, true)
	case types.Float32:
		return &spec.Schema{Type: "number", Format: "float"}
	case types.Float64, types.UntypedFloat:
		return &spec.Schema{Type: "number", Format: "double"}
	case types.UntypedNil:
		return &spec.Schema{Type: "null"}
	}

	return &spec.Schema{}
}

// integer returns the schema of a whole number of bits bits, or of an int
// when bits is 0. The sizes that have no format of their own are bounded
// instead.
func integer(bits int, unsigned bool) *spec.Schema {
	schema := &spec.Schema{Type: "integer"}
	switch {
	case unsigned:
		schema.Minimum = new(0.0)
		if bits == 8 || bits == 16 || bits == 32 {
			schema.Maximum = new(float64(uint64(1)<<bits - 1))
		}
	case bits == 8 || bits == 16:
		schema.Minimum = new(-float64(int64(1) << (bits - 1)))
		schema.Maximum = new(float64(int64(1)<<(bits-1) - 1))
	case bits == 32:
		schema.Format = "int32"
	default:
		schema.Format = "int64"
	}

	return schema
}

// constants returns the values of the constants declared with the type
// t, in the order they are declared.
func (g *generator) constants(t *types.Named) []*types.Const {
	if t.Obj().Pkg() == nil {
		return nil
	}

	scope := t.Obj().Pkg().Scope()
	var found []*types.Const
	for _, name := range scope.Names() {
		if c, ok := scope.Lookup(name).(*types.Const); ok && types.Identical(c.Type(), t) {
			found = append(found, c)
		}
	}
	slices.SortStableFunc(found, func(a, b *types.Const) int {
		pa, pb := g.fset.Position(a.Pos()), g.fset.Position(b.Pos())

		return cmp.Or(cmp.Compare(pa.Filename, pb.Filename), cmp.Compare(pa.Offset, pb.Offset))
	})

	return found
}

// enum returns a reference to the component of a type whose values are
// its constants, such as a PostStatus that is "draft" or "published".
func (g *generator) enum(t *types.Named, u *types.Basic, values []*types.Const, at token.Pos) *spec.Schema {
	key := "enum:" + types.TypeString(t, nil)
	if name, ok := g.names[key]; ok {
		return spec.Ref(name)
	}
	name := g.name(key, t)

	// The values say all that the type's size would.
	schema := &spec.Schema{Type: basic(u).Type}
	var lines, names []string
	for _, c := range values {
		value, ok := constValue(c.Val())
		// A second constant of a value, such as a default, isn't another
		// value.
		if !ok || slices.Contains(schema.Enum, value) {
			continue
		}
		schema.Enum = append(schema.Enum, value)
		names = append(names, c.Name())
		if doc := describe(g.docs[c.Pos()], c.Name()); doc != "" {
			lines = append(lines, fmt.Sprintf("- `%v`: %s", value, doc))
		}
	}
	if schema.Type == "integer" {
		schema.XEnumVarNames = enumNames(t.Obj().Name(), names)
	}
	schema.Description = strings.Join(nonEmpty([]string{
		describe(g.docs[t.Obj().Pos()], t.Obj().Name()),
		strings.Join(lines, "\n"),
	}), "\n\n")
	g.schemas.Set(name, schema)

	return spec.Ref(name)
}

// enumNames returns the names of an enum's constants for a client to call
// its values by: PriorityNone of Priority is None, since a client already
// says Priority.None or prefixes the type's name itself. A constant keeps
// its whole name when the rest isn't a name of its own, and all of them do
// when two would share one.
func enumNames(typeName string, constants []string) []string {
	names := make([]string, len(constants))
	for i, name := range constants {
		names[i] = name
		rest := strings.TrimLeft(strings.TrimPrefix(name, typeName), "_")
		if rest != name && rest != "" && rest[0] >= 'A' && rest[0] <= 'Z' {
			names[i] = rest
		}
	}
	for i, name := range names {
		if slices.Contains(names[:i], name) {
			return constants
		}
	}

	return names
}

// name reserves a component name for the type stored under key, which is
// the type's name when no other type has it.
//
// A type that is both read and written has two schemas, since a request's
// required fields aren't a response's: the request's is named Input when
// the response's has the name. A form that is bound without its rules is
// named Unvalidated, always, so that the validated form's name doesn't
// depend on which handler is read first. Two types of the same name in different
// packages are a clash, which is reported: the first keeps the name, and
// the next has its package's name in front, as TeammembersChangeRole, then
// as much of its package's path as tells it apart, then a number.
func (g *generator) name(key string, t *types.Named) string {
	var built strings.Builder
	built.WriteString(stem(t))

	mode, id, _ := strings.Cut(key, ":")
	if mode == "bound" {
		// The validated form has the type's name, whichever is read first.
		built.WriteString("Unvalidated")
	}
	base := built.String()
	free := func(candidate string) (string, bool) {
		holder, taken := g.taken[candidate]
		if !taken {
			return candidate, true
		}
		if _, held, _ := strings.Cut(holder, ":"); held == id && mode == "request" {
			if _, taken := g.taken[candidate+"Input"]; !taken {
				return candidate + "Input", true
			}
		}

		return "", false
	}
	take := func(name string) string {
		g.taken[name], g.names[key] = key, name

		return name
	}
	if name, ok := free(base); ok {
		return take(name)
	}

	holder := g.taken[base]
	_, held, typed := strings.Cut(holder, ":")
	fallback := func(name string) string {
		switch {
		case !typed:
			g.note(t.Obj().Pos(), fmt.Sprintf("%s is documented as %s, as the document has a %s of its own: rename the type to choose its name", id, name, base))
		case held != id:
			g.note(t.Obj().Pos(), fmt.Sprintf("%s is documented as %s, as %s is already %s: rename one of the types to choose their names", id, name, held, base))
		}

		return take(name)
	}

	if pkg := t.Obj().Pkg(); pkg != nil {
		segments := strings.Split(pkg.Path(), "/")
		segments[len(segments)-1] = pkg.Name()
		for i := range slices.Backward(segments) {
			if name, ok := free(pascal(strings.Join(segments[i:], "/")) + base); ok {
				return fallback(name)
			}
		}
	}
	for i := 2; ; i++ {
		if name, ok := free(fmt.Sprintf("%s%d", base, i)); ok {
			return fallback(name)
		}
	}
}

// stem is the start of the name of a named type's component: the type's
// name, with its type arguments' names after it.
func stem(t *types.Named) string {
	var built strings.Builder
	built.WriteString(t.Obj().Name())
	if args := t.TypeArgs(); args != nil {
		for arg := range args.Types() {
			inner, _ := strip(arg)
			// Envelope[[]Ticket] is EnvelopeTicketList, apart from
			// Envelope[Ticket]'s EnvelopeTicket.
			lists := 0
			for {
				slice, ok := inner.Underlying().(*types.Slice)
				if _, named := inner.(*types.Named); !ok || named {
					break
				}
				inner, _ = strip(slice.Elem())
				lists++
			}
			built.WriteString(exportedName(typeName(inner)))
			built.WriteString(strings.Repeat("List", lists))
		}
	}

	return built.String()
}

// pascal writes a package's name or path as the start of a component's
// name: each word begins with a capital, and what was between the words is
// left out, so "team_members" is "TeamMembers" and "admin/members" is
// "AdminMembers". A package's name written as one word stays one word.
func pascal(name string) string {
	var out strings.Builder
	upper := true
	for _, r := range name {
		switch {
		case r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			if upper && r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			}
			out.WriteRune(r)
			upper = false
		default:
			upper = true
		}
	}

	return out.String()
}

// exportedName turns a type's name into part of a component's name, so
// "[]models.Post" is "Post".
func exportedName(name string) string {
	var out strings.Builder
	upper := true
	for _, r := range name {
		switch {
		case r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			if upper && r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			}
			out.WriteRune(r)
			upper = false
		default:
			upper = true
		}
	}

	return out.String()
}

// component returns a reference to the component of a named struct,
// building it the first time.
func (g *generator) component(t *types.Named, st *types.Struct, m mode, at token.Pos) *spec.Schema {
	if m == bound && !g.ruled(t, map[types.Type]bool{}) {
		// Nothing would validate the form, so binding it reads the same
		// request as validating it.
		m = request
	}
	key := modePrefix[m] + types.TypeString(t, nil)
	if name, ok := g.names[key]; ok {
		return spec.Ref(name)
	}

	// The name is reserved before the fields are read, so a struct that
	// holds itself refers to its own component.
	name := g.name(key, t)
	var rules map[*types.Var]*fieldRules
	if m == request {
		rules = g.rulesOf(t)
	}
	g.schemas.Set(name, g.described(t, g.apart(func() *spec.Schema { return g.object(st, m, rules, name) })))

	return spec.Ref(name)
}

// described gives the schema of a named struct's fields the description
// and the directives of the type.
func (g *generator) described(t *types.Named, schema *spec.Schema) *spec.Schema {
	schema.Description = describe(g.docs[t.Obj().Pos()], t.Obj().Name())

	return g.annotate(schema, g.directives[t.Obj().Pos()], g.docs[t.Obj().Pos()], t.Obj().Name())
}

// form returns the schema of a request body that is read into t and held
// to the rules a handler passes. A named struct's component is the struct
// by its own rules, which another handler may validate it by, so the body
// of a named struct is a component of its own, named for the function that
// passes the rules once every route is read (see generator.nameHeld). An
// unnamed struct's is written out where it is read. It is nil for a type
// whose schema isn't its fields with their rules, which is documented as
// it is anywhere else.
func (g *generator) form(t types.Type, given *passed, at token.Pos) *spec.Schema {
	t = types.Unalias(t)
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	named, isNamed := t.(*types.Named)
	if isNamed {
		// What a directive or the type's own decoding says of it stands,
		// as it does for a form with a Rules method.
		if _, declared := g.declaredType(named, request); declared || g.encoded(named, request, at) != nil {
			return nil
		}
	} else if t != st {
		return nil
	}

	rules := g.passedRules(t, given)
	var fn *types.Func
	if decl := given.f.body.decl; decl != nil {
		fn, _ = given.f.info().Defs[decl.Name].(*types.Func)
	}
	if !isNamed || fn == nil {
		g.shapes++
		defer func() { g.shapes-- }()

		return g.heldSchema(named, st, rules, "")
	}

	key := types.TypeString(named, nil) + " " + fn.FullName()
	group, ok := g.heldForms[key]
	if !ok {
		group = &heldBody{t: named, st: st, fn: fn, calls: map[token.Pos]*heldCall{}}
		g.heldForms[key] = group
	}
	call, ok := group.calls[given.call.Pos()]
	if !ok {
		if g.unbound != nil && parameterized(named) {
			g.usedUnbound = true
		}
		call = &heldCall{rules: rules, route: g.route, unbound: g.unbound}
		group.calls[given.call.Pos()] = call
	}
	ref := &spec.Schema{}
	call.refs = append(call.refs, ref)

	return ref
}

// heldBody is the body that a function reads into a named struct, held to
// the rules that it passes.
type heldBody struct {
	t  *types.Named
	st *types.Struct
	fn *types.Func
	// calls are the calls that pass the rules, by their position.
	calls map[token.Pos]*heldCall
}

// heldCall is a call that passes rules: the rules, the first route that
// reads it, any unbound type parameters of that route, and the references
// to its body, which nameHeld fills in.
type heldCall struct {
	rules   map[*types.Var]*fieldRules
	route   string
	unbound map[*types.TypeParam]bool
	refs    []*spec.Schema
}

// heldSchema returns the schema of st's fields held to rules. t is the
// named type, or nil, and parent is the component's name, or "".
func (g *generator) heldSchema(t *types.Named, st *types.Struct, rules map[*types.Var]*fieldRules, parent string) *spec.Schema {
	schema := g.object(st, request, rules, parent)
	if t != nil {
		schema = g.described(t, schema)
	}

	return schema
}

// nameHeld names the bodies that functions hold to the rules they pass,
// once every route is read and the types the bodies hold are named too: the
// types of the application keep their names. A body is the type's name and
// the function's, as SquadRename, whichever routes read it. A function with
// two such calls into one type has no one body to name for itself, so each
// is written out where it is read.
func (g *generator) nameHeld() {
	route, unbound := g.route, g.unbound
	defer func() { g.route, g.unbound = route, unbound }()

	keys := slices.Sorted(maps.Keys(g.heldForms))
	for _, key := range keys {
		group := g.heldForms[key]
		first := group.calls[slices.Min(slices.Collect(maps.Keys(group.calls)))]
		g.route, g.unbound = first.route, first.unbound
		g.apart(func() *spec.Schema {
			for _, f := range g.fields(group.st, request) {
				inner, _ := strip(f.v.Type())
				if _, declared := g.intended(g.directives[f.v.Pos()], inner, request, f.v.Name()); !declared {
					g.schema(inner, request, f.v.Pos())
				}
			}

			return nil
		})
	}

	for _, key := range keys {
		group := g.heldForms[key]
		if len(group.calls) > 1 {
			for _, at := range slices.Sorted(maps.Keys(group.calls)) {
				call := group.calls[at]
				g.route, g.unbound = call.route, call.unbound
				schema := g.apart(func() *spec.Schema { return g.heldSchema(group.t, group.st, call.rules, "") })
				for _, ref := range call.refs {
					*ref = *schema
				}
			}

			continue
		}

		for _, call := range group.calls {
			g.route, g.unbound = call.route, call.unbound
			name := g.heldName(key, group)
			g.schemas.Set(name, g.apart(func() *spec.Schema { return g.heldSchema(group.t, group.st, call.rules, name) }))
			for _, ref := range call.refs {
				ref.Ref = "#/components/schemas/" + name
			}
		}
	}
}

// heldName reserves the name of a held body: the type's name and the
// function's, then with the method's receiver between them, then with as
// much of the function's package path in front as is free, then a number.
func (g *generator) heldName(key string, group *heldBody) string {
	base := stem(group.t) + exportedName(group.fn.Name())
	candidates := []string{base}
	if recv := group.fn.Signature().Recv(); recv != nil {
		inner, _ := strip(recv.Type())
		if named, ok := inner.(*types.Named); ok {
			candidates = append(candidates, stem(group.t)+named.Obj().Name()+exportedName(group.fn.Name()))
		}
	}
	if pkg := group.fn.Pkg(); pkg != nil {
		segments := strings.Split(pkg.Path(), "/")
		segments[len(segments)-1] = pkg.Name()
		for i := range slices.Backward(segments) {
			candidates = append(candidates, pascal(strings.Join(segments[i:], "/"))+base)
		}
	}
	take := func(name string) string {
		g.taken[name] = "held:" + key
		if name != base {
			g.note(group.fn.Pos(), fmt.Sprintf("the body that %s validates is documented as %s, as the document has a %s of its own: rename the function to choose its name", group.fn.Name(), name, base))
		}

		return name
	}
	for _, candidate := range candidates {
		if !g.isTaken(candidate) {
			return take(candidate)
		}
	}
	for i := 2; ; i++ {
		if candidate := fmt.Sprintf("%s%d", base, i); !g.isTaken(candidate) {
			return take(candidate)
		}
	}
}

// isTaken reports whether a component has the name.
func (g *generator) isTaken(name string) bool {
	_, taken := g.taken[name]

	return taken
}

// ruled reports whether validating a value of t would check anything: t,
// or a struct that it holds, has a Rules method.
func (g *generator) ruled(t types.Type, seen map[types.Type]bool) bool {
	t, _ = strip(t)
	if seen[t] || g.isScalar(t) {
		return false
	}
	seen[t] = true
	if hasMethod(t, "Rules") {
		return true
	}

	switch u := t.Underlying().(type) {
	case *types.Slice:
		return g.ruled(u.Elem(), seen)
	case *types.Array:
		return g.ruled(u.Elem(), seen)
	case *types.Map:
		return g.ruled(u.Elem(), seen)
	case *types.Struct:
		for field := range u.Fields() {
			if g.ruled(field.Type(), seen) {
				return true
			}
		}
	}

	return false
}

// declaredType returns the schema that a type's own directives give it:
// //openapi:type or //openapi:freeform on an interface or a type that
// writes its own JSON, and //openapi:type with values on a string or a
// number.
func (g *generator) declaredType(t *types.Named, m mode) (*spec.Schema, bool) {
	list := g.directives[t.Obj().Pos()]
	if len(list) == 0 {
		return nil, false
	}
	doc := g.docs[t.Obj().Pos()]

	schema, ok := g.intended(list, t, m, t.Obj().Name())
	if !ok {
		typed := first(list, "type")
		u, valid := (*union)(nil), false
		if typed != nil && first(list, "freeform") == nil && !g.opaque(t, m) {
			u, valid = g.union(typed)
		}
		basic, isBasic := t.Underlying().(*types.Basic)
		if !valid || !u.literal || !isBasic {
			return nil, false
		}
		if len(g.constants(t)) > 0 {
			g.diagnose(typed.pos, fmt.Sprintf("%s contradicts the code: %s is one of its constants. The constants are kept", typed, t.Obj().Name()))
			return nil, false
		}
		narrowed := g.narrow(g.schema(basic, m, typed.pos), basic, nil, u, t.Obj().Name())
		schema = narrowed
	}

	described := *schema
	described.Description = describe(doc, t.Obj().Name())

	return g.annotate(&described, list, doc, t.Obj().Name()), true
}

// object returns the schema of a struct's fields. parent is the name of
// the struct's component, or "" for a struct without one.
func (g *generator) object(st *types.Struct, m mode, rules map[*types.Var]*fieldRules, parent string) *spec.Schema {
	schema := &spec.Schema{Type: "object"}
	fields := g.fields(st, m)
	if len(fields) > 0 {
		schema.Properties = spec.NewMap[*spec.Schema]()
	}
	require := func(name string) {
		if !slices.Contains(schema.Required, name) {
			schema.Required = append(schema.Required, name)
		}
	}
	declared := map[string]bool{}
	for _, field := range fields {
		declared[field.name] = true
	}
	for _, field := range fields {
		property, required := g.property(field, m, rules)
		schema.Properties.Set(field.name, property)
		if required {
			require(field.name)
		}

		if rule := rules[field.v]; rule != nil && rule.confirmed {
			name := field.name + "_confirmation"
			// A confirmation that the form declares has its own schema.
			if !declared[name] {
				schema.Properties.Set(name, g.confirmation(field, rule, required))
			}
			if required {
				require(name)
			}
		}
	}
	g.discriminate(schema, parent, fields, m)

	return schema
}

// confirmation returns the schema of the <name>_confirmation that
// rule.Confirmed reads beside the field f: a value of the field's type that
// must equal it. Confirmed is skipped for a field that is missing, null, or
// blank, so only a required field's confirmation is always read.
func (g *generator) confirmation(f field, rules *fieldRules, required bool) *spec.Schema {
	inner, _ := strip(f.v.Type())
	schema := *g.schema(inner, request, f.v.Pos())
	if kind(inner) == kindString && rules.format != "" {
		schema.Format = rules.format
	}

	schema.Description = fmt.Sprintf("Must match `%s`.", f.name)
	if !required {
		schema.Description += fmt.Sprintf(" Required when `%s` has a value.", f.name)
	}

	return &schema
}

// property returns the schema of one field, and whether the field must be
// there.
func (g *generator) property(f field, m mode, rules map[*types.Var]*fieldRules) (schema *spec.Schema, required bool) {
	inner, nullable := strip(f.v.Type())
	_, partial := sometimes(types.Unalias(f.v.Type()))
	if ptr, ok := types.Unalias(f.v.Type()).(*types.Pointer); ok {
		_, partial = sometimes(ptr.Elem())
	}
	if g.paginator(inner, m, f.v.Pos()) != nil {
		nullable = false
	}

	// A directive says what an open type holds, or which values a string
	// or a number takes, where the code doesn't.
	list := g.directives[f.v.Pos()]
	var values *union
	schema, declared := g.intended(list, inner, m, f.v.Name())
	if !declared {
		if typed := first(list, "type"); typed != nil && first(list, "freeform") == nil && !g.opaque(inner, m) {
			if u, ok := g.union(typed); ok && u.literal {
				values = u
			}
		}
		schema = g.schema(inner, m, f.v.Pos())
	}

	switch m {
	case request:
		rule := rules[f.v]
		if rule != nil {
			if values != nil {
				// The directive answers for the values the rules build.
				for unread := rule; unread != nil; unread = unread.each {
					unread.unread = nil
				}
			}
			g.report(rule)
			schema = g.constrain(schema, inner, rule, f.name)
			// A required or filled field can't be null, a present one must
			// be sent but may be, and a Sometimes field is only checked
			// when it is sent.
			nullable = nullable && !rule.required && !rule.filled
			required = (rule.required || rule.present) && !partial
		}
	case bound:
		// A field that isn't sent keeps its zero value.
	default:
		required = !f.optional
		// A nil pointer with omitzero is left out, so it is never null.
		nullable = nullable && !f.optional
	}
	if values != nil {
		schema = g.narrow(schema, inner, rules[f.v], values, f.v.Name())
	}
	if nullable {
		schema = spec.Nullable(schema)
	}

	if doc := describe(g.docs[f.v.Pos()], f.v.Name()); doc != "" {
		copied := *schema
		copied.Description = strings.Join(nonEmpty([]string{doc, schema.Description}), "\n\n")
		if schema.Ref != "" {
			// The component has a description of its own.
			copied.Description = doc
		}
		schema = &copied
	}
	if len(list) > 0 {
		annotated := g.annotate(schema, list, g.docs[f.v.Pos()], f.v.Name())
		if described := named(list, "description"); len(described) > 0 && schema.Ref == "" && schema.Description != "" {
			// The schema's own sentences, such as a length limit, follow
			// the description that replaces the doc comment's.
			own := strings.TrimPrefix(strings.TrimPrefix(schema.Description, describe(g.docs[f.v.Pos()], f.v.Name())), "\n\n")
			annotated.Description = strings.Join(nonEmpty([]string{text(described), own}), "\n\n")
			annotated.Description, _ = deprecation(list, "", annotated.Description)
		}
		schema = annotated
	} else if _, deprecated := deprecation(nil, g.docs[f.v.Pos()], ""); deprecated {
		copied := *schema
		copied.Deprecated = true
		schema = &copied
	}

	return schema, required
}

// paginator returns the schema of what a paginator encodes to, which its
// MarshalJSON writes rather than its fields.
func (g *generator) paginator(t types.Type, m mode, at token.Pos) *spec.Schema {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != paginationPkg || named.TypeArgs().Len() == 0 {
		return nil
	}
	kind := named.Obj().Name()
	if kind != "Paginator" && kind != "SimplePaginator" && kind != "CursorPaginator" {
		return nil
	}

	item := named.TypeArgs().At(0)
	bare, _ := strip(item)
	key := "paginator:" + types.TypeString(named, nil)
	if name, ok := g.names[key]; ok {
		return spec.Ref(name)
	}
	name := exportedName(typeName(bare)) + kind
	if _, taken := g.taken[name]; taken {
		name = g.name(key, named)
	}
	g.taken[name], g.names[key] = key, name

	integer := func() *spec.Schema { return &spec.Schema{Type: "integer"} }
	text := func() *spec.Schema { return &spec.Schema{Type: "string"} }
	maybe := func(s *spec.Schema, description string) *spec.Schema {
		s = spec.Nullable(s)
		s.Description = description

		return s
	}
	described := func(s *spec.Schema, description string) *spec.Schema {
		s.Description = description

		return s
	}

	schema := &spec.Schema{Type: "object", Properties: spec.NewMap[*spec.Schema]()}
	set := func(name string, property *spec.Schema) {
		schema.Properties.Set(name, property)
		schema.Required = append(schema.Required, name)
	}
	items := g.apart(func() *spec.Schema { return g.schema(item, m, at) })
	data := &spec.Schema{Type: "array", Items: items, Description: "The items on this page."}

	switch kind {
	case "Paginator":
		schema.Description = "A page of results, with the total and links to the other pages."
		set("current_page", integer())
		set("data", data)
		set("first_page_url", text())
		set("from", maybe(integer(), "The position of the page's first item, or null when the page is empty."))
		set("last_page", integer())
		set("last_page_url", text())
		set("links", &spec.Schema{Type: "array", Items: g.pageLink()})
		set("next_page_url", maybe(text(), "The URL of the next page, or null on the last page."))
		set("path", described(text(), "The URL of the list without its page."))
		set("per_page", integer())
		set("prev_page_url", maybe(text(), "The URL of the previous page, or null on the first page."))
		set("to", maybe(integer(), "The position of the page's last item, or null when the page is empty."))
		set("total", described(integer(), "How many items there are on all pages."))
	case "SimplePaginator":
		schema.Description = "A page of results, with links to the pages before and after it."
		set("current_page", integer())
		set("current_page_url", text())
		set("data", data)
		set("first_page_url", text())
		set("from", maybe(integer(), "The position of the page's first item, or null when the page is empty."))
		set("next_page_url", maybe(text(), "The URL of the next page, or null when no more follow."))
		set("path", described(text(), "The URL of the list without its page."))
		set("per_page", integer())
		set("prev_page_url", maybe(text(), "The URL of the previous page, or null on the first page."))
		set("to", maybe(integer(), "The position of the page's last item, or null when the page is empty."))
	case "CursorPaginator":
		schema.Description = "A page of results, with the cursors of the pages before and after it."
		set("data", data)
		set("path", described(text(), "The URL of the list without its cursor."))
		set("per_page", integer())
		set("next_cursor", maybe(text(), "The cursor of the next page, or null when no more follow."))
		set("next_page_url", maybe(text(), "The URL of the next page, or null when no more follow."))
		set("prev_cursor", maybe(text(), "The cursor of the previous page, or null on the first page."))
		set("prev_page_url", maybe(text(), "The URL of the previous page, or null on the first page."))
	}
	g.schemas.Set(name, schema)

	return spec.Ref(name)
}

// pageLink returns a reference to the component of one of a paginator's
// links. The gap between two runs of pages, "...", is a link with no page.
func (g *generator) pageLink() *spec.Schema {
	const name = "PaginationLink"
	if _, ok := g.taken[name]; !ok {
		g.taken[name] = name
		schema := &spec.Schema{
			Type:        "object",
			Description: "A link to a page, or the gap between two runs of pages.",
			Properties:  spec.NewMap[*spec.Schema](),
			Required:    []string{"url", "label", "active"},
		}
		schema.Properties.Set("url", &spec.Schema{Type: []string{"string", "null"}})
		schema.Properties.Set("label", &spec.Schema{Type: "string"})
		schema.Properties.Set("page", &spec.Schema{Type: []string{"integer", "null"}})
		schema.Properties.Set("active", &spec.Schema{Type: "boolean"})
		g.schemas.Set(name, schema)
	}

	return spec.Ref(name)
}

// errorSchema returns a reference to the component of the JSON that
// Laravel renders an error of status as: a message, and for a failed
// validation each field's messages too.
func (g *generator) errorSchema(status int) *spec.Schema {
	name := "Error"
	if status == http.StatusUnprocessableEntity || status == http.StatusBadRequest {
		name = "ValidationError"
	}
	if _, ok := g.taken[name]; ok {
		return spec.Ref(name)
	}
	g.taken[name] = name

	schema := &spec.Schema{Type: "object", Properties: spec.NewMap[*spec.Schema](), Required: []string{"message"}}
	if name == "Error" {
		schema.Description = "An error, as Laravel renders it for an API client."
		schema.Properties.Set("message", &spec.Schema{Type: "string", Description: "What went wrong, such as \"Not Found\"."})
	} else {
		schema.Description = "The fields that failed validation, as Laravel renders them for an API client."
		schema.Required = append(schema.Required, "errors")
		schema.Properties.Set("message", &spec.Schema{
			Type:        "string",
			Description: "The first message, and how many more there are.",
		})
		schema.Properties.Set("errors", &spec.Schema{
			Type:                 "object",
			Description:          "Each invalid field's messages, by the field's path, such as `tags.0`.",
			AdditionalProperties: &spec.Schema{Type: "array", Items: &spec.Schema{Type: "string"}},
		})
	}
	g.schemas.Set(name, schema)

	return spec.Ref(name)
}

// valueSchema returns the schema of the value that expr holds when it is
// encoded as a response. A map written out in the handler is documented by
// its keys, which the map's type alone doesn't say.
func (g *generator) valueSchema(f *frame, expr ast.Expr) *spec.Schema {
	expr = ast.Unparen(expr)

	switch e := expr.(type) {
	case *ast.Ident:
		if e.Name == "nil" && f.info().Types[e].IsNil() {
			return &spec.Schema{Type: "null"}
		}
		obj := f.info().ObjectOf(e)
		if v, ok := obj.(*types.Var); ok {
			if arg, bound := f.args[v]; bound && arg.in != nil && isOpen(v.Type()) {
				return g.valueSchema(arg.in, arg.expr)
			}
		}
		if value, ok := f.assigned[obj]; ok {
			if _, literal := ast.Unparen(value).(*ast.CompositeLit); literal {
				return g.valueSchema(f, value)
			}
		}
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return g.valueSchema(f, e.X)
		}
	case *ast.CompositeLit:
		if schema := g.literal(f, e); schema != nil {
			return schema
		}
	}

	t := f.typeOf(expr)
	// A pointer to a struct that a handler answers with is never nil.
	if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
		t = ptr.Elem()
	}

	return g.schema(t, response, expr.Pos())
}

// literal returns the schema of a map literal whose keys are constants,
// such as map[string]any{"data": posts, "total": total} or
// map[string]string{"message": "Sent."}. A value of a map of any is read
// from the expression, and of any other map from the map's type.
func (g *generator) literal(f *frame, lit *ast.CompositeLit) *spec.Schema {
	t := f.typeOf(lit)
	if t == nil {
		return nil
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok || len(lit.Elts) == 0 {
		return nil
	}
	open := types.IsInterface(m.Elem())

	schema := &spec.Schema{Type: "object", Properties: spec.NewMap[*spec.Schema]()}
	for _, element := range lit.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			return nil
		}
		key := f.info().Types[pair.Key].Value
		if key == nil || key.Kind() != constant.String {
			return nil
		}
		name := constant.StringVal(key)
		if open {
			schema.Properties.Set(name, g.valueSchema(f, pair.Value))
		} else {
			schema.Properties.Set(name, g.schema(m.Elem(), response, pair.Value.Pos()))
		}
		schema.Required = append(schema.Required, name)
	}

	return schema
}
