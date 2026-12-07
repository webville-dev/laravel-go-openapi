// Package spec holds the subset of the OpenAPI 3.1 object model that the
// generator emits, encoded so the same input always produces the same bytes.
//
// Each type is one object of the specification, with the fields the
// generator writes and no others: there is no Callback or Link, and a
// document can't be decoded into these types. The objects are
// defined at https://spec.openapis.org/oas/v3.1.0, and [Schema] by JSON
// Schema 2020-12, at https://json-schema.org/draft/2020-12.
//
// The types validate nothing: it is the generator that keeps a document
// valid. An optional field that is left empty is left out of the JSON, and
// a field the specification requires is always written. What the types do
// guarantee is order. A struct encodes its fields as declared, and
// every JSON object whose keys the generator chooses is a [Map], which
// keeps the order its keys were set in, where a Go map would sort them.
package spec

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
)

// Document is the root of an OpenAPI 3.1 document, the OpenAPI Object:
// https://spec.openapis.org/oas/v3.1.0#openapi-object.
type Document struct {
	// OpenAPI is the version of the specification the document follows,
	// "3.1.0".
	OpenAPI string `json:"openapi"`
	Info    Info   `json:"info"`
	// Servers are the base URLs the API answers at. Without any, a client
	// calls the host that served the document.
	Servers []Server `json:"servers,omitempty"`
	// Tags describe the groups that the operations' Tags name, in the
	// order a UI lists the groups.
	Tags []Tag `json:"tags,omitempty"`
	// Paths holds each path's operations, by the path's template, such as
	// "/api/posts/{post}". It is always written, so it must not be nil: a
	// nil Map encodes as null, which isn't a valid document.
	Paths *Map[*PathItem] `json:"paths"`
	// Components holds what the rest of the document refers to. It is nil
	// for a document that refers to nothing.
	Components *Components `json:"components,omitempty"`
}

// Info names and describes the API, as the Info Object does:
// https://spec.openapis.org/oas/v3.1.0#info-object. Title and Version are
// required, and are written even when empty.
type Info struct {
	Title string `json:"title"`
	// Description may hold Markdown, as every Description in the document
	// may.
	Description string `json:"description,omitempty"`
	// Version is the version of the API, not of OpenAPI.
	Version string `json:"version"`
}

// Server is one base URL the API answers at, the Server Object:
// https://spec.openapis.org/oas/v3.1.0#server-object.
type Server struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// Tag describes a group of operations, the Tag Object:
// https://spec.openapis.org/oas/v3.1.0#tag-object. An operation joins the
// group by listing Name among its [Operation.Tags].
type Tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Components holds the schemas and security schemes that the document
// refers to by name, the Components Object:
// https://spec.openapis.org/oas/v3.1.0#components-object.
type Components struct {
	// Schemas are the named schemas, which [Ref] refers to: one for each
	// Go struct and enum the API reads or writes.
	Schemas *Map[*Schema] `json:"schemas,omitempty"`
	// SecuritySchemes are the ways a request is authenticated, which
	// [Operation.Security] names.
	SecuritySchemes *Map[*SecurityScheme] `json:"securitySchemes,omitempty"`
}

// SecurityScheme says how a request is authenticated, the Security Scheme
// Object: https://spec.openapis.org/oas/v3.1.0#security-scheme-object.
// Which fields apply depends on Type. The generator writes two: a bearer
// token, which is Type "http" with Scheme "bearer", and the session
// cookie, which is Type "apiKey" with In "cookie" and the cookie's Name.
type SecurityScheme struct {
	// Type is "http" or "apiKey".
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	// Scheme is the HTTP authentication scheme of an "http" type, such as
	// "bearer".
	Scheme string `json:"scheme,omitempty"`
	// BearerFormat hints at how a bearer token is formatted. It is
	// documentation only.
	BearerFormat string `json:"bearerFormat,omitempty"`
	// In is where an "apiKey" is sent, "header", "query", or "cookie", and
	// Name is the name of that header, parameter, or cookie.
	In   string `json:"in,omitempty"`
	Name string `json:"name,omitempty"`
}

// PathItem holds the operations of one path, the Path Item Object:
// https://spec.openapis.org/oas/v3.1.0#path-item-object. The fields are in
// the order the document lists them. A nil field is a method the path
// doesn't answer. It has no Head or Trace, which OpenAPI has: the
// generator drops a route's HEAD method before it documents the route, and
// reports any other method that Set refuses.
type PathItem struct {
	Get     *Operation `json:"get,omitempty"`
	Post    *Operation `json:"post,omitempty"`
	Put     *Operation `json:"put,omitempty"`
	Patch   *Operation `json:"patch,omitempty"`
	Delete  *Operation `json:"delete,omitempty"`
	Options *Operation `json:"options,omitempty"`
}

// Set stores op under method, such as "GET", replacing the operation
// already there, and reports whether the method is one a path item can
// hold. The method is matched in upper case, as the route table spells it.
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

// Operation is one method of one path, the Operation Object:
// https://spec.openapis.org/oas/v3.1.0#operation-object.
type Operation struct {
	// OperationID names the operation for client generators, which make
	// it a function's name. It must be unique in the document.
	OperationID string `json:"operationId,omitempty"`
	// Summary is a short title, and Description the longer text below it.
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	// Tags are the names of the groups a UI lists the operation under.
	Tags       []string `json:"tags,omitempty"`
	Deprecated bool     `json:"deprecated,omitzero"`
	// Security lists the ways to authenticate, any one of which is
	// enough. Each maps the name of a scheme in
	// [Components.SecuritySchemes] to the scopes it needs, which are empty
	// for every scheme but OAuth's. Nil is an operation that anyone may
	// call.
	Security []map[string][]string `json:"security,omitempty"`
	// Parameters are the path and query parameters, in the order they are
	// documented.
	Parameters []*Parameter `json:"parameters,omitempty"`
	// RequestBody is nil for an operation that reads no body.
	RequestBody *RequestBody `json:"requestBody,omitempty"`
	// Responses holds each response by its status code, as a string such
	// as "200". OpenAPI requires at least one, so it is always written and
	// must not be nil.
	Responses *Map[*Response] `json:"responses"`
}

// Parameter is a value the request carries outside its body, the
// Parameter Object: https://spec.openapis.org/oas/v3.1.0#parameter-object.
type Parameter struct {
	Name string `json:"name"`
	// In is where the parameter is sent. The generator writes "path" and
	// "query".
	In          string `json:"in"`
	Description string `json:"description,omitempty"`
	// Required must be true for a path parameter, as OpenAPI demands.
	Required bool `json:"required,omitzero"`
	// Style and Explode say how a list or an object is written in the
	// URL: https://spec.openapis.org/oas/v3.1.0#style-values. Explode is a
	// pointer because its default depends on Style, so nil and false
	// differ: nil leaves the keyword out.
	Style   string  `json:"style,omitempty"`
	Explode *bool   `json:"explode,omitempty"`
	Schema  *Schema `json:"schema"`
	// XLenient marks an optional query parameter that Laravel ignores when
	// its value isn't valid, rather than failing the request: the schema
	// says which values mean something, and a validator that must agree
	// with the application skips the parameter.
	XLenient bool `json:"x-lenient,omitzero"`
}

// RequestBody is the body an operation reads, the Request Body Object:
// https://spec.openapis.org/oas/v3.1.0#request-body-object.
type RequestBody struct {
	Description string `json:"description,omitempty"`
	// Required is false by default in OpenAPI, so a body that the
	// handler always reads sets it.
	Required bool `json:"required,omitzero"`
	// Content holds the body's schema by media type, such as
	// "application/json" or "multipart/form-data".
	Content *Map[*MediaType] `json:"content"`
}

// Response is what an operation answers with for one status, the Response
// Object: https://spec.openapis.org/oas/v3.1.0#response-object.
type Response struct {
	// Description is required by OpenAPI, and is written even when empty.
	Description string `json:"description"`
	// Headers holds the response's headers by name. It is nil for a
	// response that none is known of. Content-Type is never one of them:
	// OpenAPI reads it from Content.
	Headers *Map[*Header] `json:"headers,omitempty"`
	// Content holds the body's schema by media type. It is nil for a
	// response without a body, such as a 204.
	Content *Map[*MediaType] `json:"content,omitempty"`
}

// Header is one header of a response, the Header Object:
// https://spec.openapis.org/oas/v3.1.0#header-object. Its name is its key
// in [Response.Headers].
type Header struct {
	Description string `json:"description,omitempty"`
	// Required says that every response of the status has the header. A
	// false Required is left out.
	Required bool `json:"required,omitzero"`
	// Schema is the header's value, read from its text.
	Schema *Schema `json:"schema,omitempty"`
}

// MediaType is a body in one media type, the Media Type Object:
// https://spec.openapis.org/oas/v3.1.0#media-type-object. A nil Schema
// says the media type and nothing of the body's shape.
type MediaType struct {
	Schema *Schema `json:"schema,omitempty"`
}

// Schema is a JSON Schema 2020-12 schema, as OpenAPI 3.1 uses:
// https://spec.openapis.org/oas/v3.1.0#schema-object. The keywords are
// those of the JSON Schema core and validation vocabularies, and are
// grouped below by the type of value they constrain. A keyword says
// nothing of a value of another type: MinLength is true of every number.
//
// The zero Schema encodes as {}, which accepts any value. A zero field is
// left out, which is why the limits are pointers: a MinLength of 0 and no
// MinLength differ. For the same reason a Schema can't say "const": null
// or "default": null.
type Schema struct {
	// Ref is a reference to another schema, as [Ref] writes one. In 3.1
	// the other keywords may stand beside it, and both then apply.
	Ref string `json:"$ref,omitempty"`
	// Title and Description annotate the schema and constrain nothing.
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Type is a string, or a []string for a type that may be null. The
	// names are JSON's: "string", "number", "integer", "boolean", "array",
	// "object", and "null". Nil says nothing of the type.
	Type any `json:"type,omitempty"`
	// Format narrows a type by name, such as "date-time", "email", "int32",
	// or "binary". Validators may ignore a format they don't know.
	Format string `json:"format,omitempty"`
	// Enum lists the only values the schema allows. A nil element is JSON's
	// null.
	Enum []any `json:"enum,omitempty"`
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

	// Pattern is a regular expression that a string must match somewhere,
	// so one that must match the whole string is anchored. JSON Schema
	// asks for the ECMA-262 dialect. MinLength and MaxLength count
	// characters, not bytes.
	Pattern   string `json:"pattern,omitempty"`
	MinLength *int   `json:"minLength,omitempty"`
	MaxLength *int   `json:"maxLength,omitempty"`

	// Minimum and Maximum bound a number, and include the bound itself.
	// MultipleOf is a number that the value divides by without remainder.
	Minimum    *float64 `json:"minimum,omitempty"`
	Maximum    *float64 `json:"maximum,omitempty"`
	MultipleOf *float64 `json:"multipleOf,omitempty"`

	// Items is the schema of every element of an array. MinItems and
	// MaxItems bound its length, and UniqueItems forbids two equal
	// elements.
	Items       *Schema `json:"items,omitempty"`
	MinItems    *int    `json:"minItems,omitempty"`
	MaxItems    *int    `json:"maxItems,omitempty"`
	UniqueItems bool    `json:"uniqueItems,omitzero"`

	// Properties are the schemas of an object's named properties, in the
	// order of the struct's fields. A property is optional unless Required
	// names it.
	Properties *Map[*Schema] `json:"properties,omitempty"`
	Required   []string      `json:"required,omitempty"`
	// AdditionalProperties is the schema of every property that
	// Properties doesn't name: the values of a Go map. Nil allows any.
	AdditionalProperties *Schema `json:"additionalProperties,omitempty"`
	// PropertyNames is the schema that every key of an object matches.
	PropertyNames *Schema `json:"propertyNames,omitempty"`
	// MinProperties and MaxProperties bound how many properties an object
	// has.
	MinProperties *int `json:"minProperties,omitempty"`
	MaxProperties *int `json:"maxProperties,omitempty"`

	// AllOf, AnyOf, and OneOf combine schemas: a value must match every
	// one, at least one, or exactly one of them. Not is a schema the value
	// must fail.
	AllOf []*Schema `json:"allOf,omitempty"`
	AnyOf []*Schema `json:"anyOf,omitempty"`
	OneOf []*Schema `json:"oneOf,omitempty"`
	Not   *Schema   `json:"not,omitempty"`
	// Discriminator names the property that says which of OneOf a value is.
	Discriminator *Discriminator `json:"discriminator,omitempty"`

	// Examples are sample values, which a UI shows and nothing validates.
	Examples []any `json:"examples,omitempty"`
	// Deprecated marks a schema or property that clients should stop
	// using.
	Deprecated bool `json:"deprecated,omitzero"`

	// XRules lists the validation rules that JSON Schema can't express, in
	// Laravel's "name:arguments" form, such as "unique:users,email".
	XRules []string `json:"x-rules,omitempty"`
}

// Discriminator says which schema a value matches by one of its
// properties, the Discriminator Object:
// https://spec.openapis.org/oas/v3.1.0#discriminator-object. It is a hint
// beside a oneOf for client generators and changes nothing a validator
// checks.
type Discriminator struct {
	// PropertyName is the property whose value chooses the schema. Every
	// schema of the oneOf must require it.
	PropertyName string `json:"propertyName"`
	// Mapping maps each value of the property to the reference of the
	// schema it chooses, such as "#/components/schemas/TaskSubject".
	Mapping *Map[string] `json:"mapping,omitempty"`
}

// Map is a JSON object that keeps its keys in the order they were set, so
// properties read in the order of the struct's fields and paths in the
// order of the routes. encoding/json sorts the keys of a Go map, which
// would lose that order.
//
// Make a Map with [NewMap]. A nil *Map reads as an empty one: Get, Keys,
// and Len are safe on it, and Set and Sort panic. A nil *Map in a struct
// field encodes as null, or is left out when the field has omitempty. A
// Map isn't safe for use by several goroutines while one of them sets a
// key.
type Map[V any] struct {
	keys   []string
	values map[string]V
}

// NewMap returns an empty Map that is ready for [Map.Set].
func NewMap[V any]() *Map[V] {
	return &Map[V]{values: map[string]V{}}
}

// Set stores value under key. A new key goes last, and a key already set
// keeps its position and takes the new value.
func (m *Map[V]) Set(key string, value V) {
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.values[key] = value
}

// Get returns the value stored under key and reports whether the key is
// set. It returns the zero V and false for a key that isn't, and for any
// key of a nil Map.
func (m *Map[V]) Get(key string) (V, bool) {
	if m == nil {
		var zero V
		return zero, false
	}
	value, ok := m.values[key]

	return value, ok
}

// Keys returns a copy of the keys, in order. It returns nil for a nil Map.
func (m *Map[V]) Keys() []string {
	if m == nil {
		return nil
	}

	return slices.Clone(m.keys)
}

// Len returns the number of keys, which is 0 for a nil Map.
func (m *Map[V]) Len() int {
	if m == nil {
		return 0
	}

	return len(m.keys)
}

// Sort reorders the keys by their bytes, as [slices.Sort] does, so an
// upper-case letter comes before every lower-case one. The components are
// sorted this way, since the order they were first met in depends on which
// route is read first.
func (m *Map[V]) Sort() {
	slices.Sort(m.keys)
}

// MarshalJSON encodes the map as a JSON object with its keys in order, on
// one line: [Marshal] indents the whole document afterwards. Like the rest
// of the document, it leaves <, >, and & as they are. It returns the error
// of the first value that can't be encoded.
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

// encode writes value as JSON without escaping <, >, and &, which patterns
// and descriptions hold as they are, and without the line break that an
// Encoder ends each value with.
func encode(out *bytes.Buffer, value any) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return err
	}
	out.Truncate(out.Len() - 1) // Encode ends with a line break.

	return nil
}

// Marshal encodes doc as JSON indented by two spaces, which ends with a
// line break, as a file that is committed and diffed should. The same
// document always encodes to the same bytes.
//
// Unlike [json.Marshal], it leaves <, >, and & as they are rather than
// writing them as \u003c and so on: the document isn't embedded in HTML,
// and a pattern or a description reads as it was written. It returns an
// error only for a value that JSON can't hold, such as a NaN Default.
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

// Nullable returns a schema that accepts what s does and null too. It
// never changes s: it returns a copy, or s itself when s already allows
// null.
//
// A schema with one type gets "null" as a second, which is how JSON Schema
// 2020-12 says nullable, and null joins its Enum, since an enum without
// null would still refuse it. A schema that names no type, such as a
// reference or a oneOf, is wrapped as anyOf the schema and null. A schema
// that accepts any value is returned as it is.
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
// for a value that can't be null, such as a query parameter. It never
// changes s, and returns s itself when s doesn't allow null in one of the
// ways Nullable writes it.
//
// It unwraps what Nullable wrapped: an anyOf left with a single schema
// becomes that schema, or a reference beside the wrapper's own keywords
// when the wrapper has some, such as a description.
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

// Ref returns a schema that refers to the component schema of that name,
// as "#/components/schemas/name". It doesn't check that the component is
// there, or escape the name: the generator's names are letters, digits,
// and underscores, which need no escaping.
func Ref(name string) *Schema {
	return &Schema{Ref: "#/components/schemas/" + name}
}
