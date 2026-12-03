// Package spec holds the subset of the OpenAPI 3.1 object model that the
// generator emits, encoded so the same input always produces the same bytes.
package spec

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
)

// Document is an OpenAPI 3.1 document.
type Document struct {
	OpenAPI    string          `json:"openapi"`
	Info       Info            `json:"info"`
	Servers    []Server        `json:"servers,omitempty"`
	Tags       []Tag           `json:"tags,omitempty"`
	Paths      *Map[*PathItem] `json:"paths"`
	Components *Components     `json:"components,omitempty"`
}

type Info struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
}

type Server struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

type Tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type Components struct {
	Schemas         *Map[*Schema]         `json:"schemas,omitempty"`
	SecuritySchemes *Map[*SecurityScheme] `json:"securitySchemes,omitempty"`
}

type SecurityScheme struct {
	Type         string `json:"type"`
	Description  string `json:"description,omitempty"`
	Scheme       string `json:"scheme,omitempty"`
	BearerFormat string `json:"bearerFormat,omitempty"`
	In           string `json:"in,omitempty"`
	Name         string `json:"name,omitempty"`
}

// PathItem holds the operations of one path. The fields are in the order
// the document lists them.
type PathItem struct {
	Get     *Operation `json:"get,omitempty"`
	Post    *Operation `json:"post,omitempty"`
	Put     *Operation `json:"put,omitempty"`
	Patch   *Operation `json:"patch,omitempty"`
	Delete  *Operation `json:"delete,omitempty"`
	Options *Operation `json:"options,omitempty"`
}

// Set stores op under method, such as "GET", and reports whether the
// method is one a path item can hold.
func (p *PathItem) Set(method string, op *Operation) bool {
	switch method {
	case "GET":
		p.Get = op
	case "POST":
		p.Post = op
	case "PUT":
		p.Put = op
	case "PATCH":
		p.Patch = op
	case "DELETE":
		p.Delete = op
	case "OPTIONS":
		p.Options = op
	default:
		return false
	}

	return true
}

type Operation struct {
	OperationID string                `json:"operationId,omitempty"`
	Summary     string                `json:"summary,omitempty"`
	Description string                `json:"description,omitempty"`
	Tags        []string              `json:"tags,omitempty"`
	Deprecated  bool                  `json:"deprecated,omitzero"`
	Security    []map[string][]string `json:"security,omitempty"`
	Parameters  []*Parameter          `json:"parameters,omitempty"`
	RequestBody *RequestBody          `json:"requestBody,omitempty"`
	Responses   *Map[*Response]       `json:"responses"`
}

type Parameter struct {
	Name        string  `json:"name"`
	In          string  `json:"in"`
	Description string  `json:"description,omitempty"`
	Required    bool    `json:"required,omitzero"`
	Style       string  `json:"style,omitempty"`
	Explode     *bool   `json:"explode,omitempty"`
	Schema      *Schema `json:"schema"`
	// XLenient marks an optional query parameter that Laravel ignores when
	// its value isn't valid, rather than failing the request: the schema
	// says which values mean something, and a validator that must agree
	// with the application skips the parameter.
	XLenient bool `json:"x-lenient,omitzero"`
}

type RequestBody struct {
	Description string           `json:"description,omitempty"`
	Required    bool             `json:"required,omitzero"`
	Content     *Map[*MediaType] `json:"content"`
}

type Response struct {
	Description string           `json:"description"`
	Content     *Map[*MediaType] `json:"content,omitempty"`
}

type MediaType struct {
	Schema *Schema `json:"schema,omitempty"`
}

// Schema is a JSON Schema 2020-12 schema, as OpenAPI 3.1 uses.
type Schema struct {
	Ref         string `json:"$ref,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Type is a string, or a []string for a type that may be null.
	Type   any    `json:"type,omitempty"`
	Format string `json:"format,omitempty"`
	Enum   []any  `json:"enum,omitempty"`
	// XEnumVarNames names an integer enum's values, in the order of Enum,
	// for the client generators that would otherwise number them.
	XEnumVarNames []string `json:"x-enum-varnames,omitempty"`
	// Const is the one value the schema allows. A nil Const is left out.
	Const any `json:"const,omitempty"`
	// Default is the value a missing parameter takes. A nil Default is left
	// out, so a null default can't be written.
	Default any `json:"default,omitempty"`

	// ContentEncoding says how a string holds binary data, such as base64.
	ContentEncoding string `json:"contentEncoding,omitempty"`

	Pattern   string `json:"pattern,omitempty"`
	MinLength *int   `json:"minLength,omitempty"`
	MaxLength *int   `json:"maxLength,omitempty"`

	Minimum    *float64 `json:"minimum,omitempty"`
	Maximum    *float64 `json:"maximum,omitempty"`
	MultipleOf *float64 `json:"multipleOf,omitempty"`

	Items       *Schema `json:"items,omitempty"`
	MinItems    *int    `json:"minItems,omitempty"`
	MaxItems    *int    `json:"maxItems,omitempty"`
	UniqueItems bool    `json:"uniqueItems,omitzero"`

	Properties           *Map[*Schema] `json:"properties,omitempty"`
	Required             []string      `json:"required,omitempty"`
	AdditionalProperties *Schema       `json:"additionalProperties,omitempty"`
	// PropertyNames is the schema that every key of an object matches.
	PropertyNames *Schema `json:"propertyNames,omitempty"`
	MinProperties *int    `json:"minProperties,omitempty"`
	MaxProperties *int    `json:"maxProperties,omitempty"`

	AllOf []*Schema `json:"allOf,omitempty"`
	AnyOf []*Schema `json:"anyOf,omitempty"`
	OneOf []*Schema `json:"oneOf,omitempty"`
	Not   *Schema   `json:"not,omitempty"`
	// Discriminator names the property that says which of OneOf a value is.
	Discriminator *Discriminator `json:"discriminator,omitempty"`

	Examples   []any `json:"examples,omitempty"`
	Deprecated bool  `json:"deprecated,omitzero"`

	// XRules lists the validation rules that JSON Schema can't express, in
	// Laravel's "name:arguments" form, such as "unique:users,email".
	XRules []string `json:"x-rules,omitempty"`
}

// Discriminator says which schema a value matches by one of its
// properties.
type Discriminator struct {
	PropertyName string       `json:"propertyName"`
	Mapping      *Map[string] `json:"mapping,omitempty"`
}

// Map is a JSON object that keeps its keys in the order they were set, so
// properties read in the order of the struct's fields and paths in the
// order of the routes.
type Map[V any] struct {
	keys   []string
	values map[string]V
}

// NewMap returns an empty Map.
func NewMap[V any]() *Map[V] {
	return &Map[V]{values: map[string]V{}}
}

// Set stores value under key, keeping the position of a key already set.
func (m *Map[V]) Set(key string, value V) {
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.values[key] = value
}

// Get returns the value stored under key.
func (m *Map[V]) Get(key string) (V, bool) {
	if m == nil {
		var zero V
		return zero, false
	}
	value, ok := m.values[key]

	return value, ok
}

// Keys returns the keys in order.
func (m *Map[V]) Keys() []string {
	if m == nil {
		return nil
	}

	return slices.Clone(m.keys)
}

// Len returns the number of keys.
func (m *Map[V]) Len() int {
	if m == nil {
		return 0
	}

	return len(m.keys)
}

// Sort orders the keys alphabetically.
func (m *Map[V]) Sort() {
	slices.Sort(m.keys)
}

// MarshalJSON encodes the map as a JSON object with its keys in order.
func (m *Map[V]) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, key := range m.keys {
		if i > 0 {
			out.WriteByte(',')
		}
		if err := encode(&out, key); err != nil {
			return nil, err
		}
		out.WriteByte(':')
		if err := encode(&out, m.values[key]); err != nil {
			return nil, err
		}
	}
	out.WriteByte('}')

	return out.Bytes(), nil
}

// encode writes value without escaping <, >, and &, which patterns and
// descriptions hold as they are.
func encode(out *bytes.Buffer, value any) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return err
	}
	out.Truncate(out.Len() - 1) // Encode ends with a line break.

	return nil
}

// Marshal encodes doc as indented JSON that ends with a line break. The
// same document always encodes to the same bytes.
func Marshal(doc *Document) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}

	return out.Bytes(), nil
}

// Nullable returns s allowing null too.
func Nullable(s *Schema) *Schema {
	switch t := s.Type.(type) {
	case string:
		copied := *s
		copied.Type = []string{t, "null"}
		if copied.Enum != nil {
			copied.Enum = append(slices.Clone(copied.Enum), nil)
		}

		return &copied
	case []string:
		return s
	}
	if s.Ref == "" && s.AnyOf == nil && s.OneOf == nil && s.AllOf == nil && s.Properties == nil {
		// A schema of any value already allows null.
		return s
	}

	return &Schema{AnyOf: []*Schema{s, {Type: "null"}}}
}

// NonNull undoes [Nullable]: it returns s without null among its values,
// for a value that can't be null, such as a query parameter.
func NonNull(s *Schema) *Schema {
	if types, ok := s.Type.([]string); ok && slices.Contains(types, "null") {
		copied := *s
		types = slices.DeleteFunc(slices.Clone(types), func(t string) bool { return t == "null" })
		copied.Type = types
		if len(types) == 1 {
			copied.Type = types[0]
		}
		if copied.Enum != nil {
			copied.Enum = slices.DeleteFunc(slices.Clone(copied.Enum), func(v any) bool { return v == nil })
		}

		return &copied
	}

	isNull := func(member *Schema) bool { return reflect.DeepEqual(*member, Schema{Type: "null"}) }
	if !slices.ContainsFunc(s.AnyOf, isNull) {
		return s
	}
	copied := *s
	copied.AnyOf = slices.DeleteFunc(slices.Clone(s.AnyOf), isNull)
	if len(copied.AnyOf) != 1 {
		return &copied
	}
	only := copied.AnyOf[0]
	copied.AnyOf = nil
	switch {
	case reflect.DeepEqual(copied, Schema{}):
		return only
	case reflect.DeepEqual(*only, Schema{Ref: only.Ref}):
		// A reference may stand beside the wrapper's keywords.
		copied.Ref = only.Ref

		return &copied
	}
	copied.AnyOf = []*Schema{only}

	return &copied
}

// Ref returns a reference to the named component schema.
func Ref(name string) *Schema {
	return &Schema{Ref: "#/components/schemas/" + name}
}
