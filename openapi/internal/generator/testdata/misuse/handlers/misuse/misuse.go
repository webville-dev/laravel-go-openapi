// Package misuse gets its directives wrong.
package misuse

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

//openapi:hide
const limit = 5

// Thing is documented by its fields.
//
//openapi:summary A thing
type Thing struct {
	//openapi:freeform
	Name string `json:"name"`
	//openapi:type Other
	Other Other `json:"other"`
	//openapi:type "x" | "y"
	Count int `json:"count"`
	//openapi:example "five"
	Size int `json:"size"`
	//openapi:freeform
	//openapi:type Other
	Both any `json:"both"`
	//openapi:type "a" | Other
	Mixed any `json:"mixed"`
	//openapi:type a=Other | b=Other
	Tagged any `json:"tagged"`
	//openapi:type kind: Other | Thing
	Untagged any `json:"untagged"`
	//openapi:type missing: a=Other | b=Wide
	Chosen any `json:"chosen"`
	//openapi:type Other | Wide
	Either any `json:"either"`
	//openapi:type Nope
	Unknown any `json:"unknown"`
	//openapi:type models.User
	Unimported any `json:"unimported"`
	//openapi:type "fixture/nowhere".User
	Nowhere any `json:"nowhere"`
	//openapi:type "fixture/handlers/misuse".hidden
	Unexported any `json:"unexported"`
	//openapi:type Other |
	Trailing any `json:"trailing"`
	//openapi:example {"a":
	Broken any `json:"broken"`
	//openapi:type
	Empty any `json:"empty"`
	//openapi:freeform please
	Polite any `json:"polite"`
	//openapi:hide
	Hidden string `json:"hidden"`
	//openapi:type string
	A, B any
	//openapi:deprecated
	Other2
}

type Other struct {
	ID int `json:"id"`
}

type Other2 struct{}

type hidden struct{}

// Wide has everything an Other has.
type Wide struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Form takes a level.
type Form struct {
	//openapi:type "low" | "high"
	Level string `json:"level"`
	//openapi:type "urgent"
	Tone string `json:"tone"`
	//openapi:example "loud"
	Voice string `json:"voice"`
}

func (f *Form) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Level, rule.Required, rule.In("low", "high")),
		rule.Field(&f.Tone, rule.In("calm", "firm")),
		rule.Field(&f.Voice, rule.In("soft")),
	)
}

// Store saves a thing.
//
//openapi:sumary Save a thing
//openapi:summary Save a thing
//openapi:summary Save it
//openapi:response 422
//openapi:response 201 Thing
//openapi:response 200 Other
//openapi:response ok
//openapi:response 204 Thing
//openapi:response 200 @error
//openapi:response 404 @missing
//openapi:response 409 Nope
//openapi:response 410 models.User
//openapi:nonsense
func Store(r *web.Request) *web.Response {
	if _, err := r.Validate[Form](); err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("X-Old") != "" {
		return web.JSON(Thing{})
	}

	return web.Created(Thing{})
}

// Show shows a thing.
//
// Deprecated: Use the list.
//
// openapi:tag Things
//
//openapi:summary Shows a thing
//openapi:deprecated
func Show(r *web.Request) *web.Response {
	//openapi:response 404
	return web.JSON(Thing{})
}

//openapi:summary Detached

func Detached(r *web.Request) *web.Response {
	return web.NoContent()
}

// helper isn't a route's handler.
//
//openapi:summary Help
func helper() {}
